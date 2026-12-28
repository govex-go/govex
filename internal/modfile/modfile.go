package modfile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/govex-go/govex/internal/diag"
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
	Local     bool
	Line      int
	Col       int
	TargetCol int

	// A comment can appear between the value and its separator.
	start, valueEnd int
	separator, end  int
}

// RemoveFrom cuts the entry out of the source it was parsed from. Remove
// the whole line only when the entry was the only thing on it.
func (e Entry) RemoveFrom(src string) string {
	if e.separator < e.end {
		src = src[:e.separator] + src[e.end:]
	}
	before, after := src[:e.start], src[e.valueEnd:]
	lineStart := strings.LastIndexByte(before, '\n') + 1
	tail, rest, newline := strings.Cut(after, "\n")
	if newline && strings.TrimSpace(before[lineStart:]) == "" && strings.TrimSpace(tail) == "" {
		return before[:lineStart] + rest
	}
	return before + after
}

// PkgMeta holds metadata for a reusable GoVex package declared via `pkg { ... }`.
type PkgMeta struct {
	Name        string
	Entry       string
	GoImport    string
	Line        int
	EntryCol    int
	GoImportCol int
}

// EffectiveGoImport returns GoImport when explicitly configured, falling back to Name.
func (p *PkgMeta) EffectiveGoImport() string {
	if p == nil {
		return ""
	}
	if s := strings.TrimSpace(p.GoImport); s != "" {
		return s
	}
	return strings.TrimSpace(p.Name)
}

// ModFile represents a parsed _mod.gox / _mods.gox configuration file.
type ModFile struct {
	FileName string
	RootDir  string
	Pkg      *PkgMeta
	Aliases  map[string]string
	Entries  []Entry
	Warnings diag.List

	goModOnce    sync.Once
	goModAliases map[string]string
}

// IsPackage reports whether this _mod.gox declares a reusable package with an entry point.
func (m *ModFile) IsPackage() bool {
	return m != nil && m.Pkg != nil && m.Pkg.Entry != ""
}

// EntryPath returns the resolved filesystem path to the package entry file, or "" if none.
func (m *ModFile) EntryPath() string {
	if !m.IsPackage() {
		return ""
	}
	if m.RootDir != "" {
		return filepath.Join(m.RootDir, filepath.FromSlash(m.Pkg.Entry))
	}
	return filepath.Clean(m.Pkg.Entry)
}

// LoadOptions configures how _mod.gox paths are validated.
type LoadOptions struct {
	AllowLocalExt bool
}

// Load reads, parses, and validates _mod.gox (or _mods.gox) from the given directory.
func Load(dir string) (*ModFile, error) {
	return LoadWithOptions(dir, LoadOptions{})
}

// LoadWithOptions reads, parses, and validates _mod.gox (or _mods.gox) with custom options.
func LoadWithOptions(dir string, opts LoadOptions) (*ModFile, error) {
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
	if diags := mf.ValidatePathsWithOptions(opts); diags.HasErrors() {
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

	resolved := filepath.Clean(target)
	if len(parts) == 2 && parts[1] != "" {
		resolved = filepath.Clean(filepath.Join(target, parts[1]))
		if rel, err := filepath.Rel(filepath.Clean(target), resolved); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return "", fmt.Errorf("import path %q escapes alias %q in %s", importPath, alias, m.FileName)
		}
		for otherAlias, otherTarget := range m.Aliases {
			if otherAlias == alias {
				continue
			}
			cleanOther := filepath.Clean(otherTarget)
			if resolved == cleanOther || isNestedSubdir(cleanOther, resolved) {
				return "", fmt.Errorf("import path %q targets module %q in %s; use %q directly", importPath, otherAlias, m.FileName, otherAlias)
			}
		}
	}

	if m.RootDir != "" && !filepath.IsAbs(resolved) {
		return filepath.Join(m.RootDir, resolved), nil
	}
	return resolved, nil
}
