package modfile

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// GoModuleAliases returns a read-only map from _mod.gox extension alias (or this
// package's own pkg.name) to the extension's Go module path declared in its go.mod.
// Regular app aliases that do not point to a GoVex package with a go.mod are excluded.
func (m *ModFile) GoModuleAliases() map[string]string {
	if m == nil {
		return nil
	}
	m.goModOnce.Do(func() {
		aliases := make(map[string]string)
		rootClean := ""
		if m.RootDir != "" {
			rootClean = filepath.Clean(m.RootDir)
		}
		for _, alias := range m.AliasNames() {
			dir, err := m.Resolve(alias)
			if err != nil || dir == "" {
				continue
			}
			dirClean := filepath.Clean(dir)
			if rootClean != "" && dirClean == rootClean {
				continue
			}
			modPath := readGoModModulePath(filepath.Join(dirClean, "go.mod"))
			if modPath == "" {
				continue
			}
			pkgMF, err := LoadWithOptions(dirClean, LoadOptions{AllowLocalExt: true})
			if err != nil || !pkgMF.IsPackage() {
				continue
			}
			aliases[alias] = modPath
			if goImp := strings.TrimSpace(pkgMF.Pkg.GoImport); goImp != "" && aliases[goImp] == "" {
				if _, taken := m.Aliases[goImp]; !taken {
					aliases[goImp] = modPath
				}
			}
		}
		if m.IsPackage() && m.RootDir != "" {
			if goImp := m.Pkg.EffectiveGoImport(); goImp != "" && aliases[goImp] == "" {
				if modPath := readGoModModulePath(filepath.Join(m.RootDir, "go.mod")); modPath != "" {
					aliases[goImp] = modPath
				}
			}
		}
		m.goModAliases = aliases
	})
	return m.goModAliases
}

// ResolveGoModuleAlias rewrites `alias` or `alias/subpkg` to the extension's Go module
// path when `alias` maps to a GoVex package extension declaring a go.mod module.
func (m *ModFile) ResolveGoModuleAlias(importPath string) (string, bool) {
	if m == nil || importPath == "" {
		return importPath, false
	}
	base, rest, hasRest := strings.Cut(importPath, "/")
	modPath := m.GoModuleAliases()[base]
	if modPath == "" {
		return importPath, false
	}
	if hasRest {
		if rest == "" {
			return importPath, false
		}
		for _, seg := range strings.Split(rest, "/") {
			if seg == "" || seg == "." || seg == ".." {
				return importPath, false
			}
		}
		return modPath + "/" + rest, true
	}
	return modPath, true
}

func readGoModModulePath(goModPath string) string {
	data, err := os.ReadFile(goModPath)
	if err != nil {
		return ""
	}
	for _, rawLine := range strings.Split(string(data), "\n") {
		line := rawLine
		if idx := strings.Index(line, "//"); idx >= 0 {
			line = line[:idx]
		}
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "module") {
			continue
		}
		rest := strings.TrimPrefix(line, "module")
		if rest == "" || (rest[0] != ' ' && rest[0] != '\t') {
			continue
		}
		tok := strings.TrimSpace(rest)
		if strings.HasPrefix(tok, "\"") {
			unquoted, err := strconv.Unquote(tok)
			if err != nil {
				return ""
			}
			return strings.TrimSpace(unquoted)
		}
		if fields := strings.Fields(tok); len(fields) > 0 {
			return fields[0]
		}
		return ""
	}
	return ""
}
