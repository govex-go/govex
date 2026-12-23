package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/newoxanamerym/GoVex/internal/modfile"
)

// RunRemove implements `govex remove <alias> [dir]` and `govex pkg rm <alias> [dir]`.
func RunRemove(args []string) error {
	alias, dir, err := parseRemoveArgs(args)
	if err != nil {
		return err
	}
	unlock, err := lockPackages(dir)
	if err != nil {
		return err
	}
	defer unlock()

	mf, src, err := readRawModFile(dir)
	if err != nil {
		return err
	}
	entry, ok := mf.EntryFor(alias)
	if !ok {
		return fmt.Errorf("%q is not a direct package in %s", alias, mf.FileName)
	}
	lf, err := modfile.LoadLock(dir)
	if err != nil {
		return err
	}
	if err := checkPackagePaths(dir, lf); err != nil {
		return err
	}
	if err := removeDirectAlias(mf, lf, entry); err != nil {
		return err
	}
	unused, err := prunePackages(dir, lf)
	if err != nil {
		return err
	}
	if err := applyRemoval(dir, mf.FileName, entry.RemoveFrom(src), lf, unused); err != nil {
		return err
	}
	fmt.Printf("  %s Removed %s\n", Green("✓"), Bold(alias))
	return nil
}

func parseRemoveArgs(args []string) (alias, dir string, err error) {
	const usage = "usage: govex remove <alias> [dir]"
	if len(args) < 1 || len(args) > 2 {
		return "", "", errors.New(usage)
	}
	for _, arg := range args {
		if strings.TrimSpace(arg) == "" || strings.HasPrefix(arg, "-") {
			return "", "", errors.New(usage)
		}
	}
	dir = "."
	if len(args) == 2 {
		dir = args[1]
	}
	dir, err = filepath.Abs(dir)
	return args[0], dir, err
}

// Keep a shared installation under another direct alias. Otherwise use the
// directory name so a future add can reuse the alias without losing the pin.
func removeDirectAlias(mf *modfile.ModFile, lf *modfile.LockFile, entry modfile.Entry) error {
	target := filepath.ToSlash(filepath.Clean(entry.Target))
	key, pkg, ok := findLockedByPath(lf, target)
	if !ok || pkg.Transitive {
		return fmt.Errorf("%q is not a directly installed package", entry.Alias)
	}

	next := filepath.Base(target)
	pkg.Transitive = true
	for _, other := range mf.AliasNames() {
		if other != entry.Alias && filepath.ToSlash(filepath.Clean(mf.Aliases[other])) == target {
			next = other
			pkg.Transitive = false
			break
		}
	}
	if existing, ok := lf.Packages[next]; ok && existing.Path != target {
		return fmt.Errorf("%q already refers to a different locked package", next)
	}
	delete(lf.Packages, key)
	lf.Packages[next] = pkg
	return nil
}

// Only immediate children of the project's package store can be removed.
func checkPackagePaths(dir string, lf *modfile.LockFile) error {
	store := filepath.Join(".gox", "pkg")
	for _, pkg := range lf.Packages {
		path := filepath.FromSlash(pkg.Path)
		if filepath.ToSlash(filepath.Clean(path)) != pkg.Path || filepath.Dir(path) != store {
			return fmt.Errorf("unsafe package path %q in %s", pkg.Path, modfile.LockFileName)
		}
	}
	for _, path := range []string{".gox", store} {
		info, err := os.Lstat(filepath.Join(dir, path))
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("expected a directory at %s", path)
		}
	}
	return nil
}

// prunePackages walks from the remaining direct packages. A dependency
// shared by several packages stays installed until the last one goes away.
func prunePackages(dir string, lf *modfile.LockFile) ([]string, error) {
	var pending []string
	for _, pkg := range lf.Packages {
		if !pkg.Transitive {
			pending = append(pending, pkg.Path)
		}
	}
	needed := make(map[string]bool)
	for len(pending) > 0 {
		path := pending[0]
		pending = pending[1:]
		if needed[path] {
			continue
		}
		needed[path] = true
		deps, err := installedDependencies(filepath.Join(dir, filepath.FromSlash(path)), lf)
		if err != nil {
			return nil, fmt.Errorf("cannot inspect %s: %w", path, err)
		}
		pending = append(pending, deps...)
	}

	var unused []string
	for alias, pkg := range lf.Packages {
		if !needed[pkg.Path] {
			delete(lf.Packages, alias)
			unused = append(unused, pkg.Path)
		}
	}
	sort.Strings(unused)
	return unused, nil
}

func installedDependencies(dir string, lf *modfile.LockFile) ([]string, error) {
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, fmt.Errorf("run govex install first: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("expected a package directory")
	}
	mf, err := loadRawModFile(dir)
	if err != nil {
		return nil, err
	}
	children, err := modfile.LoadLock(dir)
	if err != nil {
		return nil, err
	}

	// govex add rewrites imports to ../<dir>/. These still identify the installed
	// copy when the package's own lockfile is missing or omits the version.
	var deps []string
	for alias, target := range mf.Aliases {
		rel, ok := strings.CutPrefix(filepath.ToSlash(filepath.Clean(target)), "../")
		if !ok {
			continue
		}
		name, _, _ := strings.Cut(rel, "/")
		path := ".gox/pkg/" + name
		_, installed, ok := findLockedByPath(lf, path)
		if !ok {
			return nil, fmt.Errorf("cannot resolve sibling %q in %s", alias, modfile.LockFileName)
		}
		if child, ok := children.Packages[alias]; ok && child.Source != "" {
			pt, err := parseLockedTargetWithOptions(child, true)
			if err != nil {
				return nil, err
			}
			if !matchesLockedTarget(installed, pt) {
				return nil, fmt.Errorf("sibling %q disagrees with %s", alias, modfile.LockFileName)
			}
		}
		deps = append(deps, path)
		delete(children.Packages, alias)
	}

	// A child lock can include dependencies without a local import alias.
	// Its paths are relative to the original project, so match the source.
	for alias, child := range children.Packages {
		path, err := lockedDependencyPath(lf, child)
		if err != nil {
			return nil, fmt.Errorf("dependency %q: %w", alias, err)
		}
		deps = append(deps, path)
	}
	return deps, nil
}

func matchesLockedTarget(pkg modfile.LockedPackage, pt parsedTarget) bool {
	return pkg.Source == pt.Source && pkg.Subpath == pt.Subpath &&
		(pt.Version == "" || pt.Version == "HEAD" || pkg.Version == pt.Version)
}

func lockedDependencyPath(lf *modfile.LockFile, child modfile.LockedPackage) (string, error) {
	if child.Source == "" {
		if _, _, ok := findLockedByPath(lf, child.Path); ok {
			return child.Path, nil
		}
		return "", fmt.Errorf("unknown package path %q", child.Path)
	}
	pt, err := parseLockedTargetWithOptions(child, true)
	if err != nil {
		return "", err
	}
	var path string
	for _, pkg := range lf.Packages {
		if !matchesLockedTarget(pkg, pt) {
			continue
		}
		if path != "" && path != pkg.Path {
			return "", fmt.Errorf("multiple versions of %s in %s", pt.Source, modfile.LockFileName)
		}
		path = pkg.Path
	}
	if path == "" {
		return "", fmt.Errorf("cannot find %s in %s", pt.Source, modfile.LockFileName)
	}
	return path, nil
}

// Stage both manifests before moving any packages. Until both replacements
// succeed, the old files and directories can be put back with a rename.
func applyRemoval(dir, manifest, updated string, lf *modfile.LockFile, unused []string) (err error) {
	tmp, err := os.MkdirTemp(dir, ".govex-remove-*")
	if err != nil {
		return err
	}
	var moved []string
	defer func() {
		if err != nil {
			if rollback := restoreRemoval(dir, tmp, moved); rollback != nil {
				err = errors.Join(err, fmt.Errorf("restore files from %s: %w", tmp, rollback))
				return
			}
		}
		err = errors.Join(err, os.RemoveAll(tmp))
	}()

	if err := os.MkdirAll(filepath.Join(tmp, "old", ".gox", "pkg"), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(tmp, manifest), []byte(updated), 0o644); err != nil {
		return err
	}
	if err := modfile.SaveLock(tmp, lf); err != nil {
		return err
	}
	for _, path := range unused {
		err := os.Rename(filepath.Join(dir, path), filepath.Join(tmp, "old", path))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		moved = append(moved, path)
	}
	for _, name := range []string{manifest, modfile.LockFileName} {
		path := filepath.Join(dir, name)
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		if err := os.Chmod(filepath.Join(tmp, name), info.Mode().Perm()); err != nil {
			return err
		}
		if err := os.Rename(path, filepath.Join(tmp, "old", name)); err != nil {
			return err
		}
		moved = append(moved, name)
		if err := os.Rename(filepath.Join(tmp, name), path); err != nil {
			return err
		}
	}
	return nil
}

func restoreRemoval(dir, tmp string, moved []string) error {
	var err error
	for i := len(moved) - 1; i >= 0; i-- {
		path := moved[i]
		err = errors.Join(err, os.Rename(filepath.Join(tmp, "old", path), filepath.Join(dir, path)))
	}
	return err
}
