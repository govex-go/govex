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
	ModName  string
	OrigName string
	Params   []parser.Param
	IsRoute  bool
}

type packageSurface struct {
	ModName    string
	GenPrefix  string
	Components map[string]exportedSymbol
	Routes     map[string]exportedSymbol
	CSSFiles   map[string]string // requested file name -> resolved absolute file path
}

func resolvePackageSurface(pkgMF *modfile.ModFile, opts Options) (*packageSurface, diag.List) {
	if opts.Scans == nil {
		return resolvePackageSurfaceUncached(pkgMF, opts)
	}
	// Consumers load separate ModFile instances for the same package.
	key := struct{ root, entry string }{pkgMF.RootDir, pkgMF.EntryPath()}
	resolve, _ := opts.Scans.surfaces.LoadOrStore(key, sync.OnceValues(func() (*packageSurface, diag.List) {
		return resolvePackageSurfaceUncached(pkgMF, opts)
	}))
	return resolve.(func() (*packageSurface, diag.List))()
}

func resolvePackageSurfaceUncached(pkgMF *modfile.ModFile, opts Options) (*packageSurface, diag.List) {
	var errs diag.List
	entryPath := pkgMF.EntryPath()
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
			surface.Components[comp.Name] = exportedSymbol{
				ModName:  entryMod,
				OrigName: comp.Name,
				Params:   comp.Params,
			}
		}
	}
	for _, rb := range entryAST.Routes {
		if rb.Exported {
			surface.Routes[rb.Name] = exportedSymbol{
				ModName:  entryMod,
				OrigName: rb.Name,
				IsRoute:  true,
			}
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
		if imp.IsWildcard {
			var modNames []string
			for m := range modules {
				modNames = append(modNames, m)
			}
			sort.Strings(modNames)
			for _, m := range modNames {
				modInfo := modules[m]
				for name, compInfo := range modInfo.Components {
					if compInfo.Exported {
						surface.Components[name] = exportedSymbol{
							ModName:  m,
							OrigName: name,
							Params:   compInfo.Params,
						}
					}
				}
				for name, routeInfo := range modInfo.Routes {
					if routeInfo.Exported {
						surface.Routes[name] = exportedSymbol{
							ModName:  m,
							OrigName: name,
							IsRoute:  true,
						}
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
			for m, modInfo := range modules {
				if compInfo, ok := modInfo.Components[item.Name]; ok && compInfo.Exported {
					surface.Components[exposed] = exportedSymbol{
						ModName:  m,
						OrigName: item.Name,
						Params:   compInfo.Params,
					}
					break
				}
				if routeInfo, ok := modInfo.Routes[item.Name]; ok && routeInfo.Exported {
					surface.Routes[exposed] = exportedSymbol{
						ModName:  m,
						OrigName: item.Name,
						IsRoute:  true,
					}
					break
				}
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
	if imp.IsWildcard {
		for _, modInfo := range modules {
			for _, comp := range modInfo.Components {
				if comp.Exported {
					return
				}
			}
			for _, rb := range modInfo.Routes {
				if rb.Exported {
					return
				}
			}
		}
		*errs = append(*errs, diag.Diagnostic{
			File:     c.diagFile(),
			Line:     imp.Line,
			Code:     "E031",
			Severity: diag.Error,
			Message:  fmt.Sprintf("module %q has no exported components or routes for 'export *'", imp.From),
		})
		return
	}
	// Validate named re-exports without injecting them into the entry file's local render scope.
	savedImports := c.resolvedImports
	c.resolveNamedGoxImport(imp, modules, errs)
	c.resolvedImports = savedImports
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
					c.resolvedImports = append(c.resolvedImports, resolvedGoxImport{
						Alias: sym.ModName,
						Path:  genImportPath(c.opts.GenModule, surface.GenPrefix, sym.ModName),
					})
					c.compSymbols[localName] = sym.ModName + ".New" + sym.OrigName
					c.compParams[localName] = sym.Params
				}
				continue
			}
			if sym, ok := surface.Routes[item.Name]; ok {
				if c.opts.GenModule != "" {
					c.resolvedImports = append(c.resolvedImports, resolvedGoxImport{
						Alias: sym.ModName,
						Path:  genImportPath(c.opts.GenModule, surface.GenPrefix, sym.ModName),
					})
					c.routeSymbols[localName] = sym.ModName + "." + sym.OrigName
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
	if c.opts.GenModule != "" {
		localAlias := item.Name
		if item.Alias != "" {
			localAlias = item.Alias
		}
		c.resolvedImports = append(c.resolvedImports, resolvedGoxImport{
			Alias: localAlias,
			Path:  genImportPath(c.opts.GenModule, surface.GenPrefix, surface.ModName),
		})
	}
}
