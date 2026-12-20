package vex

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/newoxanamerym/GoVex/internal/diag"
	"github.com/newoxanamerym/GoVex/internal/modfile"
	"github.com/newoxanamerym/GoVex/internal/parser"
)

// PackageGenPrefix returns the deterministic, collision-free sub-prefix under `gen/`
// for an isolated package directory (e.g. "__pkg__/vex_toast_a3f9c12b").
func PackageGenPrefix(pkgRoot string) string {
	clean := filepath.Clean(pkgRoot)
	if abs, err := filepath.Abs(clean); err == nil {
		clean = abs
	}
	sum := sha256.Sum256([]byte(filepath.ToSlash(clean)))
	hash8 := hex.EncodeToString(sum[:4])

	base := filepath.Base(clean)
	if idx := strings.IndexByte(base, '@'); idx > 0 {
		base = base[:idx]
	}
	var slug strings.Builder
	for _, r := range strings.ToLower(base) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			slug.WriteRune(r)
		} else if r == '-' || r == '_' {
			slug.WriteByte('_')
		}
	}
	s := strings.Trim(slug.String(), "_")
	if s == "" {
		s = "pkg"
	}
	return "__pkg__/" + s + "_" + hash8
}

func genImportPath(genModule, genPrefix, modName string) string {
	if genPrefix != "" {
		return genModule + "/gen/" + strings.Trim(genPrefix, "/") + "/" + modName
	}
	return genModule + "/gen/" + modName
}

func loadPackageModFile(dir string) (*modfile.ModFile, bool) {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return nil, false
	}
	mf, err := modfile.Load(dir)
	if err != nil || !mf.IsPackage() {
		return nil, false
	}
	return mf, true
}

func checkPackageSubpathBypass(mf *modfile.ModFile, impFrom string) (baseAlias, pkgName string, blocked bool) {
	if mf == nil || !strings.Contains(impFrom, "/") || strings.HasPrefix(impFrom, "./") || strings.HasPrefix(impFrom, "../") {
		return "", "", false
	}
	baseAlias = strings.SplitN(impFrom, "/", 2)[0]
	rootTarget, err := mf.Resolve(baseAlias)
	if err != nil {
		return "", "", false
	}
	pkgMF, ok := loadPackageModFile(rootTarget)
	if !ok {
		return "", "", false
	}
	name := pkgMF.Pkg.Name
	if name == "" {
		name = baseAlias
	}
	return baseAlias, name, true
}

type exportedSymbol struct {
	GenPrefix string
	ModName   string
	OrigName  string
	Params    []parser.Param
	IsRoute   bool
}

type packageSurface struct {
	ModName    string
	GenPrefix  string
	Components map[string]exportedSymbol
	Routes     map[string]exportedSymbol
	CSSFiles   map[string]string // requested file name -> resolved absolute file path
}

func sortedMapKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func packageRootKey(dir string) string {
	clean := filepath.Clean(dir)
	if abs, err := filepath.Abs(clean); err == nil {
		return abs
	}
	return clean
}

func recordExportedSymbol(
	dst map[string]exportedSymbol,
	kind string,
	exposed string,
	sym exportedSymbol,
	file string,
	line int,
	errs *diag.List,
) {
	if prev, exists := dst[exposed]; exists {
		*errs = append(*errs, diag.Diagnostic{
			File:     file,
			Line:     line,
			Code:     "E035",
			Severity: diag.Error,
			Message: fmt.Sprintf(
				"duplicate exported %s %q in package entry (already exported from %s.%s, conflicting with %s.%s)",
				kind, exposed, prev.ModName, prev.OrigName, sym.ModName, sym.OrigName,
			),
		})
		return
	}
	dst[exposed] = sym
}

func resolvePackageSurface(pkgMF *modfile.ModFile, opts Options) (*packageSurface, diag.List) {
	if opts.Scans == nil {
		return resolvePackageSurfaceUncached(pkgMF, opts, make(map[string]bool))
	}
	// Consumers load separate ModFile instances for the same package.
	key := struct{ root, entry string }{pkgMF.RootDir, pkgMF.EntryPath()}
	resolve, _ := opts.Scans.surfaces.LoadOrStore(key, sync.OnceValues(func() (*packageSurface, diag.List) {
		return resolvePackageSurfaceUncached(pkgMF, opts, make(map[string]bool))
	}))
	return resolve.(func() (*packageSurface, diag.List))()
}

func resolvePackageSurfaceUncached(pkgMF *modfile.ModFile, opts Options, visiting map[string]bool) (*packageSurface, diag.List) {
	var errs diag.List
	entryPath := pkgMF.EntryPath()
	rootKey := packageRootKey(pkgMF.RootDir)
	if visiting[rootKey] {
		errs = append(errs, diag.Diagnostic{
			File:     entryPath,
			Line:     1,
			Code:     "E032",
			Severity: diag.Error,
			Message:  fmt.Sprintf("package re-export cycle involving %q", pkgMF.RootDir),
		})
		return nil, errs
	}
	visiting[rootKey] = true
	defer delete(visiting, rootKey)

	entryAST, err := opts.parseFile(entryPath)
	if err != nil {
		errs = append(errs, diag.Diagnostic{
			File:     entryPath,
			Line:     1,
			Code:     "E035",
			Severity: diag.Error,
			Message:  fmt.Sprintf("failed to parse package entry %q: %v", pkgMF.Pkg.Entry, err),
		})
		return nil, errs
	}

	entryMod := EffectiveModuleName(entryPath, entryAST.Module, pkgMF)
	surface := &packageSurface{
		ModName:    entryMod,
		GenPrefix:  PackageGenPrefix(pkgMF.RootDir),
		Components: make(map[string]exportedSymbol),
		Routes:     make(map[string]exportedSymbol),
		CSSFiles:   make(map[string]string),
	}

	for _, comp := range entryAST.Components {
		if comp.Exported {
			recordExportedSymbol(surface.Components, "component", comp.Name, exportedSymbol{
				GenPrefix: surface.GenPrefix,
				ModName:   entryMod,
				OrigName:  comp.Name,
				Params:    comp.Params,
			}, entryPath, comp.Line, &errs)
		}
	}
	for _, rb := range entryAST.Routes {
		if rb.Exported {
			recordExportedSymbol(surface.Routes, "route", rb.Name, exportedSymbol{
				GenPrefix: surface.GenPrefix,
				ModName:   entryMod,
				OrigName:  rb.Name,
				IsRoute:   true,
			}, entryPath, rb.Line, &errs)
		}
	}

	pkgOpts := opts
	pkgOpts.ModFile = pkgMF
	pkgOpts.GenPrefix = surface.GenPrefix
	pkgOpts.SourceFile = entryPath
	pkgOpts.SourceDir = filepath.Dir(entryPath)

	for _, imp := range entryAST.GoxImports {
		if !imp.IsExport {
			continue
		}
		if baseAlias, pkgName, blocked := checkPackageSubpathBypass(pkgMF, imp.From); blocked {
			errs = append(errs, diag.Diagnostic{
				File:     entryPath,
				Line:     imp.Line,
				Code:     "E036",
				Severity: diag.Error,
				Message:  fmt.Sprintf("cannot import internal subpath %q of encapsulated package %q", imp.From, pkgName),
				Hints:    []string{fmt.Sprintf("import from %q directly", baseAlias)},
			})
			continue
		}
		targetPath, rErr := pkgMF.Resolve(imp.From)
		if rErr != nil {
			errs = append(errs, diag.Diagnostic{
				File:     entryPath,
				Line:     imp.Line,
				Code:     "E001",
				Severity: diag.Error,
				Message:  fmt.Sprintf("unknown alias %q in package entry %s", imp.From, pkgMF.FileName),
			})
			continue
		}
		if subMF, isEncap := loadPackageModFile(targetPath); isEncap {
			subSurface, subErrs := resolvePackageSurfaceUncached(subMF, pkgOpts, visiting)
			if subErrs.HasErrors() {
				errs = append(errs, subErrs...)
				continue
			}
			if imp.IsCSS {
				for _, f := range imp.Files {
					fullPath, ok := subSurface.CSSFiles[f]
					if !ok {
						errs = append(errs, diag.Diagnostic{
							File:     entryPath,
							Line:     imp.Line,
							Code:     "E004",
							Severity: diag.Error,
							Message:  fmt.Sprintf("CSS file %q is not exported by package %q", f, imp.From),
						})
						continue
					}
					surface.CSSFiles[f] = fullPath
				}
				continue
			}
			if imp.IsWildcard {
				for _, name := range sortedMapKeys(subSurface.Components) {
					recordExportedSymbol(surface.Components, "component", name, subSurface.Components[name], entryPath, imp.Line, &errs)
				}
				for _, name := range sortedMapKeys(subSurface.Routes) {
					recordExportedSymbol(surface.Routes, "route", name, subSurface.Routes[name], entryPath, imp.Line, &errs)
				}
				continue
			}
			for _, item := range imp.Items {
				exposed := item.Name
				if item.Alias != "" {
					exposed = item.Alias
				}
				if sym, ok := subSurface.Components[item.Name]; ok {
					recordExportedSymbol(surface.Components, "component", exposed, sym, entryPath, imp.Line, &errs)
					continue
				}
				if sym, ok := subSurface.Routes[item.Name]; ok {
					recordExportedSymbol(surface.Routes, "route", exposed, sym, entryPath, imp.Line, &errs)
					continue
				}
				errs = append(errs, diag.Diagnostic{
					File:     entryPath,
					Line:     imp.Line,
					Code:     "E031",
					Severity: diag.Error,
					Message:  fmt.Sprintf("%q is not exported by package %q", item.Name, imp.From),
				})
			}
			continue
		}
		if imp.IsCSS {
			for _, f := range imp.Files {
				fullPath, ok := resolveSingleCSSPath(targetPath, f)
				if ok {
					surface.CSSFiles[f] = fullPath
				}
			}
			continue
		}
		modules := pkgOpts.scanGoxModules(targetPath)
		modNames := sortedMapKeys(modules)
		if imp.IsWildcard {
			for _, m := range modNames {
				modInfo := modules[m]
				for _, name := range sortedMapKeys(modInfo.Components) {
					compInfo := modInfo.Components[name]
					if compInfo.Exported {
						recordExportedSymbol(surface.Components, "component", name, exportedSymbol{
							GenPrefix: surface.GenPrefix,
							ModName:   m,
							OrigName:  name,
							Params:    compInfo.Params,
						}, entryPath, imp.Line, &errs)
					}
				}
				for _, name := range sortedMapKeys(modInfo.Routes) {
					routeInfo := modInfo.Routes[name]
					if routeInfo.Exported {
						recordExportedSymbol(surface.Routes, "route", name, exportedSymbol{
							GenPrefix: surface.GenPrefix,
							ModName:   m,
							OrigName:  name,
							IsRoute:   true,
						}, entryPath, imp.Line, &errs)
					}
				}
			}
			continue
		}
		for _, item := range imp.Items {
			exposed := item.Name
			if item.Alias != "" {
				exposed = item.Alias
			}
			found := false
			for _, m := range modNames {
				modInfo := modules[m]
				if compInfo, ok := modInfo.Components[item.Name]; ok && compInfo.Exported {
					recordExportedSymbol(surface.Components, "component", exposed, exportedSymbol{
						GenPrefix: surface.GenPrefix,
						ModName:   m,
						OrigName:  item.Name,
						Params:    compInfo.Params,
					}, entryPath, imp.Line, &errs)
					found = true
				}
				if routeInfo, ok := modInfo.Routes[item.Name]; ok && routeInfo.Exported {
					recordExportedSymbol(surface.Routes, "route", exposed, exportedSymbol{
						GenPrefix: surface.GenPrefix,
						ModName:   m,
						OrigName:  item.Name,
						IsRoute:   true,
					}, entryPath, imp.Line, &errs)
					found = true
				}
			}
			if !found {
				errs = append(errs, diag.Diagnostic{
					File:     entryPath,
					Line:     imp.Line,
					Code:     "E031",
					Severity: diag.Error,
					Message:  fmt.Sprintf("%q is not exported by module %q", item.Name, imp.From),
				})
			}
		}
	}

	return surface, errs
}

func resolveSingleCSSPath(targetPath, fileName string) (string, bool) {
	if strings.Contains(fileName, "..") || !strings.HasSuffix(strings.ToLower(fileName), ".css") {
		return "", false
	}
	var fullPath string
	if info, err := os.Stat(targetPath); err == nil && !info.IsDir() {
		if filepath.Base(targetPath) == fileName {
			fullPath = targetPath
		} else {
			return "", false
		}
	} else {
		fullPath = filepath.Join(targetPath, filepath.FromSlash(fileName))
	}
	fi, err := os.Stat(fullPath)
	if err != nil || fi.IsDir() {
		return "", false
	}
	return fullPath, true
}

func (c *compiler) isPackageEntryFile() bool {
	if c.opts.ModFile == nil || !c.opts.ModFile.IsPackage() || c.opts.SourceFile == "" {
		return false
	}
	return filepath.Clean(c.opts.SourceFile) == filepath.Clean(c.opts.ModFile.EntryPath())
}

func (c *compiler) initReexportTracker() {
	if c.reexportedComps != nil {
		return
	}
	c.reexportedComps = make(map[string]exportedSymbol)
	c.reexportedRoutes = make(map[string]exportedSymbol)
	entryMod := EffectiveModuleName(c.opts.SourceFile, c.file.Module, c.opts.ModFile)
	for _, comp := range c.file.Components {
		if comp.Exported {
			c.reexportedComps[comp.Name] = exportedSymbol{
				GenPrefix: c.opts.GenPrefix,
				ModName:   entryMod,
				OrigName:  comp.Name,
				Params:    comp.Params,
			}
		}
	}
	for _, rb := range c.file.Routes {
		if rb.Exported {
			c.reexportedRoutes[rb.Name] = exportedSymbol{
				GenPrefix: c.opts.GenPrefix,
				ModName:   entryMod,
				OrigName:  rb.Name,
				IsRoute:   true,
			}
		}
	}
}

func (c *compiler) validateReexport(imp parser.GoxImport, targetPath string, errs *diag.List) {
	if !c.isPackageEntryFile() {
		*errs = append(*errs, diag.Diagnostic{
			File:     c.diagFile(),
			Line:     imp.Line,
			Code:     "E035",
			Severity: diag.Error,
			Message:  "re-export 'from ... export ...' is only allowed in a package entry file declared via pkg { entry -> ... }",
		})
		return
	}
	c.initReexportTracker()

	if subMF, isEncap := loadPackageModFile(targetPath); isEncap {
		visiting := map[string]bool{packageRootKey(c.opts.ModFile.RootDir): true}
		subSurface, subErrs := resolvePackageSurfaceUncached(subMF, c.opts, visiting)
		if subErrs.HasErrors() {
			*errs = append(*errs, subErrs...)
			return
		}
		if imp.IsCSS {
			for _, fileName := range imp.Files {
				if _, ok := subSurface.CSSFiles[fileName]; !ok {
					*errs = append(*errs, diag.Diagnostic{
						File:     c.diagFile(),
						Line:     imp.Line,
						Code:     "E004",
						Severity: diag.Error,
						Message:  fmt.Sprintf("CSS file %q is not exported by package %q", fileName, imp.From),
					})
				}
			}
			return
		}
		if imp.IsWildcard {
			if len(subSurface.Components) == 0 && len(subSurface.Routes) == 0 {
				*errs = append(*errs, diag.Diagnostic{
					File:     c.diagFile(),
					Line:     imp.Line,
					Code:     "E031",
					Severity: diag.Error,
					Message:  fmt.Sprintf("package %q has no exported components or routes for 'export *'", imp.From),
				})
				return
			}
			for _, name := range sortedMapKeys(subSurface.Components) {
				recordExportedSymbol(c.reexportedComps, "component", name, subSurface.Components[name], c.diagFile(), imp.Line, errs)
			}
			for _, name := range sortedMapKeys(subSurface.Routes) {
				recordExportedSymbol(c.reexportedRoutes, "route", name, subSurface.Routes[name], c.diagFile(), imp.Line, errs)
			}
			return
		}
		for _, item := range imp.Items {
			exposed := item.Name
			if item.Alias != "" {
				exposed = item.Alias
			}
			if sym, ok := subSurface.Components[item.Name]; ok {
				recordExportedSymbol(c.reexportedComps, "component", exposed, sym, c.diagFile(), imp.Line, errs)
				continue
			}
			if sym, ok := subSurface.Routes[item.Name]; ok {
				recordExportedSymbol(c.reexportedRoutes, "route", exposed, sym, c.diagFile(), imp.Line, errs)
				continue
			}
			*errs = append(*errs, diag.Diagnostic{
				File:     c.diagFile(),
				Line:     imp.Line,
				Code:     "E031",
				Severity: diag.Error,
				Message:  fmt.Sprintf("%q is not exported by package %q", item.Name, imp.From),
			})
		}
		return
	}

	if imp.IsCSS {
		c.resolveCSSImport(imp, targetPath, errs)
		return
	}
	modules := c.opts.scanGoxModules(targetPath)
	if len(modules) == 0 {
		*errs = append(*errs, diag.Diagnostic{
			File:     c.diagFile(),
			Line:     imp.Line,
			Code:     "E001",
			Severity: diag.Error,
			Message:  fmt.Sprintf("no .gox module found in %q (%s)", imp.From, targetPath),
		})
		return
	}
	modNames := sortedMapKeys(modules)
	if imp.IsWildcard {
		hasAny := false
		for _, m := range modNames {
			modInfo := modules[m]
			for _, name := range sortedMapKeys(modInfo.Components) {
				comp := modInfo.Components[name]
				if comp.Exported {
					hasAny = true
					recordExportedSymbol(c.reexportedComps, "component", name, exportedSymbol{
						GenPrefix: c.opts.GenPrefix,
						ModName:   m,
						OrigName:  name,
						Params:    comp.Params,
					}, c.diagFile(), imp.Line, errs)
				}
			}
			for _, name := range sortedMapKeys(modInfo.Routes) {
				rb := modInfo.Routes[name]
				if rb.Exported {
					hasAny = true
					recordExportedSymbol(c.reexportedRoutes, "route", name, exportedSymbol{
						GenPrefix: c.opts.GenPrefix,
						ModName:   m,
						OrigName:  name,
						IsRoute:   true,
					}, c.diagFile(), imp.Line, errs)
				}
			}
		}
		if !hasAny {
			*errs = append(*errs, diag.Diagnostic{
				File:     c.diagFile(),
				Line:     imp.Line,
				Code:     "E031",
				Severity: diag.Error,
				Message:  fmt.Sprintf("module %q has no exported components or routes for 'export *'", imp.From),
			})
		}
		return
	}
	// Validate named re-exports deterministically without mutating local render scope.
	for _, item := range imp.Items {
		exposed := item.Name
		if item.Alias != "" {
			exposed = item.Alias
		}
		found := false
		var unexported *scannedComp
		var unexportedRoute *scannedRoute
		var unexportedMod string

		for _, m := range modNames {
			modInfo := modules[m]
			if compInfo, ok := modInfo.Components[item.Name]; ok {
				if compInfo.Exported {
					recordExportedSymbol(c.reexportedComps, "component", exposed, exportedSymbol{
						GenPrefix: c.opts.GenPrefix,
						ModName:   m,
						OrigName:  item.Name,
						Params:    compInfo.Params,
					}, c.diagFile(), imp.Line, errs)
					found = true
				} else if unexported == nil {
					cp := compInfo
					unexported = &cp
					unexportedMod = m
				}
			}
			if routeInfo, ok := modInfo.Routes[item.Name]; ok {
				if routeInfo.Exported {
					recordExportedSymbol(c.reexportedRoutes, "route", exposed, exportedSymbol{
						GenPrefix: c.opts.GenPrefix,
						ModName:   m,
						OrigName:  item.Name,
						IsRoute:   true,
					}, c.diagFile(), imp.Line, errs)
					found = true
				} else if unexportedRoute == nil {
					cp := routeInfo
					unexportedRoute = &cp
					unexportedMod = m
				}
			}
		}
		if !found {
			var hints []string
			modLabel := imp.From
			if unexported != nil {
				modLabel = unexportedMod
				hints = append(hints, fmt.Sprintf("add \"export\" before \"component %s\" (%s:%d)", item.Name, filepath.Base(unexported.File), unexported.Line))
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
		}
	}
}

func (c *compiler) ensureEncapSymbolImport(nsAlias string, surface *packageSurface, sym exportedSymbol) string {
	prefix := sym.GenPrefix
	if prefix == "" {
		prefix = surface.GenPrefix
	}
	preferred := sym.ModName
	if nsAlias != "" && prefix == surface.GenPrefix && sym.ModName == surface.ModName {
		preferred = nsAlias
	}
	if c.opts.GenModule == "" {
		return preferred
	}
	return c.ensureResolvedImport(preferred, genImportPath(c.opts.GenModule, prefix, sym.ModName))
}

func (c *compiler) resolveEncapsulatedImport(
	imp parser.GoxImport,
	pkgMF *modfile.ModFile,
	errs *diag.List,
) {
	surface, surfErrs := resolvePackageSurface(pkgMF, c.opts)
	if surfErrs.HasErrors() {
		*errs = append(*errs, surfErrs...)
		return
	}

	if imp.IsCSS {
		for _, fileName := range imp.Files {
			fullPath, ok := surface.CSSFiles[fileName]
			if !ok {
				*errs = append(*errs, diag.Diagnostic{
					File:     c.diagFile(),
					Line:     imp.Line,
					Code:     "E004",
					Severity: diag.Error,
					Message:  fmt.Sprintf("CSS file %q is not exported by package %q", fileName, imp.From),
				})
				continue
			}
			c.resolvedCSSFiles = append(c.resolvedCSSFiles, fullPath)
		}
		return
	}

	if imp.IsNamed {
		for _, item := range imp.Items {
			localName := item.Name
			if item.Alias != "" {
				localName = item.Alias
			}
			if sym, ok := surface.Components[item.Name]; ok {
				if c.opts.GenModule != "" {
					goAlias := c.ensureEncapSymbolImport("", surface, sym)
					c.compSymbols[localName] = goAlias + ".New" + sym.OrigName
					c.compParams[localName] = sym.Params
				}
				continue
			}
			if sym, ok := surface.Routes[item.Name]; ok {
				if c.opts.GenModule != "" {
					goAlias := c.ensureEncapSymbolImport("", surface, sym)
					c.routeSymbols[localName] = goAlias + "." + sym.OrigName
				}
				continue
			}
			*errs = append(*errs, diag.Diagnostic{
				File:     c.diagFile(),
				Line:     imp.Line,
				Code:     "E031",
				Severity: diag.Error,
				Message:  fmt.Sprintf("%q is not exported by package %q", item.Name, imp.From),
			})
		}
		return
	}

	// Namespace import on an encapsulated package (`from "toast" use toast`):
	// only expose symbols that are part of the entry's public surface.
	if len(imp.Items) == 0 {
		return
	}
	item := imp.Items[0]
	if item.Name != surface.ModName {
		*errs = append(*errs, diag.Diagnostic{
			File:     c.diagFile(),
			Line:     imp.Line,
			Code:     "E030",
			Severity: diag.Error,
			Message:  fmt.Sprintf("no GoX module \"mod %s\" exported by package %q", item.Name, imp.From),
		})
		return
	}
	if len(surface.Components) == 0 && len(surface.Routes) == 0 {
		*errs = append(*errs, diag.Diagnostic{
			File:     c.diagFile(),
			Line:     imp.Line,
			Code:     "E031",
			Severity: diag.Error,
			Message:  fmt.Sprintf("package %q has no exported components or routes", imp.From),
		})
		return
	}
	localAlias := item.Name
	if item.Alias != "" {
		localAlias = item.Alias
	}
	modInfo := &scannedGoxModule{
		Name:       surface.ModName,
		Effective:  surface.ModName,
		Components: make(map[string]scannedComp, len(surface.Components)),
		Routes:     make(map[string]scannedRoute, len(surface.Routes)),
	}
	for name, sym := range surface.Components {
		modInfo.Components[name] = scannedComp{
			Exported: true,
			Params:   sym.Params,
		}
	}
	for name := range surface.Routes {
		modInfo.Routes[name] = scannedRoute{
			Exported: true,
		}
	}
	c.nsModules[localAlias] = modInfo
	c.nsEncapSurfaces[localAlias] = surface
}
