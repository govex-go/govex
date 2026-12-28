package cli

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/govex-go/govex/internal/modfile"
)

const (
	maxArchiveBytes          = 100 << 20 // 100 MiB compressed download
	maxExtractedArchiveBytes = 256 << 20 // 256 MiB total decompressed bytes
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

	// Deduplicate: if this exact source+subpath+version is already locked & present on disk, reuse it.
	if pt.Version != "" {
		candidateDir := packageDirName(pt.Source, pt.Subpath, pt.Version)
		candidateRel := filepath.ToSlash(filepath.Join(".gox", "pkg", candidateDir))
		candidateAbs := filepath.Join(absDir, filepath.FromSlash(candidateRel))
		if existingAlias, existingLP, ok := findLockedByPath(lf, candidateRel); ok {
			if info, statErr := os.Stat(candidateAbs); statErr == nil && info.IsDir() {
				if pkgMF, loadErr := loadRawModFile(candidateAbs); loadErr == nil && pkgMF.IsPackage() {
					alias := existingAlias
					if !transitive {
						alias = choosePackageAlias(explicitAlias, pkgMF.Pkg.Name, pt)
						if err := bindRootAlias(absDir, rootMF, alias, candidateRel); err != nil {
							return installedPkgInfo{}, err
						}
						if existingLP.Transitive {
							existingLP.Transitive = false
							delete(lf.Packages, existingAlias)
							lf.Packages[alias] = existingLP
						}
					}
					return installedPkgInfo{
						alias:   alias,
						dirName: candidateDir,
						relPath: candidateRel,
						version: existingLP.Version,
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
		if existing, exists := lf.Packages[lockKey]; exists && existing.Path != finalRelPath {
			lockKey = dirName
		}
	}
	prev, hadPrev := lf.Packages[lockKey]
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

// func parseLockedTarget(lp modfile.LockedPackage) (parsedTarget, error) {
// 	return parseLockedTargetWithOptions(lp, false)
// }

func parseLockedTargetWithOptions(lp modfile.LockedPackage, allowInsecureHTTP bool) (parsedTarget, error) {
	if lp.Subpath != "" {
		if _, err := validateSubpath(lp.Subpath); err != nil {
			return parsedTarget{}, err
		}
	}
	if strings.HasPrefix(strings.TrimSpace(lp.Version), "-") {
		return parsedTarget{}, fmt.Errorf("unsafe package version %q", lp.Version)
	}
	raw := lp.Source
	if lp.Subpath != "" {
		raw += "//" + lp.Subpath
	}
	if lp.Version != "" && !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		raw += "@" + lp.Version
	}
	pt, err := parsePackageTargetWithOptions(raw, allowInsecureHTTP)
	if lp.Version != "" {
		pt.Version = lp.Version
	}
	return pt, err
}

func findLockedByPath(lf *modfile.LockFile, relPath string) (string, modfile.LockedPackage, bool) {
	for alias, lp := range lf.Packages {
		if lp.Path == relPath {
			return alias, lp, true
		}
	}
	return "", modfile.LockedPackage{}, false
}

func bindRootAlias(absDir string, rootMF *modfile.ModFile, alias, finalRelPath string) error {
	if existingTarget, exists := rootMF.Aliases[alias]; exists {
		cleanExisting := strings.TrimSuffix(filepath.ToSlash(filepath.Clean(existingTarget)), "/")
		if !strings.HasPrefix(cleanExisting, ".gox/pkg/") && !strings.HasPrefix(cleanExisting, "./.gox/pkg/") {
			return fmt.Errorf("alias %q already exists in %s (%s); pass --as <alias> to choose another", alias, rootMF.FileName, existingTarget)
		}
	}
	if err := upsertModAlias(filepath.Join(absDir, rootMF.FileName), alias, "./"+finalRelPath+"/"); err != nil {
		return err
	}
	rootMF.Aliases[alias] = "./" + finalRelPath + "/"
	return nil
}

func loadRawModFile(dir string) (*modfile.ModFile, error) {
	mf, _, err := readRawModFile(dir)
	return mf, err
}

// readRawModFile skips path validation while package directories are changing.
func readRawModFile(dir string) (*modfile.ModFile, string, error) {
	for _, name := range []string{modfile.FileName, modfile.AltFileName} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, "", err
		}
		src := string(data)
		mf, err := modfile.ParseWithName(name, src)
		if err != nil {
			return nil, "", err
		}
		mf.RootDir = dir
		return mf, src, nil
	}
	return nil, "", fmt.Errorf("no %s found in %s", modfile.FileName, dir)
}

// RunInstall implements `govex install [--allow-insecure-http] [dir]`, restoring `.gox/pkg/` from `_mod.lock`.
func RunInstall(args []string) error {
	dir := "."
	allowInsecureHTTP := false
	for _, arg := range args {
		switch arg {
		case "--allow-insecure-http":
			allowInsecureHTTP = true
		default:
			if strings.HasPrefix(arg, "-") {
				return fmt.Errorf("govex install: unknown flag %q", arg)
			}
			dir = arg
		}
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	unlock, err := lockPackages(absDir)
	if err != nil {
		return err
	}
	defer unlock()

	lf, err := modfile.LoadLock(absDir)
	if err != nil {
		return err
	}
	if len(lf.Packages) == 0 {
		fmt.Println("No packages in _mod.lock.")
		return nil
	}
	if err := checkPackagePaths(absDir, lf); err != nil {
		return err
	}

	aliases := make([]string, 0, len(lf.Packages))
	for a := range lf.Packages {
		aliases = append(aliases, a)
	}
	sort.Strings(aliases)

	for _, alias := range aliases {
		if strings.TrimSpace(lf.Packages[alias].Integrity) == "" {
			return fmt.Errorf("install %s: missing integrity in %s", alias, modfile.LockFileName)
		}
	}

	if err := os.MkdirAll(filepath.Join(absDir, ".gox", "pkg"), 0o755); err != nil {
		return err
	}

	restored := 0
	for _, alias := range aliases {
		lp := lf.Packages[alias]
		destAbs := filepath.Join(absDir, filepath.FromSlash(lp.Path))
		if info, statErr := os.Lstat(destAbs); statErr == nil && info.IsDir() {
			if gotHash, err := hashDirSHA256(destAbs); err == nil && gotHash == lp.Integrity {
				continue
			}
		}

		pt, err := parseLockedTargetWithOptions(lp, allowInsecureHTTP)
		if err != nil {
			return fmt.Errorf("install %s: %w", alias, err)
		}

		tmpDir, err := os.MkdirTemp(filepath.Join(absDir, ".gox"), "tmp-install-*")
		if err != nil {
			return err
		}
		if _, _, err := fetchPackageToDir(pt, tmpDir); err != nil {
			_ = os.RemoveAll(tmpDir)
			return fmt.Errorf("install %s: %w", alias, err)
		}
		gotHash, err := hashDirSHA256(tmpDir)
		if err != nil {
			_ = os.RemoveAll(tmpDir)
			return err
		}
		if gotHash != lp.Integrity {
			_ = os.RemoveAll(tmpDir)
			return fmt.Errorf("integrity mismatch for %s: got %s, want %s", alias, gotHash, lp.Integrity)
		}
		if err := os.MkdirAll(filepath.Dir(destAbs), 0o755); err != nil {
			_ = os.RemoveAll(tmpDir)
			return err
		}
		_ = os.RemoveAll(destAbs)
		if err := os.Rename(tmpDir, destAbs); err != nil {
			_ = os.RemoveAll(tmpDir)
			return err
		}
		restored++
		fmt.Printf("  %s Installed %s (%s)\n", Green("✓"), Bold(alias), lp.Version)
	}

	// Point each package's transitive aliases at its sibling `../<dir>/`, as
	// RunAdd does. This runs once every locked package is on disk, so the
	// lookups reuse the integrity-checked copies instead of fetching again.
	for _, alias := range aliases {
		pkgDir := filepath.Join(absDir, filepath.FromSlash(lf.Packages[alias].Path))
		pkgMF, err := loadRawModFile(pkgDir)
		if err != nil {
			return fmt.Errorf("install %s: %w", alias, err)
		}
		if err := resolveTransitiveDeps(absDir, nil, pkgDir, pkgMF, allowInsecureHTTP, lf, make(map[string]bool)); err != nil {
			return fmt.Errorf("install %s: %w", alias, err)
		}
	}
	if restored == 0 {
		fmt.Println("All locked packages are already up to date.")
	}
	return nil
}

func parseAddArgs(args []string) (addOptions, error) {
	opts := addOptions{ProjectDir: "."}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch arg {
		case "--as":
			if i+1 >= len(args) {
				return opts, fmt.Errorf("govex add: --as requires an alias name")
			}
			i++
			opts.Alias = args[i]
		case "--allow-insecure-http":
			opts.AllowInsecureHTTP = true
		default:
			if strings.HasPrefix(arg, "-") {
				return opts, fmt.Errorf("govex add: unknown flag %q", arg)
			}
			if opts.Target == "" {
				opts.Target = arg
			} else {
				opts.ProjectDir = arg
			}
		}
	}
	if opts.Target == "" {
		return opts, fmt.Errorf("usage: govex add <url-or-repo[@version]> [--as <alias>] [--allow-insecure-http] [dir]")
	}
	return opts, nil
}

func parsePackageTarget(raw string) (parsedTarget, error) {
	return parsePackageTargetWithOptions(raw, false)
}

func parsePackageTargetWithOptions(raw string, allowInsecureHTTP bool) (parsedTarget, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return parsedTarget{}, fmt.Errorf("empty package target")
	}
	if strings.HasPrefix(raw, "-") {
		return parsedTarget{}, fmt.Errorf("unsafe package target %q", raw)
	}

	// Direct HTTP(S) archive URL (.tar.gz, .tgz, .zip)
	lower := strings.ToLower(raw)
	if (strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")) &&
		(strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz") || strings.HasSuffix(lower, ".zip")) {
		if strings.HasPrefix(lower, "http://") && !allowInsecureHTTP {
			return parsedTarget{}, fmt.Errorf("insecure http:// archive URL %q requires --allow-insecure-http (use https:// instead)", raw)
		}
		u, err := url.Parse(raw)
		if err != nil {
			return parsedTarget{}, err
		}
		return parsedTarget{
			Kind:            "archive",
			Source:          raw,
			Host:            u.Host,
			RepoPath:        strings.TrimPrefix(u.Path, "/"),
			Version:         "archive",
			ArchiveDownload: raw,
		}, nil
	}

	// SSH / explicit git protocol
	if strings.HasPrefix(raw, "git@") || strings.HasPrefix(raw, "ssh://") || strings.HasSuffix(strings.Split(raw, "@")[0], ".git") {
		if strings.HasPrefix(lower, "http://") && !allowInsecureHTTP {
			return parsedTarget{}, fmt.Errorf("insecure http:// git URL %q requires --allow-insecure-http (use https:// instead)", raw)
		}
		src, ver := splitVersionSuffix(raw)
		if strings.HasPrefix(ver, "-") {
			return parsedTarget{}, fmt.Errorf("unsafe package version %q", ver)
		}
		return parsedTarget{
			Kind:    "git",
			Source:  src,
			Version: ver,
		}, nil
	}

	if strings.HasPrefix(lower, "http://") && !allowInsecureHTTP {
		return parsedTarget{}, fmt.Errorf("insecure http:// package URL %q requires --allow-insecure-http (use https:// instead)", raw)
	}

	cleaned := strings.TrimPrefix(raw, "https://")
	cleaned = strings.TrimPrefix(cleaned, "http://")
	srcAndSub, ver := splitVersionSuffix(cleaned)
	if strings.HasPrefix(ver, "-") {
		return parsedTarget{}, fmt.Errorf("unsafe package version %q", ver)
	}

	src := srcAndSub
	subpath := ""
	if idx := strings.Index(srcAndSub, "//"); idx != -1 {
		src = srcAndSub[:idx]
		var err error
		subpath, err = validateSubpath(srcAndSub[idx+2:])
		if err != nil {
			return parsedTarget{}, err
		}
	}
	src = strings.TrimSuffix(strings.TrimSuffix(src, "/"), ".git")

	parts := strings.SplitN(src, "/", 2)
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		return parsedTarget{}, fmt.Errorf("invalid package target %q (expected host/owner/repo[@version] or archive URL)", raw)
	}
	host := strings.ToLower(parts[0])
	repoPath := parts[1]

	kind := "git"
	if host == "github.com" || host == "gitlab.com" || host == "codeberg.org" {
		kind = "forge"
	}
	return parsedTarget{
		Kind:     kind,
		Source:   host + "/" + repoPath,
		Host:     host,
		RepoPath: repoPath,
		Subpath:  subpath,
		Version:  ver,
	}, nil
}

func splitVersionSuffix(s string) (string, string) {
	// Only an `@` inside the path part is a version separator, so a `user@`
	// in `ssh://user@host/path` or `user@host:path` is left alone.
	pathStart := strings.IndexByte(s, '/')
	if scheme := strings.Index(s, "://"); scheme != -1 {
		pathStart = len(s)
		if slash := strings.IndexByte(s[scheme+3:], '/'); slash != -1 {
			pathStart = scheme + 3 + slash
		}
	} else if colon := strings.IndexByte(s, ':'); colon != -1 && (pathStart == -1 || colon < pathStart) {
		pathStart = colon
	}
	at := strings.LastIndexByte(s, '@')
	if at > pathStart && at != -1 {
		return s[:at], s[at+1:]
	}
	return s, ""
}

func packageDirName(source, subpath, version string) string {
	canon := source
	if subpath != "" {
		canon += "//" + subpath
	}
	sum := sha256.Sum256([]byte(canon))
	hash8 := hex.EncodeToString(sum[:4])

	base := filepath.Base(source)
	if subpath != "" {
		base = filepath.Base(subpath)
	}
	base = strings.TrimSuffix(base, ".tar.gz")
	base = strings.TrimSuffix(base, ".tgz")
	base = strings.TrimSuffix(base, ".zip")
	slug := sanitizeSlug(base)
	if version == "" {
		version = "latest"
	}
	return fmt.Sprintf("%s-%s@%s", slug, hash8, sanitizeVersion(version))
}

func sanitizeSlug(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	out := strings.Trim(b.String(), "-_")
	if out == "" {
		return "pkg"
	}
	return out
}

func sanitizeVersion(v string) string {
	v = strings.ReplaceAll(v, "/", "_")
	v = strings.ReplaceAll(v, "\\", "_")
	return v
}

func choosePackageAlias(explicit, pkgName string, pt parsedTarget) string {
	if explicit != "" {
		return sanitizeSlug(explicit)
	}
	if pkgName != "" {
		return strings.ReplaceAll(sanitizeSlug(pkgName), "-", "_")
	}
	base := filepath.Base(pt.Source)
	if pt.Subpath != "" {
		base = filepath.Base(pt.Subpath)
	}
	return strings.ReplaceAll(sanitizeSlug(base), "-", "_")
}

func fetchPackageToDir(pt parsedTarget, destDir string) (resolvedVersion, commitSHA string, err error) {
	if pt.Kind == "archive" {
		if err := downloadAndExtractArchive(pt.ArchiveDownload, pt.Subpath, destDir); err != nil {
			return "", "", err
		}
		return pt.Version, "", nil
	}

	if pt.Kind == "forge" {
		if pt.Version == "" || pt.Version == "HEAD" {
			pt.Version = resolveForgeLatestVersion(pt)
		}
		for _, urlCandidate := range forgeArchiveURLs(pt, pt.Version) {
			if dlErr := downloadAndExtractArchive(urlCandidate, pt.Subpath, destDir); dlErr == nil {
				return pt.Version, "", nil
			}
		}
	}

	// Fallback to `git` if installed (for SSH/private repos or custom git hosts).
	gitURL := pt.Source
	if pt.Kind != "git" || (!strings.HasPrefix(gitURL, "git@") && !strings.HasPrefix(gitURL, "ssh://") && !strings.HasPrefix(gitURL, "http://") && !strings.HasPrefix(gitURL, "https://")) {
		gitURL = "https://" + gitURL
	}
	if _, lookErr := exec.LookPath("git"); lookErr != nil {
		return "", "", fmt.Errorf("failed to fetch %q via HTTP archive and 'git' is not installed (git is required for SSH/private repositories)", pt.Source)
	}
	return cloneGitSubpath(gitURL, pt.Version, pt.Subpath, destDir)
}

func resolveForgeLatestVersion(pt parsedTarget) string {
	var tagsURL, repoURL string
	switch pt.Host {
	case "github.com":
		// GitHub's archive endpoint accepts HEAD directly.
		tagsURL = "https://api.github.com/repos/" + pt.RepoPath + "/tags?per_page=1"
	case "gitlab.com":
		repoURL = "https://gitlab.com/api/v4/projects/" + url.PathEscape(pt.RepoPath)
		tagsURL = repoURL + "/repository/tags?per_page=1"
	case "codeberg.org":
		repoURL = "https://codeberg.org/api/v1/repos/" + pt.RepoPath
		tagsURL = repoURL + "/tags?limit=1"
	default:
		return "HEAD"
	}

	client := &http.Client{Timeout: 10 * time.Second}
	get := func(endpoint string, dst any) bool {
		resp, err := client.Get(endpoint)
		if err != nil {
			return false
		}
		defer resp.Body.Close()
		return resp.StatusCode == http.StatusOK && json.NewDecoder(resp.Body).Decode(dst) == nil
	}

	// An explicit HEAD asks for the default branch even if tags exist.
	var tags []struct {
		Name string `json:"name"`
	}
	if pt.Version != "HEAD" && get(tagsURL, &tags) && len(tags) > 0 && tags[0].Name != "" {
		return tags[0].Name
	}
	var repo struct {
		DefaultBranch string `json:"default_branch"`
	}
	if repoURL != "" && get(repoURL, &repo) && repo.DefaultBranch != "" {
		return repo.DefaultBranch
	}
	return "HEAD"
}

func forgeArchiveURLs(pt parsedTarget, ver string) []string {
	switch pt.Host {
	case "github.com":
		if ver == "HEAD" {
			return []string{fmt.Sprintf("https://github.com/%s/archive/HEAD.tar.gz", pt.RepoPath)}
		}
		escaped := url.PathEscape(ver)
		return []string{
			fmt.Sprintf("https://github.com/%s/archive/refs/tags/%s.tar.gz", pt.RepoPath, escaped),
			fmt.Sprintf("https://github.com/%s/archive/refs/heads/%s.tar.gz", pt.RepoPath, escaped),
			fmt.Sprintf("https://github.com/%s/archive/%s.tar.gz", pt.RepoPath, escaped),
		}
	case "gitlab.com":
		// GitLab flattens slashes only in the archive filename.
		repo := path.Base(pt.RepoPath)
		suffix := url.PathEscape(strings.ReplaceAll(ver, "/", "-"))
		return []string{
			fmt.Sprintf("https://gitlab.com/%s/-/archive/%s/%s-%s.tar.gz", pt.RepoPath, url.PathEscape(ver), repo, suffix),
		}
	case "codeberg.org":
		return []string{
			fmt.Sprintf("https://codeberg.org/%s/archive/%s.tar.gz", pt.RepoPath, url.PathEscape(ver)),
		}
	}
	return nil
}

func downloadAndExtractArchive(archiveURL, subpath, destDir string) error {
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Get(archiveURL)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d from %s", resp.StatusCode, archiveURL)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxArchiveBytes+1))
	if err != nil {
		return err
	}
	if len(data) > maxArchiveBytes {
		return fmt.Errorf("archive exceeds %d MiB limit", maxArchiveBytes>>20)
	}

	stageDir, err := os.MkdirTemp(filepath.Dir(destDir), "stage-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stageDir)

	if strings.HasSuffix(strings.ToLower(archiveURL), ".zip") {
		if err := extractZipBytes(data, stageDir); err != nil {
			return err
		}
	} else {
		if err := extractTarGzBytes(data, stageDir); err != nil {
			return err
		}
	}

	// Unwrap single top-level wrapper directory (standard for GitHub/GitLab/Codeberg tarballs).
	root := stageDir
	if entries, err := os.ReadDir(stageDir); err == nil && len(entries) == 1 && entries[0].IsDir() {
		root = filepath.Join(stageDir, entries[0].Name())
	}
	if subpath != "" {
		var err error
		root, err = resolveSubpath(root, subpath)
		if err != nil {
			return err
		}
	}
	return copyDirContents(root, destDir)
}

func extractTarGzBytes(data []byte, destDir string) error {
	return extractTarGzBytesWithLimit(data, destDir, maxExtractedArchiveBytes)
}

func extractTarGzBytesWithLimit(data []byte, destDir string, maxBytes int64) error {
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return err
	}
	defer gz.Close()

	remaining := maxBytes
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag == tar.TypeXGlobalHeader || hdr.Typeflag == tar.TypeXHeader {
			continue
		}
		target, err := safeJoin(destDir, hdr.Name)
		if err != nil {
			return err
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(hdr.Mode)&0o755|0o644)
			if err != nil {
				return err
			}
			n, copyErr := io.Copy(f, io.LimitReader(tr, remaining+1))
			closeErr := f.Close()
			if copyErr != nil {
				return copyErr
			}
			if n > remaining {
				return fmt.Errorf("extracted archive exceeds %d byte limit", maxBytes)
			}
			if closeErr != nil {
				return closeErr
			}
			remaining -= n
		}
	}
}

func extractZipBytes(data []byte, destDir string) error {
	return extractZipBytesWithLimit(data, destDir, maxExtractedArchiveBytes)
}

func extractZipBytesWithLimit(data []byte, destDir string, maxBytes int64) error {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	remaining := maxBytes
	for _, f := range zr.File {
		target, err := safeJoin(destDir, f.Name)
		if err != nil {
			return err
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			rc.Close()
			return err
		}
		n, copyErr := io.Copy(out, io.LimitReader(rc, remaining+1))
		rc.Close()
		outCloseErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		if n > remaining {
			return fmt.Errorf("extracted archive exceeds %d byte limit", maxBytes)
		}
		if outCloseErr != nil {
			return outCloseErr
		}
		remaining -= n
	}
	return nil
}

func validateSubpath(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	if strings.Contains(raw, "\\") || strings.HasPrefix(raw, "/") || filepath.IsAbs(raw) {
		return "", fmt.Errorf("unsafe package subpath %q", raw)
	}
	trimmed := strings.TrimRight(raw, "/")
	if trimmed == "" {
		return "", nil
	}
	if len(trimmed) >= 2 && trimmed[1] == ':' {
		return "", fmt.Errorf("unsafe package subpath %q", raw)
	}
	for _, seg := range strings.Split(trimmed, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return "", fmt.Errorf("unsafe package subpath %q", raw)
		}
	}
	return trimmed, nil
}

func resolveSubpath(baseDir, subpath string) (string, error) {
	cleanSub, err := validateSubpath(subpath)
	if err != nil {
		return "", err
	}
	target, err := safeJoin(baseDir, cleanSub)
	if err != nil {
		return "", err
	}
	realBase, err := filepath.EvalSymlinks(baseDir)
	if err != nil {
		return "", err
	}
	realTarget, err := filepath.EvalSymlinks(target)
	if err != nil {
		return "", fmt.Errorf("subpath %q not found", subpath)
	}
	rel, err := filepath.Rel(realBase, realTarget)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("subpath %q escapes package root", subpath)
	}
	info, err := os.Stat(realTarget)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("subpath %q is not a directory", subpath)
	}
	return realTarget, nil
}

func safeJoin(baseDir, rel string) (string, error) {
	cleanRel := filepath.Clean(filepath.FromSlash(rel))
	if filepath.IsAbs(cleanRel) || cleanRel == ".." || strings.HasPrefix(cleanRel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("unsafe archive entry path: %q", rel)
	}
	return filepath.Join(baseDir, cleanRel), nil
}

func isHexCommitSHA(s string) bool {
	if len(s) < 7 || len(s) > 40 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func cloneGitSubpath(gitURL, version, subpath, destDir string) (resolvedVer, commitSHA string, err error) {
	trimmedURL := strings.TrimSpace(gitURL)
	if trimmedURL == "" || strings.HasPrefix(trimmedURL, "-") {
		return "", "", fmt.Errorf("unsafe git URL %q", gitURL)
	}
	if strings.HasPrefix(strings.TrimSpace(version), "-") {
		return "", "", fmt.Errorf("unsafe git version %q", version)
	}

	cloneDir, err := os.MkdirTemp(filepath.Dir(destDir), "git-clone-*")
	if err != nil {
		return "", "", err
	}
	defer os.RemoveAll(cloneDir)

	if isHexCommitSHA(version) {
		// Commit SHAs cannot be passed to `git clone --branch`; clone and check out the exact commit.
		cmd := exec.Command("git", "clone", "--", gitURL, cloneDir)
		if out, err := cmd.CombinedOutput(); err != nil {
			return "", "", fmt.Errorf("git clone %s: %w (%s)", gitURL, err, strings.TrimSpace(string(out)))
		}
		co := exec.Command("git", "-C", cloneDir, "checkout", "--detach", version)
		if out, err := co.CombinedOutput(); err != nil {
			return "", "", fmt.Errorf("git checkout %s (%s): %w (%s)", version, gitURL, err, strings.TrimSpace(string(out)))
		}
	} else {
		args := []string{"clone", "--depth", "1"}
		if version != "" && version != "HEAD" && version != "latest" {
			args = append(args, "--branch", version)
		}
		args = append(args, "--", gitURL, cloneDir)
		cmd := exec.Command("git", args...)
		if out, err := cmd.CombinedOutput(); err != nil {
			return "", "", fmt.Errorf("git clone %s: %w (%s)", gitURL, err, strings.TrimSpace(string(out)))
		}
	}

	shaCmd := exec.Command("git", "-C", cloneDir, "rev-parse", "HEAD")
	if shaOut, err := shaCmd.Output(); err == nil {
		commitSHA = strings.TrimSpace(string(shaOut))
	}
	if version == "" || version == "HEAD" || version == "latest" {
		if len(commitSHA) >= 12 {
			resolvedVer = commitSHA[:12]
		} else {
			resolvedVer = "HEAD"
		}
	} else {
		resolvedVer = version
	}

	_ = os.RemoveAll(filepath.Join(cloneDir, ".git"))
	srcRoot := cloneDir
	if subpath != "" {
		var err error
		srcRoot, err = resolveSubpath(cloneDir, subpath)
		if err != nil {
			return "", "", err
		}
	}
	if err := copyDirContents(srcRoot, destDir); err != nil {
		return "", "", err
	}
	return resolvedVer, commitSHA, nil
}

func copyDirContents(srcDir, dstDir string) error {
	return filepath.WalkDir(srcDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		target := filepath.Join(dstDir, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}

func hashDirSHA256(dir string) (string, error) {
	var files []string
	if err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if d.Type().IsRegular() {
			rel, err := filepath.Rel(dir, path)
			if err != nil {
				return err
			}
			files = append(files, filepath.ToSlash(rel))
		}
		return nil
	}); err != nil {
		return "", err
	}
	sort.Strings(files)

	h := sha256.New()
	for _, rel := range files {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil {
			return "", err
		}
		fmt.Fprintf(h, "%s:%d\n", rel, len(data))
		h.Write(data)
	}
	return "sha256-" + hex.EncodeToString(h.Sum(nil)), nil
}

func upsertModAlias(modFilePath, alias, target string) error {
	raw, err := os.ReadFile(modFilePath)
	if err != nil {
		return err
	}
	src := string(raw)
	lines := strings.Split(src, "\n")
	newEntry := fmt.Sprintf("    %s -> %q", alias, target)

	inMap := false
	mapEndIdx := -1
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !inMap && (trimmed == "map {" || strings.HasPrefix(trimmed, "map{")) {
			inMap = true
			continue
		}
		if inMap {
			if trimmed == "}" {
				mapEndIdx = i
				break
			}
			if strings.HasPrefix(trimmed, alias+" ") || strings.HasPrefix(trimmed, alias+"->") {
				lines[i] = newEntry
				return os.WriteFile(modFilePath, []byte(strings.Join(lines, "\n")), 0o644)
			}
		}
	}

	if mapEndIdx != -1 {
		updated := make([]string, 0, len(lines)+1)
		updated = append(updated, lines[:mapEndIdx]...)
		updated = append(updated, newEntry)
		updated = append(updated, lines[mapEndIdx:]...)
		return os.WriteFile(modFilePath, []byte(strings.Join(updated, "\n")), 0o644)
	}

	// No map block yet: append one cleanly.
	if !strings.HasSuffix(src, "\n") {
		src += "\n"
	}
	src += fmt.Sprintf("\nmap {\n%s\n}\n", newEntry)
	return os.WriteFile(modFilePath, []byte(src), 0o644)
}
