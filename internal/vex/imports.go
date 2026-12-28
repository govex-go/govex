package vex

import (
	"fmt"
	"path"
	"regexp"
	"strings"

	"github.com/govex-go/govex/internal/diag"
)

// ServerImportPath is the canonical Go import path for the GoX HTTP/WebSocket server.
const ServerImportPath = "github.com/govex-go/govex/pkg/server"

type resolvedGoxImport struct {
	Alias string
	Path  string
}

var reservedCompilerAliases = map[string]bool{
	"io":        true,
	"fmt":       true,
	"strconv":   true,
	"strings":   true,
	"math":      true,
	"json":      true,
	"goxrt":     true,
	"goxrouter": true,
	"goxsrv":    true,
}

// ensureResolvedImport registers importPath in c.resolvedImports with a unique,
// collision-free Go package alias derived from preferredAlias, reusing the existing
// alias if importPath has already been registered.
func (c *compiler) ensureResolvedImport(preferredAlias, importPath string) string {
	for _, imp := range c.resolvedImports {
		if imp.Path == importPath {
			return imp.Alias
		}
	}
	used := make(map[string]bool, len(c.resolvedImports)+len(c.file.GoImports)+len(reservedCompilerAliases))
	for alias := range reservedCompilerAliases {
		used[alias] = true
	}
	for _, imp := range c.resolvedImports {
		if imp.Alias != "" {
			used[imp.Alias] = true
		}
	}
	for _, imp := range c.file.GoImports {
		if imp.Alias == "_" || imp.Alias == "." {
			continue
		}
		if imp.Alias != "" {
			used[imp.Alias] = true
			continue
		}
		used[path.Base(c.resolveGoImport(imp.Path))] = true
	}

	base := preferredAlias
	if base == "" {
		base = path.Base(importPath)
	}
	alias := base
	for i := 2; used[alias]; i++ {
		alias = fmt.Sprintf("%s_%d", base, i)
	}
	c.resolvedImports = append(c.resolvedImports, resolvedGoxImport{
		Alias: alias,
		Path:  importPath,
	})
	return alias
}

// dropUnusedNamedImports removes the Go imports that `from "..." use { ... }` added
// but that no generated code references. Go rejects unused imports at build time,
// so such an import must not be emitted (issue #362). generated holds the rendered
// component and route bodies; the remaining user Go code is scanned as well.
func (c *compiler) dropUnusedNamedImports(generated string, sfs []parsedServerFunc) {
	var userGo strings.Builder
	userGo.WriteString(generated)
	for _, decl := range c.file.GoDecls {
		userGo.WriteString(decl.Code)
	}
	for _, sf := range sfs {
		userGo.WriteString(sf.code)
	}
	src := userGo.String()

	kept := c.resolvedImports[:0]
	for _, imp := range c.resolvedImports {
		if c.namedGoxAliases[imp.Alias] && !referencesGoAlias(src, imp.Alias) {
			continue
		}
		kept = append(kept, imp)
	}
	c.resolvedImports = kept
}

// referencesGoAlias reports whether src contains a selector `alias.` that is not
// part of a longer identifier or selector chain.
func referencesGoAlias(src, alias string) bool {
	re := regexp.MustCompile(`(^|[^\w.])` + regexp.QuoteMeta(alias) + `\.`)
	return re.MatchString(src)
}

func (c *compiler) emitImports() {
	seen := make(map[string]bool)
	c.buf.WriteString("import (\n")
	if len(c.file.Components) > 0 || c.usesIO {
		c.buf.WriteString("\t\"io\"\n")
		seen["io|io"] = true
	}

	if c.usesFmt {
		c.buf.WriteString("\t\"fmt\"\n")
		seen["fmt|fmt"] = true
	}

	if c.usesStrconv {
		c.buf.WriteString("\t\"strconv\"\n")
		seen["strconv|strconv"] = true
	}

	if c.usesStrings {
		c.buf.WriteString("\t\"strings\"\n")
		seen["strings|strings"] = true
	}

	if c.usesMath {
		c.buf.WriteString("\t\"math\"\n")
		seen["math|math"] = true
	}

	if len(c.file.ServerFuncs) > 0 {
		c.buf.WriteString("\t\"encoding/json\"\n")
		seen["encoding/json|encoding/json"] = true
	}

	if len(c.file.Components) > 0 || c.usesRuntime || len(c.file.Routes) > 0 {
		fmt.Fprintf(&c.buf, "\tgoxrt %q\n", RuntimeImportPath)
		seen["goxrt|"+RuntimeImportPath] = true
	}

	if (c.usesRouter || len(c.file.Routes) > 0) && c.routerImportAlias == "" {
		fmt.Fprintf(&c.buf, "\tgoxrouter %q\n", RouterImportPath)
		seen["goxrouter|"+RouterImportPath] = true
	}

	if c.usesServer {
		fmt.Fprintf(&c.buf, "\tgoxsrv %q\n", ServerImportPath)
		seen["goxsrv|"+ServerImportPath] = true
	}

	for _, imp := range c.resolvedImports {
		key := imp.Alias + "|" + imp.Path
		if seen[key] {
			continue
		}
		seen[key] = true
		if imp.Alias != "" {
			fmt.Fprintf(&c.buf, "\t%s %q\n", imp.Alias, imp.Path)
		} else {
			fmt.Fprintf(&c.buf, "\t%q\n", imp.Path)
		}
	}

	for _, imp := range c.file.GoImports {
		resolvedPath := c.resolveGoImport(imp.Path)
		aliasKey := imp.Alias
		if aliasKey == "" {
			aliasKey = path.Base(resolvedPath)
		}
		key := aliasKey + "|" + resolvedPath
		if seen[key] {
			continue
		}
		seen[key] = true
		if imp.Alias != "" {
			fmt.Fprintf(&c.buf, "\t%s %q\n", imp.Alias, resolvedPath)
		} else {
			fmt.Fprintf(&c.buf, "\t%q\n", resolvedPath)
		}
	}
	c.buf.WriteString(")\n\n")
}

// ResolveBuiltinImport maps ergonomic `govex/*` shorthand imports to the GoVex module packages.
// Returns the resolved module import path and true if path was a recognized shorthand alias.
func ResolveBuiltinImport(path string) (string, bool) {
	switch path {
	case "govex/styles", "govex/pkg/styles":
		return "github.com/govex-go/govex/pkg/styles", true
	case "govex/runtime", "govex/pkg/runtime", "gox/runtime", "gox/pkg/runtime":
		return "github.com/govex-go/govex/pkg/runtime", true
	case "govex/server", "govex/pkg/server", "gox/server", "gox/pkg/server":
		return "github.com/govex-go/govex/pkg/server", true
	case "govex/router", "govex/pkg/router", "gox/router", "gox/pkg/router":
		return "github.com/govex-go/govex/pkg/router", true
	case "govex/flow", "govex/pkg/flow", "gox/flow", "gox/pkg/flow":
		return "github.com/govex-go/govex/pkg/flow", true
	default:
		return path, false
	}
}

// IsLegacyStylesImport reports whether path is the removed `gox/styles` shorthand.
func IsLegacyStylesImport(path string) bool {
	return path == "gox/styles" || path == "gox/pkg/styles"
}

func resolveBuiltinImport(path string) string {
	resolved, _ := ResolveBuiltinImport(path)
	return resolved
}

func (c *compiler) resolveGoImport(impPath string) string {
	if resolved, ok := ResolveBuiltinImport(impPath); ok {
		return resolved
	}
	if c.opts.ModFile != nil {
		if resolved, ok := c.opts.ModFile.ResolveGoModuleAlias(impPath); ok {
			return resolved
		}
	}
	return impPath
}

// validateAndResolveImports enforces Vex validation rules:
//   - E001: unknown alias in `from "..." use ...` (with available aliases + Levenshtein hint)
//   - E002: _mod.gox alias used inside standard Go `import (...)`
//   - E003: CSS or relative import inside standard Go `import (...)` / `import "..."`
//   - E004: invalid or missing `.css` file in `from "..." use "<file>.css"`
//   - E030: `mod <name>` mismatch with directory alias in _mod.gox
//   - E031: component not exported by target GoX module
//   - E032: import cycle between GoX modules
func (c *compiler) validateAndResolveImports() error {
	var errs diag.List

	c.registerSameModuleComponents()
	c.validateGoImports(&errs)

	if c.opts.ModFile == nil {
		if c.opts.SourceFile != "" && len(c.file.GoxImports) > 0 {
			for _, imp := range c.file.GoxImports {
				errs = append(errs, diag.Diagnostic{
					File:     c.diagFile(),
					Line:     imp.Line,
					Code:     "E001",
					Severity: diag.Error,
					Message: fmt.Sprintf(
						"unknown alias %q: no _mod.gox found in project",
						imp.From,
					),
					Hints: []string{
						fmt.Sprintf(
							"create _mod.gox at project root with: map { %s -> \"./core/...\" }",
							imp.From,
						),
					},
				})
			}
		}
		if errs.HasErrors() {
			return errs
		}
		return nil
	}

	c.validateGoImportAliases(&errs)
	c.validateModuleAliasMatch(&errs)

	// Rule 1 (E001) & Rule 4 (E031): Resolve `from "..." use ...`
	for _, imp := range c.file.GoxImports {
		if baseAlias, pkgName, blocked := checkPackageSubpathBypass(c.opts.ModFile, imp.From); blocked {
			errs = append(errs, diag.Diagnostic{
				File:     c.diagFile(),
				Line:     imp.Line,
				Code:     "E036",
				Severity: diag.Error,
				Message: fmt.Sprintf(
					"cannot import internal subpath %q of encapsulated package %q",
					imp.From,
					pkgName,
				),
				Hints: []string{fmt.Sprintf("import from %q directly", baseAlias)},
			})
			continue
		}

		targetPath, err := c.opts.ModFile.Resolve(imp.From)
		if err != nil {
			aliases := c.opts.ModFile.AliasNames()
			hints := []string{"available aliases: " + strings.Join(aliases, ", ")}
			base := strings.SplitN(imp.From, "/", 2)[0]
			if suggestion := diag.DidYouMean(base, aliases); suggestion != "" {
				hints = append(hints, fmt.Sprintf("did you mean %q?", suggestion))
			}
			errs = append(errs, diag.Diagnostic{
				File:     c.diagFile(),
				Line:     imp.Line,
				Code:     "E001",
				Severity: diag.Error,
				Message:  fmt.Sprintf("unknown alias %q in %s", imp.From, c.opts.ModFile.FileName),
				Hints:    hints,
			})
			continue
		}

		if imp.IsExport {
			c.validateReexport(imp, targetPath, &errs)
			continue
		}

		if pkgMF, isEncap := loadPackageModFile(targetPath); isEncap {
			c.resolveEncapsulatedImport(imp, pkgMF, &errs)
			continue
		}

		if imp.IsCSS {
			c.resolveCSSImport(imp, targetPath, &errs)
			continue
		}

		modules := c.opts.scanGoxModules(targetPath)
		if len(modules) == 0 {
			errs = append(errs, diag.Diagnostic{
				File:     c.diagFile(),
				Line:     imp.Line,
				Code:     "E001",
				Severity: diag.Error,
				Message:  fmt.Sprintf("no .gox module found in %q (%s)", imp.From, targetPath),
				Hints:    []string{"for pure Go packages, use standard Go `import (...)`"},
			})
			continue
		}

		if imp.IsNamed {
			c.resolveNamedGoxImport(imp, modules, &errs)
			continue
		}

		c.resolveNamespaceGoxImport(imp, targetPath, modules, &errs)
	}

	// Rule 4 (E032): Detect import cycles across GoX modules
	if cycle := c.opts.detectImportCycle(c.file); len(cycle) > 0 {
		errs = append(errs, diag.Diagnostic{
			File:     c.diagFile(),
			Line:     1,
			Code:     "E032",
			Severity: diag.Error,
			Message:  "import cycle: " + strings.Join(cycle, " → "),
		})
	}

	if errs.HasErrors() {
		return errs
	}
	return nil
}
