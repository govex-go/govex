package vex

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/newoxanamerym/GoVex/internal/diag"
	"github.com/newoxanamerym/GoVex/internal/parser"
)

// resolveCSSImport validates and resolves `.css` files in `from "<alias>" use "<file>.css"` (E004).
func (c *compiler) resolveCSSImport(imp parser.GoxImport, targetPath string, errs *diag.List) {
	for _, fileName := range imp.Files {
		if !strings.HasSuffix(strings.ToLower(fileName), ".css") {
			*errs = append(*errs, diag.Diagnostic{
				File:     c.diagFile(),
				Line:     imp.Line,
				Code:     "E004",
				Severity: diag.Error,
				Message: fmt.Sprintf(
					"expected a .css file in from-use string import, got %q",
					fileName,
				),
			})
			continue
		}
		if strings.Contains(fileName, "..") {
			*errs = append(*errs, diag.Diagnostic{
				File:     c.diagFile(),
				Line:     imp.Line,
				Code:     "E004",
				Severity: diag.Error,
				Message: fmt.Sprintf(
					"invalid CSS path %q: path traversal is not allowed",
					fileName,
				),
			})
			continue
		}
		var fullPath string
		if info, statErr := os.Stat(targetPath); statErr == nil && !info.IsDir() {
			if filepath.Base(targetPath) == fileName {
				fullPath = targetPath
			} else {
				fullPath = filepath.Join(filepath.Dir(targetPath), "__missing__")
			}
		} else {
			fullPath = filepath.Join(targetPath, filepath.FromSlash(fileName))
		}
		fi, statErr := os.Stat(fullPath)
		if statErr != nil || fi.IsDir() {
			var avail []string
			if info, err := os.Stat(targetPath); err == nil {
				if !info.IsDir() && strings.HasSuffix(strings.ToLower(targetPath), ".css") {
					avail = append(avail, filepath.Base(targetPath))
				} else if entries, err := os.ReadDir(targetPath); err == nil {
					for _, e := range entries {
						if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".css") {
							avail = append(avail, e.Name())
						}
					}
					sort.Strings(avail)
				}
			}
			var hints []string
			if len(avail) > 0 {
				hints = append(hints, "available stylesheets: "+strings.Join(avail, ", "))
				if suggestion := diag.DidYouMean(fileName, avail); suggestion != "" {
					hints = append(hints, fmt.Sprintf("did you mean %q?", suggestion))
				}
			}
			*errs = append(*errs, diag.Diagnostic{
				File:     c.diagFile(),
				Line:     imp.Line,
				Code:     "E004",
				Severity: diag.Error,
				Message: fmt.Sprintf(
					"CSS file %q not found in alias %q (%s)",
					fileName,
					imp.From,
					targetPath,
				),
				Hints: hints,
			})
			continue
		}
		c.resolvedCSSFiles = append(c.resolvedCSSFiles, fullPath)
	}
}

// resolveNamedGoxImport resolves `from "<alias>" use { Comp [as Alias], ... }` imports (E031).
func (c *compiler) resolveNamedGoxImport(
	imp parser.GoxImport,
	modules map[string]*scannedGoxModule,
	errs *diag.List,
) {
	for _, item := range imp.Items {
		var foundMod string
		var foundParams []parser.Param
		var isRouteSymbol bool
		var unexported *scannedComp
		var unexportedRoute *scannedRoute
		var unexportedMod string

		modNames := make([]string, 0, len(modules))
		for modName := range modules {
			modNames = append(modNames, modName)
		}
		sort.Strings(modNames)

		for _, modName := range modNames {
			modInfo := modules[modName]
			if compInfo, ok := modInfo.Components[item.Name]; ok {
				if compInfo.Exported {
					foundMod = modName
					foundParams = compInfo.Params
					break
				}
				cp := compInfo
				unexported = &cp
				unexportedMod = modName
			}
			if routeInfo, ok := modInfo.Routes[item.Name]; ok {
				if routeInfo.Exported {
					foundMod = modName
					isRouteSymbol = true
					break
				}
				cp := routeInfo
				unexportedRoute = &cp
				unexportedMod = modName
			}
		}

		if foundMod == "" {
			var hints []string
			modLabel := imp.From
			if unexported != nil {
				modLabel = unexportedMod
				hints = append(
					hints,
					fmt.Sprintf(
						"add \"export\" before \"component %s\" (%s:%d)",
						item.Name,
						filepath.Base(unexported.File),
						unexported.Line,
					),
				)
			} else if unexportedRoute != nil {
				modLabel = unexportedMod
				hints = append(hints, fmt.Sprintf("add \"export\" before \"routes %s\" (%s:%d)", item.Name, filepath.Base(unexportedRoute.File), unexportedRoute.Line))
			}
			*errs = append(*errs, diag.Diagnostic{
				File:     c.diagFile(),
				Line:     imp.Line,
				Code:     "E031",
				Severity: diag.Error,
				Message:  fmt.Sprintf("%q is not exported by module %q", item.Name, modLabel),
				Hints:    hints,
			})
			continue
		}

		if c.opts.GenModule != "" {
			goAlias := c.ensureResolvedImport(foundMod, genImportPath(c.opts.GenModule, c.opts.GenPrefix, foundMod))
			c.namedGoxAliases[goAlias] = true
			localName := item.Name
			if item.Alias != "" {
				localName = item.Alias
			}
			if isRouteSymbol {
				c.routeSymbols[localName] = goAlias + "." + item.Name
			} else {
				c.compSymbols[localName] = goAlias + ".New" + item.Name
				c.compParams[localName] = foundParams
			}
		}
	}
}

// resolveNamespaceGoxImport resolves default / module namespace imports `from "ui" use ui [as alias]` (E030/E031).
func (c *compiler) resolveNamespaceGoxImport(
	imp parser.GoxImport,
	targetPath string,
	modules map[string]*scannedGoxModule,
	errs *diag.List,
) {
	if len(imp.Items) == 0 {
		return
	}
	item := imp.Items[0]
	modInfo, ok := modules[item.Name]
	if !ok {
		*errs = append(*errs, diag.Diagnostic{
			File:     c.diagFile(),
			Line:     imp.Line,
			Code:     "E030",
			Severity: diag.Error,
			Message: fmt.Sprintf(
				"no GoX module \"mod %s\" found in %q (%s)",
				item.Name,
				imp.From,
				targetPath,
			),
		})
		return
	}
	hasAnyExport := false
	for _, comp := range modInfo.Components {
		if comp.Exported {
			hasAnyExport = true
			break
		}
	}
	if !hasAnyExport {
		for _, rb := range modInfo.Routes {
			if rb.Exported {
				hasAnyExport = true
				break
			}
		}
	}
	if !hasAnyExport {
		*errs = append(*errs, diag.Diagnostic{
			File:     c.diagFile(),
			Line:     imp.Line,
			Code:     "E031",
			Severity: diag.Error,
			Message:  fmt.Sprintf("module %q has no exported components or routes", item.Name),
		})
		return
	}
	if c.opts.GenModule != "" {
		localAlias := item.Name
		if item.Alias != "" {
			localAlias = item.Alias
		}
		c.resolvedImports = append(c.resolvedImports, resolvedGoxImport{
			Alias: localAlias,
			Path:  genImportPath(c.opts.GenModule, c.opts.GenPrefix, item.Name),
		})
		c.nsModules[localAlias] = modInfo
	}
}
