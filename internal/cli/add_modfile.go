package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/govex-go/govex/internal/modfile"
)

func findLockedByPath(lf *modfile.LockFile, relPath string) (string, modfile.LockedPackage, bool) {
	for alias, lp := range lf.Packages {
		if lp.Path == relPath {
			return alias, lp, true
		}
	}
	return "", modfile.LockedPackage{}, false
}

func findLockedBySource(lf *modfile.LockFile, source, subpath string) (string, modfile.LockedPackage, bool) {
	for alias, lp := range lf.Packages {
		if lp.Source == source && lp.Subpath == subpath {
			return alias, lp, true
		}
	}
	return "", modfile.LockedPackage{}, false
}

// rewriteSiblingPackageRefs updates sibling package _mod.gox alias targets
// pointing at ../oldDirName/ to ../newDirName/.
func rewriteSiblingPackageRefs(absDir, oldDirName, newDirName string) error {
	pkgRoot := filepath.Join(absDir, ".gox", "pkg")
	entries, err := os.ReadDir(pkgRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	oldTarget := "../" + oldDirName + "/"
	newTarget := "../" + newDirName + "/"
	for _, entry := range entries {
		if !entry.IsDir() || entry.Name() == newDirName || entry.Name() == oldDirName {
			continue
		}
		subDir := filepath.Join(pkgRoot, entry.Name())
		mf, err := loadRawModFile(subDir)
		if err != nil {
			continue
		}
		for alias, target := range mf.Aliases {
			clean := strings.TrimSuffix(filepath.ToSlash(target), "/") + "/"
			if clean == oldTarget {
				if err := upsertModAlias(filepath.Join(subDir, mf.FileName), alias, newTarget); err != nil {
					return err
				}
			}
		}
	}
	return nil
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
