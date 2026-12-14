package modfile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/newoxanamerym/GoVex/internal/diag"
)

const (
	FileName    = "_mod.gox"
	AltFileName = "_mods.gox"
)

// IsModFile returns true if baseName is `_mod.gox` or `_mods.gox`.
func IsModFile(baseName string) bool {
	return baseName == FileName || baseName == AltFileName
}

// Entry holds metadata and source location for a single alias mapping in _mod.gox.
type Entry struct {
	Alias     string
	Target    string
	Line      int
	Col       int
	TargetCol int
}

// ModFile represents a parsed _mod.gox / _mods.gox configuration file.
type ModFile struct {
	FileName string
	RootDir  string
	Aliases  map[string]string
	Entries  []Entry
	Warnings diag.List
}

// Load reads, parses, and validates _mod.gox (or _mods.gox) from the given directory.
func Load(dir string) (*ModFile, error) {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("modfile: resolve dir: %w", err)
	}
	fileName := FileName
	path := filepath.Join(absDir, FileName)
	data, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("modfile: read %s: %w", path, err)
		}
		fileName = AltFileName
		altPath := filepath.Join(absDir, AltFileName)
		data, err = os.ReadFile(altPath)
		if err != nil {
			return nil, fmt.Errorf("modfile: read %s: %w", altPath, err)
		}
	}
	mf, err := ParseWithName(fileName, string(data))
	if err != nil {
		return nil, err
	}
	mf.RootDir = absDir
	if diags := mf.ValidatePaths(); diags.HasErrors() {
		return nil, diags
	} else {
		mf.Warnings = append(mf.Warnings, diags.Warnings()...)
	}
	return mf, nil
}

// AliasNames returns all declared alias keys sorted alphabetically.
func (m *ModFile) AliasNames() []string {
	names := make([]string, 0, len(m.Aliases))
	for k := range m.Aliases {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}

// EntryFor returns the Entry for a given alias if it exists.
func (m *ModFile) EntryFor(alias string) (Entry, bool) {
	for _, e := range m.Entries {
		if e.Alias == alias {
			return e, true
		}
	}
	return Entry{}, false
}

// Resolve resolves a GoX import path (e.g. "ui" or "ui/forms") using the declared aliases.
func (m *ModFile) Resolve(importPath string) (string, error) {
	if importPath == "" {
		return "", fmt.Errorf("modfile: empty import path")
	}

	if strings.HasPrefix(importPath, "./") || strings.HasPrefix(importPath, "../") {
		if m.RootDir != "" {
			return filepath.Join(m.RootDir, importPath), nil
		}
		return filepath.Clean(importPath), nil
	}

	parts := strings.SplitN(importPath, "/", 2)
	alias := parts[0]
	target, ok := m.Aliases[alias]
	if !ok {
		return "", fmt.Errorf("unknown alias %q in %s", alias, m.FileName)
	}

	resolved := target
	if len(parts) == 2 && parts[1] != "" {
		resolved = filepath.Join(target, parts[1])
	} else {
		resolved = filepath.Clean(target)
	}

	if m.RootDir != "" && !filepath.IsAbs(resolved) {
		return filepath.Join(m.RootDir, resolved), nil
	}
	return resolved, nil
}
