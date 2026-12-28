package vex

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/govex-go/govex/internal/diag"
)

// registerSameModuleComponents registers components and routes in the current file and sibling .gox files in SourceDir.
func (c *compiler) registerSameModuleComponents() {
	sameModCtor := func(name string, exported bool) string {
		if exported {
			return "New" + name
		}
		return "new" + upperFirst(name)
	}
	for _, comp := range c.file.Components {
		c.compSymbols[comp.Name] = sameModCtor(comp.Name, comp.Exported)
		c.compParams[comp.Name] = comp.Params
	}
	for _, rb := range c.file.Routes {
		if rb.Name != "" {
			c.routeSymbols[rb.Name] = rb.Name
		}
	}
	if c.opts.SourceDir != "" {
		if mods := c.opts.scanGoxModules(c.opts.SourceDir); len(mods) > 0 {
			eff := EffectiveModuleName(c.opts.SourceFile, c.file.Module, c.opts.ModFile)
			if sameMod, ok := mods[eff]; ok {
				for compName, info := range sameMod.Components {
					c.compSymbols[compName] = sameModCtor(compName, info.Exported)
					c.compParams[compName] = info.Params
				}
				for rName := range sameMod.Routes {
					c.routeSymbols[rName] = rName
				}
			}
		}
	}
}

// validateGoImports strictly reserves `import (...)` / `import "..."` for Go packages (rejects CSS & relative imports).
func (c *compiler) validateGoImports(errs *diag.List) {
	for _, goImp := range c.file.GoImports {
		if IsLegacyStylesImport(goImp.Path) {
			*errs = append(*errs, diag.Diagnostic{
				File:     c.diagFile(),
				Line:     goImp.Line,
				Code:     "E006",
				Severity: diag.Error,
				Message:  fmt.Sprintf("legacy virtual import %q has been removed", goImp.Path),
				Hints:    []string{`use "govex/styles" instead (works in both .gox and .go files)`},
			})
			continue
		}
		resolved := c.resolveGoImport(goImp.Path)
		if c.opts.GenModule == "__gox_internal__" && (strings.Contains(resolved, "/internal/") || strings.HasSuffix(resolved, "/internal")) {
			*errs = append(*errs, diag.Diagnostic{
				File:     c.diagFile(),
				Line:     goImp.Line,
				Code:     "E040",
				Severity: diag.Error,
				Message:  fmt.Sprintf("cannot import internal package %q without a root main.go", goImp.Path),
				Hints:    []string{"move shared backend packages to server/ (recommended) so auto-generated builds can import them, or add a root main.go"},
			})
			continue
		}
		if resolveBuiltinImport(goImp.Path) == RouterImportPath {
			alias := goImp.Alias
			if alias == "" {
				alias = "router"
			}
			c.routerImportAlias = alias
		}
		lower := strings.ToLower(goImp.Path)
		if strings.HasSuffix(lower, ".css") {
			*errs = append(*errs, diag.Diagnostic{
				File:     c.diagFile(),
				Line:     goImp.Line,
				Code:     "E003",
				Severity: diag.Error,
				Message:  fmt.Sprintf("CSS file %q cannot be imported via Go import", goImp.Path),
				Hints: []string{
					fmt.Sprintf(
						"declare an alias in _mod.gox and use: from \"css\" use %q",
						filepath.Base(goImp.Path),
					),
				},
			})
		} else if strings.HasPrefix(goImp.Path, "./") || strings.HasPrefix(goImp.Path, "../") {
			*errs = append(*errs, diag.Diagnostic{
				File:     c.diagFile(),
				Line:     goImp.Line,
				Code:     "E003",
				Severity: diag.Error,
				Message:  fmt.Sprintf("relative import %q is not allowed in Go import", goImp.Path),
				Hints:    []string{"use a module path from go.mod for Go packages, or from \"<alias>\" use ... with _mod.gox for GoX/CSS files"},
			})
		}
	}
}

// validateGoImportAliases rejects _mod.gox aliases used inside Go `import (...)` (E002).
func (c *compiler) validateGoImportAliases(errs *diag.List) {
	for _, goImp := range c.file.GoImports {
		if _, ok := c.opts.ModFile.ResolveGoModuleAlias(goImp.Path); ok {
			continue
		}
		base := strings.SplitN(goImp.Path, "/", 2)[0]
		if _, isAlias := c.opts.ModFile.Aliases[base]; isAlias {
			*errs = append(*errs, diag.Diagnostic{
				File:     c.diagFile(),
				Line:     goImp.Line,
				Code:     "E002",
				Severity: diag.Error,
				Message: fmt.Sprintf(
					"%q is a %s alias, not a Go package",
					goImp.Path,
					c.opts.ModFile.FileName,
				),
				Hints: []string{fmt.Sprintf("use: from %q use { ... }", goImp.Path)},
			})
		}
	}
}

// validateModuleAliasMatch checks if the current file resides in a mapped alias dir and its `mod` matches the alias (E030).
func (c *compiler) validateModuleAliasMatch(errs *diag.List) {
	if c.file.Module == "__app__" || c.file.Module == "__route__" {
		return
	}
	if c.opts.SourceFile != "" && c.opts.ModFile.RootDir != "" {
		if absSrcDir, err := filepath.Abs(filepath.Dir(c.opts.SourceFile)); err == nil {
			for _, entry := range c.opts.ModFile.Entries {
				if entry.Alias == "root" {
					continue
				}
				target, err := c.opts.ModFile.Resolve(entry.Alias)
				if err != nil {
					continue
				}
				if absTarget, err := filepath.Abs(target); err == nil && absSrcDir == absTarget {
					if c.file.Module != entry.Alias {
						*errs = append(*errs, diag.Diagnostic{
							File:     c.diagFile(),
							Line:     1,
							Code:     "E030",
							Severity: diag.Error,
							Message: fmt.Sprintf(
								"\"mod %s\" does not match alias %q (%s:%d)",
								c.file.Module,
								entry.Alias,
								c.opts.ModFile.FileName,
								entry.Line,
							),
							Hints: []string{
								fmt.Sprintf(
									"change \"mod %s\" to \"mod %s\"",
									c.file.Module,
									entry.Alias,
								),
							},
						})
					}
					break
				}
			}
		}
	}
}
