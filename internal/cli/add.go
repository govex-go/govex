package cli

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/govex-go/govex/internal/modfile"
)

type addOptions struct {
	ProjectDir        string
	Target            string
	Alias             string
	AllowInsecureHTTP bool
}

type parsedTarget struct {
	Kind            string // "forge", "archive", "git"
	Source          string // canonical source without version
	Host            string
	RepoPath        string
	Subpath         string
	Version         string
	ArchiveDownload string
}

// Package commands read and replace the same lockfile. Hold the project lock
// from the first read through the last write, including any downloads.
func lockPackages(dir string) (func(), error) {
	path := filepath.Join(dir, ".govex-pkg.lock")
	if err := os.Mkdir(path, 0o700); err != nil {
		if errors.Is(err, os.ErrExist) {
			return nil, fmt.Errorf("another package command is running in %s", dir)
		}
		return nil, err
	}
	return func() { os.Remove(path) }, nil
}

// RunAdd implements `govex add <target> [--as <alias>] [dir]`.
func RunAdd(args []string) error {
	opts, err := parseAddArgs(args)
	if err != nil {
		return err
	}
	absDir, err := filepath.Abs(opts.ProjectDir)
	if err != nil {
		return err
	}
	unlock, err := lockPackages(absDir)
	if err != nil {
		return err
	}
	defer unlock()

	if !hasModFile(absDir) {
		return fmt.Errorf("no _mod.gox found in %s (run inside a GoVex project)", absDir)
	}
	mf, err := loadRawModFile(absDir)
	if err != nil {
		return err
	}

	targetSpec, _, err := resolveRegistryTarget(opts.Target)
	if err != nil {
		return err
	}
	pt, err := parsePackageTargetWithOptions(targetSpec, opts.AllowInsecureHTTP)
	if err != nil {
		return err
	}

	workPkgRoot := filepath.Join(absDir, ".gox", "pkg")
	if err := os.MkdirAll(workPkgRoot, 0o755); err != nil {
		return err
	}

	lf, err := modfile.LoadLock(absDir)
	if err != nil {
		return err
	}

	visiting := make(map[string]bool)
	installed, err := addPackageRecursive(absDir, mf, pt, opts.Alias, false, opts.AllowInsecureHTTP, lf, visiting)
	if err != nil {
		return err
	}

	if err := modfile.SaveLock(absDir, lf); err != nil {
		return err
	}

	// The installed tree under .gox/ is generated state: keep it out of git
	// the way `govex init` scaffolds, without failing the add on the way.
	if updated, gitErr := ensureGoxIgnored(absDir); gitErr != nil {
		fmt.Printf("  %s .gitignore check skipped: %v\n", Yellow("!"), gitErr)
	} else if updated {
		fmt.Printf("  %s Added .gox/ to .gitignore (installed packages are build state)\n", Cyan("ℹ"))
	}

	fmt.Printf("  %s Added %s (%s) -> %s\n", Green("✓"), Bold(installed.alias), installed.version, installed.relPath)
	if pkgGoMod, err := os.ReadFile(filepath.Join(absDir, filepath.FromSlash(installed.relPath), "go.mod")); err == nil {
		_, directives, _ := parseUserGoMod(string(pkgGoMod))
		if strings.TrimSpace(directives) != "" {
			fmt.Printf("  %s Go dependencies declared by %s:\n%s\n", Cyan("ℹ"), installed.alias, directives)
		}
	}
	return nil
}

type installedPkgInfo struct {
	alias   string
	dirName string
	relPath string
	version string
}

func addPackageRecursive(
	absDir string,
	rootMF *modfile.ModFile,
	pt parsedTarget,
	explicitAlias string,
	transitive bool,
	allowInsecureHTTP bool,
	lf *modfile.LockFile,
	visiting map[string]bool,
) (installedPkgInfo, error) {
	visitKey := pt.Source + "//" + pt.Subpath + "@" + pt.Version
	if visiting[visitKey] {
		return installedPkgInfo{}, fmt.Errorf("transitive package cycle detected involving %s", pt.Source)
	}
	visiting[visitKey] = true
	defer delete(visiting, visitKey)

	// MVS deduplication: check if this repo (source+subpath) is already locked & present on disk.
	var existingBySourceAlias string
	var existingBySourceLP modfile.LockedPackage
	var existingBySourceDir string
	if exAlias, exLP, ok := findLockedBySource(lf, pt.Source, pt.Subpath); ok {
		existingBySourceAlias = exAlias
		existingBySourceLP = exLP
		existingBySourceDir = path.Base(exLP.Path)
		exAbs := filepath.Join(absDir, filepath.FromSlash(exLP.Path))
		if info, statErr := os.Stat(exAbs); statErr == nil && info.IsDir() {
			if pkgMF, loadErr := loadRawModFile(exAbs); loadErr == nil && pkgMF.IsPackage() {
				exactMatch := pt.Version != "" && exLP.Version == pt.Version
				reuseTransitive := transitive && (!exLP.Transitive || (pt.Version != "" && comparePkgVersion(exLP.Version, pt.Version) >= 0))
				if exactMatch || reuseTransitive {
					alias := exAlias
					if !transitive {
						alias = choosePackageAlias(explicitAlias, pkgMF.Pkg.Name, pt)
						if err := bindRootAlias(absDir, rootMF, alias, exLP.Path); err != nil {
							return installedPkgInfo{}, err
						}
						if exLP.Transitive {
							exLP.Transitive = false
							delete(lf.Packages, exAlias)
							lf.Packages[alias] = exLP
						}
					}
					return installedPkgInfo{
						alias:   alias,
						dirName: existingBySourceDir,
						relPath: exLP.Path,
						version: exLP.Version,
					}, nil
				}
			}
		}
	}

	tmpDir, err := os.MkdirTemp(filepath.Join(absDir, ".gox"), "tmp-pkg-*")
	if err != nil {
		return installedPkgInfo{}, err
	}
	defer os.RemoveAll(tmpDir)

	resolvedVer, commitSHA, err := fetchPackageToDir(pt, tmpDir)
	if err != nil {
		return installedPkgInfo{}, err
	}
	if err := pruneGoxIgnored(tmpDir); err != nil {
		return installedPkgInfo{}, fmt.Errorf("prune .goxignore (%s): %w", pt.Source, err)
	}

	pkgMF, err := loadRawModFile(tmpDir)
	if err != nil {
		return installedPkgInfo{}, fmt.Errorf("invalid GoVex package (%s): %w", pt.Source, err)
	}
	if !pkgMF.IsPackage() {
		return installedPkgInfo{}, fmt.Errorf("repository %q is not a GoVex package (missing pkg { entry -> ... } in _mod.gox)", pt.Source)
	}

	integrity, err := hashDirSHA256(tmpDir)
	if err != nil {
		return installedPkgInfo{}, err
	}

	// Resolve any transitive GoVex dependencies declared in the package's `_mod.lock`
	// into the shared root `.gox/pkg/` store and rewrite their aliases to sibling `../<dir>/` paths.
	if err := resolveTransitiveDeps(absDir, rootMF, tmpDir, pkgMF, allowInsecureHTTP, lf, visiting); err != nil {
		return installedPkgInfo{}, err
	}

	dirName := packageDirName(pt.Source, pt.Subpath, resolvedVer)
	finalRelPath := filepath.ToSlash(filepath.Join(".gox", "pkg", dirName))
	finalAbsPath := filepath.Join(absDir, filepath.FromSlash(finalRelPath))

	if err := os.RemoveAll(finalAbsPath); err != nil {
		return installedPkgInfo{}, err
	}
	if err := os.Rename(tmpDir, finalAbsPath); err != nil {
		return installedPkgInfo{}, err
	}

	if existingBySourceDir != "" && existingBySourceDir != dirName {
		if err := rewriteSiblingPackageRefs(absDir, existingBySourceDir, dirName); err != nil {
			return installedPkgInfo{}, err
		}
		_ = os.RemoveAll(filepath.Join(absDir, filepath.FromSlash(existingBySourceLP.Path)))
	}

	if _, err := modfile.Load(finalAbsPath); err != nil {
		return installedPkgInfo{}, fmt.Errorf("invalid GoVex package (%s): %w", pt.Source, err)
	}

	alias := choosePackageAlias(explicitAlias, pkgMF.Pkg.Name, pt)
	if !transitive {
		if err := bindRootAlias(absDir, rootMF, alias, finalRelPath); err != nil {
			return installedPkgInfo{}, err
		}
	}

	lockKey := alias
	if transitive {
		if existing, exists := lf.Packages[lockKey]; exists && existing.Path != finalRelPath && existing.Source != pt.Source {
			lockKey = dirName
		}
	}
	prev, hadPrev := lf.Packages[lockKey]
	if existingBySourceAlias != "" && existingBySourceAlias != lockKey {
		if existingBySourceLP.Transitive == transitive || !existingBySourceLP.Transitive {
			prev = existingBySourceLP
			hadPrev = true
		}
		delete(lf.Packages, existingBySourceAlias)
	}
	lf.Packages[lockKey] = modfile.LockedPackage{
		Source:     pt.Source,
		Subpath:    pt.Subpath,
		Version:    resolvedVer,
		Commit:     commitSHA,
		Integrity:  integrity,
		Path:       finalRelPath,
		Transitive: transitive && !(hadPrev && !prev.Transitive),
	}

	return installedPkgInfo{
		alias:   alias,
		dirName: dirName,
		relPath: finalRelPath,
		version: resolvedVer,
	}, nil
}

func resolveTransitiveDeps(
	absDir string,
	rootMF *modfile.ModFile,
	pkgDir string,
	pkgMF *modfile.ModFile,
	allowInsecureHTTP bool,
	lf *modfile.LockFile,
	visiting map[string]bool,
) error {
	childLock, err := modfile.LoadLock(pkgDir)
	if err != nil || len(childLock.Packages) == 0 {
		return err
	}
	childAliases := make([]string, 0, len(childLock.Packages))
	for a := range childLock.Packages {
		childAliases = append(childAliases, a)
	}
	sort.Strings(childAliases)

	for _, childAlias := range childAliases {
		childPT, err := parseLockedTargetWithOptions(childLock.Packages[childAlias], allowInsecureHTTP)
		if err != nil {
			return fmt.Errorf("transitive dependency %q: %w", childAlias, err)
		}
		info, err := addPackageRecursive(absDir, rootMF, childPT, "", true, allowInsecureHTTP, lf, visiting)
		if err != nil {
			return err
		}
		if _, hasAlias := pkgMF.Aliases[childAlias]; hasAlias {
			if err := upsertModAlias(filepath.Join(pkgDir, pkgMF.FileName), childAlias, "../"+info.dirName+"/"); err != nil {
				return err
			}
		}
	}
	return nil
}
