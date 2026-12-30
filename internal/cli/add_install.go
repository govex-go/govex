package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/govex-go/govex/internal/modfile"
)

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
		if err := pruneGoxIgnored(tmpDir); err != nil {
			_ = os.RemoveAll(tmpDir)
			return fmt.Errorf("install %s: prune .goxignore: %w", alias, err)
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
