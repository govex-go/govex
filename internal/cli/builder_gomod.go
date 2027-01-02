package cli

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"go/ast"
	goparser "go/parser"
	"go/token"
	"go/version"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/govex-go/govex/internal/diag"
	"github.com/govex-go/govex/internal/modfile"
	"github.com/govex-go/govex/internal/vex"
	goxpkg "github.com/govex-go/govex/pkg"
)

const sdkMinGoVersion = "1.22"

// cleanLegacyWorkDir removes pre-migration `.gox/go.mod`, `.gox/go.sum`, `.gox/main.go`,
// and `.gox/_static/` so `.gox/` never acts as a nested Go module for `.gox/gen/`.
func (b *Builder) cleanLegacyWorkDir() {
	for _, name := range []string{"go.mod", "go.sum", "main.go"} {
		_ = os.Remove(filepath.Join(b.WorkDir, name))
	}
	_ = os.RemoveAll(filepath.Join(b.WorkDir, "_static"))
	if !b.HasCustomMain {
		_ = os.RemoveAll(filepath.Join(b.WorkDir, "gen"))
	}
}

// EnsureGoMod creates `.gox/` and writes `.gox/_auto/go.mod` (when using auto-main)
// plus any root `go.work` needed by custom-main or plain Go packages.
func (b *Builder) EnsureGoMod() error {
	return b.prepareModules(false)
}

// RefreshCache regenerates only the SDK and alias module, discarding LSP shadows.
func (b *Builder) RefreshCache() error {
	return b.prepareModules(true)
}

func (b *Builder) prepareModules(refresh bool) error {
	if err := os.MkdirAll(b.WorkDir, 0o755); err != nil {
		return err
	}

	goxRepoRoot := detectGoXRepoRoot()
	goVer := sdkMinGoVersion
	var rootParsed parsedGoMod
	var extraDirectives string
	userModPath := filepath.Join(b.ProjectDir, "go.mod")
	userModBytes, userModErr := os.ReadFile(userModPath)
	if userModErr == nil {
		rootParsed = parseGoMod(string(userModBytes))
		if err := rootParsed.validateTokens(); err != nil {
			return fmt.Errorf("%s: %w", userModPath, err)
		}
		_, extraDirectives, _ = parseUserGoMod(string(userModBytes))
		// The generated module cannot require less than its SDK dependency.
		if rootParsed.goVersion != "" && version.Compare("go"+rootParsed.goVersion, "go"+sdkMinGoVersion) > 0 {
			goVer = rootParsed.goVersion
		}
	}
	userModName := rootParsed.modName

	// Collect external GoVex packages up front so their minimum Go version is
	// reflected in the generated go.mod, _govex/go.mod, and go.work headers.
	type extPkgGoMod struct {
		rootDir string
		parsed  parsedGoMod
		hasMod  bool
	}
	var extPkgs []extPkgGoMod
	if hasModFile(b.ProjectDir) {
		if mf, mfErr := modfile.LoadWithOptions(b.ProjectDir, modfile.LoadOptions{AllowLocalExt: b.AllowLocalExt}); mfErr == nil {
			for _, pkgMF := range collectExternalPackages(mf) {
				entry := extPkgGoMod{rootDir: pkgMF.RootDir}
				pkgModPath := filepath.Join(pkgMF.RootDir, "go.mod")
				if pkgModBytes, err := os.ReadFile(pkgModPath); err == nil {
					entry.parsed = parseGoMod(string(pkgModBytes))
					if err := entry.parsed.validateTokens(); err != nil {
						return fmt.Errorf("%s: %w", pkgModPath, err)
					}
					entry.hasMod = true
					if entry.parsed.goVersion != "" && version.Compare("go"+entry.parsed.goVersion, "go"+goVer) > 0 {
						goVer = entry.parsed.goVersion
					}
				}
				extPkgs = append(extPkgs, entry)
			}
		}
	}

	if refresh {
		return b.replaceCache(goVer)
	}
	b.cleanLegacyWorkDir()
	useCached := b.useNewerSDK()
	var extPkgDirs []string
	for _, ext := range extPkgs {
		if ext.hasMod {
			extPkgDirs = append(extPkgDirs, ext.rootDir)
		}
	}
	if b.HasCustomMain {
		return b.ensureProjectWorkspace(userModErr == nil, userModName, extraDirectives, goVer, useCached, extPkgDirs)
	}

	if err := os.MkdirAll(b.AutoDir, 0o755); err != nil {
		return err
	}

	var goModBuf strings.Builder
	fmt.Fprintf(&goModBuf, "module __gox_internal__\n\ngo %s\n\n", goVer)
	fmt.Fprintf(&goModBuf, "require github.com/govex-go/govex v0.0.0-00010101000000-000000000000\n")
	sdkTargetForGovex := "../_sdk"
	if !useCached && !b.ForceEmbeddedSDK && localGoXRepoExists(goxRepoRoot) {
		fmt.Fprintf(&goModBuf, "replace github.com/govex-go/govex => %q\n", filepath.ToSlash(goxRepoRoot))
		sdkTargetForGovex = goxRepoRoot
	} else {
		fmt.Fprintf(&goModBuf, "replace github.com/govex-go/govex => ../_sdk\n")
	}
	if !useCached {
		if err := b.prepareSDK(sdkTargetForGovex, goVer); err != nil {
			return err
		}
	}
	fmt.Fprintf(&goModBuf, "require govex v0.0.0-00010101000000-000000000000\n")
	fmt.Fprintf(&goModBuf, "replace govex => ../_govex\n")

	localMods := map[string]bool{
		"github.com/govex-go/govex": true,
		"govex":                     true,
		"__gox_internal__":          true,
	}

	// If the user has an optional root `go.mod` (for local Go packages or third-party deps),
	// inherit its module path, requires, replaces, and go.sum automatically.
	if userModErr == nil && userModName != "" && !localMods[userModName] {
		localMods[userModName] = true
		fmt.Fprintf(&goModBuf, "\nrequire %s %s\n", userModName, localGoModVersion(userModName))
		fmt.Fprintf(&goModBuf, "replace %s => %q\n", userModName, filepath.ToSlash(b.ProjectDir))
	}

	// Bridge any external GoVex packages that bring their own `go.mod`, deduplicating module paths.
	for _, ext := range extPkgs {
		if !ext.hasMod {
			continue
		}
		pkgModName := ext.parsed.modName
		if pkgModName != "" && !localMods[pkgModName] {
			localMods[pkgModName] = true
			fmt.Fprintf(&goModBuf, "\nrequire %s %s\n", pkgModName, localGoModVersion(pkgModName))
			fmt.Fprintf(&goModBuf, "replace %s => %q\n", pkgModName, filepath.ToSlash(ext.rootDir))
		}
	}

	// Merge and deduplicate third-party require directives across root and extensions using MVS.
	mergedReqs := make(map[string]goModRequire)
	addRequires := func(reqs []goModRequire) {
		for _, r := range reqs {
			if r.path == "" || localMods[r.path] {
				continue
			}
			if cur, exists := mergedReqs[r.path]; exists {
				if compareGoModVersion(r.version, cur.version) > 0 {
					cur.version = r.version
				}
				cur.indirect = cur.indirect && r.indirect
				mergedReqs[r.path] = cur
			} else {
				mergedReqs[r.path] = r
			}
		}
	}
	if userModErr == nil {
		addRequires(rootParsed.requires)
	}
	for _, ext := range extPkgs {
		if ext.hasMod {
			addRequires(ext.parsed.requires)
		}
	}
	if len(mergedReqs) > 0 {
		paths := make([]string, 0, len(mergedReqs))
		for p := range mergedReqs {
			paths = append(paths, p)
		}
		sort.Strings(paths)
		goModBuf.WriteString("\nrequire (\n")
		for _, p := range paths {
			r := mergedReqs[p]
			if r.indirect {
				fmt.Fprintf(&goModBuf, "\t%s %s // indirect\n", r.path, r.version)
			} else {
				fmt.Fprintf(&goModBuf, "\t%s %s\n", r.path, r.version)
			}
		}
		goModBuf.WriteString(")\n")
	}

	// Keep root `replace` directives, but never leak `replace` directives from extensions.
	if userModErr == nil && len(rootParsed.replaces) > 0 {
		goModBuf.WriteString("\n")
		for _, line := range rootParsed.replaces {
			goModBuf.WriteString(rebaseRootReplace(line, b.ProjectDir))
			goModBuf.WriteByte('\n')
		}
	}

	// Merge root and extension go.sum files beside the generated go.mod.
	sumPaths := make([]string, 0, 1+len(extPkgs))
	sumPaths = append(sumPaths, filepath.Join(b.ProjectDir, "go.sum"))
	for _, ext := range extPkgs {
		sumPaths = append(sumPaths, filepath.Join(ext.rootDir, "go.sum"))
	}
	if mergedSum := mergeGoSum(sumPaths...); mergedSum != "" {
		_ = writeIfChanged(filepath.Join(b.AutoDir, "go.sum"), []byte(mergedSum))
	}

	goModPath := filepath.Join(b.AutoDir, "go.mod")
	if err := writeIfChanged(goModPath, []byte(goModBuf.String())); err != nil {
		return err
	}
	return b.ensureProjectWorkspace(userModErr == nil, userModName, extraDirectives, goVer, useCached, extPkgDirs)
}

const managedGoWorkHeader = "// Code generated by GoVex (govex). DO NOT EDIT."

// walkGoFiles visits every non-generated .go file under ProjectDir with its parsed imports.
func (b *Builder) walkGoFiles(fn func(filePath string, fset *token.FileSet, f *ast.File) error) error {
	fset := token.NewFileSet()
	return filepath.WalkDir(b.ProjectDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == ".gox" || name == "node_modules" || name == "dist" || name == "gen" {
				return filepath.SkipDir
			}
			if p != b.ProjectDir && hasNestedProjectManifest(p) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}
		f, err := goparser.ParseFile(fset, p, nil, goparser.ImportsOnly)
		if err != nil {
			return nil
		}
		return fn(p, fset, f)
	})
}

// validateGoFiles rejects Vex virtual shorthand imports (`gox/*`, `govex/*`) inside plain `.go` files (E006).
func (b *Builder) validateGoFiles() error {
	var errs diag.List
	_ = b.walkGoFiles(func(filePath string, fset *token.FileSet, f *ast.File) error {
		relPath, err := filepath.Rel(b.ProjectDir, filePath)
		if err != nil {
			relPath = filePath
		}
		for _, imp := range f.Imports {
			impPath, unqErr := strconv.Unquote(imp.Path.Value)
			if unqErr != nil {
				continue
			}
			if vex.IsLegacyStylesImport(impPath) {
				errs = append(errs, diag.Diagnostic{
					File:     filepath.ToSlash(relPath),
					Line:     fset.Position(imp.Pos()).Line,
					Code:     "E006",
					Severity: diag.Error,
					Message:  fmt.Sprintf("legacy virtual import %q has been removed", impPath),
					Hints:    []string{`use "govex/styles" instead (works in both .gox and .go files)`},
				})
				continue
			}
			if impPath == "govex/styles" {
				continue
			}
			if realPath, ok := vex.ResolveBuiltinImport(impPath); ok {
				hints := []string{
					fmt.Sprintf("virtual shorthand imports only work in .gox files; use %q instead", realPath),
				}
				pkgLeaf := path.Base(realPath)
				if f.Name != nil && f.Name.Name == pkgLeaf {
					hints = append(hints, fmt.Sprintf("since this file is in package %q, alias the import: gox%s %q", f.Name.Name, pkgLeaf, realPath))
				}
				errs = append(errs, diag.Diagnostic{
					File:     filepath.ToSlash(relPath),
					Line:     fset.Position(imp.Pos()).Line,
					Code:     "E006",
					Severity: diag.Error,
					Message:  fmt.Sprintf("virtual import %q is not valid in plain Go files", impPath),
					Hints:    hints,
				})
			}
		}
		return nil
	})
	if errs.HasErrors() {
		return errs
	}
	return nil
}

func (b *Builder) projectGoImportsSDK() bool {
	found := false
	_ = b.walkGoFiles(func(_ string, _ *token.FileSet, f *ast.File) error {
		for _, imp := range f.Imports {
			impPath, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				continue
			}
			if impPath == "govex/styles" || impPath == "github.com/govex-go/govex" || strings.HasPrefix(impPath, "github.com/govex-go/govex/") {
				found = true
				return filepath.SkipAll
			}
		}
		return nil
	})
	return found
}

// ensureProjectWorkspace writes a managed root go.work linking `.` and `./.gox/_sdk`
// when the project has a root go.mod and plain .go packages importing GoVex SDK packages,
// so standard `go test ./...`, `go vet ./...`, and `gopls` resolve without manual go.mod hacks.
func (b *Builder) ensureProjectWorkspace(hasRootGoMod bool, userModName, extraDirectives, goVer string, useCached bool, extPkgDirs []string) error {
	if !hasRootGoMod || userModName == "github.com/govex-go/govex" || strings.Contains(extraDirectives, "github.com/govex-go/govex") {
		return nil
	}
	if !b.HasCustomMain && !b.projectGoImportsSDK() {
		return nil
	}
	if !useCached {
		if err := b.prepareSDK("../_sdk", goVer); err != nil {
			return err
		}
	}
	if !b.HasCustomMain {
		// Go searches upward for go.work, so the root workspace would hide the generated
		// module from `go build ./...` run inside .gox/_auto. Give it its own workspace.
		// Custom-main projects never generate .gox/_auto, so there is nothing to fix there.
		autoWork := fmt.Sprintf("%s\ngo %s\n\nuse .\n", managedGoWorkHeader, goVer)
		if err := writeIfChanged(filepath.Join(b.AutoDir, "go.work"), []byte(autoWork)); err != nil {
			return fmt.Errorf("write .gox/_auto/go.work: %w", err)
		}
	}
	workPath := filepath.Join(b.ProjectDir, "go.work")
	if existing, err := os.ReadFile(workPath); err == nil {
		if !strings.HasPrefix(string(existing), managedGoWorkHeader) {
			return nil
		}
	}
	var useBuf strings.Builder
	useBuf.WriteString("\t.\n\t./.gox/_sdk\n\t./.gox/_govex\n")
	if b.HasCustomMain {
		for _, dir := range extPkgDirs {
			rel, err := filepath.Rel(b.ProjectDir, dir)
			if err != nil {
				continue
			}
			slash := filepath.ToSlash(rel)
			if !strings.HasPrefix(slash, "./") && !strings.HasPrefix(slash, "../") {
				slash = "./" + slash
			}
			fmt.Fprintf(&useBuf, "\t%s\n", slash)
		}
	}
	content := fmt.Sprintf("%s\ngo %s\n\nuse (\n%s)\n", managedGoWorkHeader, goVer, useBuf.String())
	return writeIfChanged(workPath, []byte(content))
}

func defaultGoVersion(minVer string) string {
	return resolveDefaultGoVersion(runtime.Version(), minVer)
}

func resolveDefaultGoVersion(runtimeVer, minVer string) string {
	lang := version.Lang(runtimeVer)
	if lang != "" && version.Compare(lang, "go"+minVer) > 0 {
		return strings.TrimPrefix(lang, "go")
	}
	return minVer
}

func updateManagedGoWorkVersion(content, goVer string) (string, bool) {
	if !strings.HasPrefix(content, managedGoWorkHeader) {
		return content, false
	}
	lines := strings.Split(content, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "//") {
			continue
		}
		fields := strings.Fields(trimmed)
		if len(fields) == 2 && fields[0] == "go" {
			if version.Compare("go"+goVer, "go"+fields[1]) > 0 {
				lines[i] = "go " + goVer
				return strings.Join(lines, "\n"), true
			}
			return content, false
		}
	}
	return content, false
}

// refreshManagedGoWork bumps the Go directive in existing managed go.work files
// when the project's go.mod (or an external GoVex package) declares a newer version.
// It never creates go.work or touches user-authored workspace files.
func (b *Builder) refreshManagedGoWork() error {
	candidates := []string{
		filepath.Join(b.ProjectDir, "go.work"),
		filepath.Join(b.AutoDir, "go.work"),
	}
	var managed []struct {
		path    string
		content string
	}
	for _, workPath := range candidates {
		existing, err := os.ReadFile(workPath)
		if err != nil {
			continue
		}
		if strings.HasPrefix(string(existing), managedGoWorkHeader) {
			managed = append(managed, struct {
				path    string
				content string
			}{path: workPath, content: string(existing)})
		}
	}
	if len(managed) == 0 {
		return nil
	}

	goVer := sdkMinGoVersion
	userModPath := filepath.Join(b.ProjectDir, "go.mod")
	if userModBytes, err := os.ReadFile(userModPath); err == nil {
		rootParsed := parseGoMod(string(userModBytes))
		if err := rootParsed.validateTokens(); err != nil {
			return fmt.Errorf("%s: %w", userModPath, err)
		}
		if rootParsed.goVersion != "" && version.Compare("go"+rootParsed.goVersion, "go"+goVer) > 0 {
			goVer = rootParsed.goVersion
		}
	}
	if hasModFile(b.ProjectDir) {
		if mf, mfErr := modfile.LoadWithOptions(b.ProjectDir, modfile.LoadOptions{AllowLocalExt: b.AllowLocalExt}); mfErr == nil {
			for _, pkgMF := range collectExternalPackages(mf) {
				pkgModPath := filepath.Join(pkgMF.RootDir, "go.mod")
				if pkgModBytes, err := os.ReadFile(pkgModPath); err == nil {
					parsed := parseGoMod(string(pkgModBytes))
					if err := parsed.validateTokens(); err != nil {
						return fmt.Errorf("%s: %w", pkgModPath, err)
					}
					if parsed.goVersion != "" && version.Compare("go"+parsed.goVersion, "go"+goVer) > 0 {
						goVer = parsed.goVersion
					}
				}
			}
		}
	}

	for _, item := range managed {
		updated, changed := updateManagedGoWorkVersion(item.content, goVer)
		if !changed {
			continue
		}
		if err := writeIfChanged(item.path, []byte(updated)); err != nil {
			return err
		}
	}
	return nil
}

func (b *Builder) prepareSDK(target, goVer string) error {
	if target == "../_sdk" {
		if err := b.extractEmbeddedSDK(); err != nil {
			return fmt.Errorf("extract embedded SDK: %w", err)
		}
	}
	if err := b.extractGovexModule(target, goVer); err != nil {
		return fmt.Errorf("extract govex alias module: %w", err)
	}
	return nil
}

func (b *Builder) extractGovexModule(sdkTarget, goVer string) error {
	govexRoot := filepath.Join(b.WorkDir, "_govex")
	stylesDir := filepath.Join(govexRoot, "styles")
	if err := os.MkdirAll(stylesDir, 0o755); err != nil {
		return err
	}
	goMod := fmt.Sprintf("module govex\n\ngo %s\n\nrequire github.com/govex-go/govex v0.0.0-00010101000000-000000000000\nreplace github.com/govex-go/govex => %q\n", goVer, filepath.ToSlash(sdkTarget))
	if err := writeIfChanged(filepath.Join(govexRoot, "go.mod"), []byte(goMod)); err != nil {
		return err
	}
	return writeIfChanged(filepath.Join(stylesDir, "styles.go"), []byte(govexStylesAliasSource))
}

const govexStylesAliasSource = `// Code generated by GoVex (govex). DO NOT EDIT.
package styles

import realstyles "github.com/govex-go/govex/pkg/styles"

type Style = realstyles.Style
type Keyframes = realstyles.Keyframes
type CSSProperty = realstyles.CSSProperty
type Theme = realstyles.Theme

var Colors = realstyles.Colors

func DefineKeyframes(name string, steps map[string]Style) Keyframes {
	return realstyles.DefineKeyframes(name, steps)
}
func DefineProperty(name, syntax, initialValue string, inherits bool) CSSProperty {
	return realstyles.DefineProperty(name, syntax, initialValue, inherits)
}
func DefineRootVars(vars map[string]string) Theme { return realstyles.DefineRootVars(vars) }
func Spotlight(radius, color string) Style        { return realstyles.Spotlight(radius, color) }
func Tilt3D(maxDeg float64) Style                 { return realstyles.Tilt3D(maxDeg) }
func DefineTheme(name string, vars map[string]string) Theme {
	return realstyles.DefineTheme(name, vars)
}
func CompileThemes(themes ...Theme) string { return realstyles.CompileThemes(themes...) }
func Var(name string, fallback ...string) string {
	return realstyles.Var(name, fallback...)
}
func Cx(classes ...string) string     { return realstyles.Cx(classes...) }
func If(cond bool, cls string) string { return realstyles.If(cond, cls) }
func IfElse(cond bool, whenTrue, whenFalse string) string {
	return realstyles.IfElse(cond, whenTrue, whenFalse)
}
func TextGradient(gradient string) Style           { return realstyles.TextGradient(gradient) }
func ReducedMotionNone() *Style                 { return realstyles.ReducedMotionNone() }
func Fluid(min, preferred, max string) string   { return realstyles.Fluid(min, preferred, max) }
func AutoGrid(minColWidth, gap string) Style    { return realstyles.AutoGrid(minColWidth, gap) }
func Row(gap string) Style                      { return realstyles.Row(gap) }
func Col(gap string) Style                      { return realstyles.Col(gap) }
func Stack(gap string, from ...string) Style    { return realstyles.Stack(gap, from...) }
func ContainerBox(name ...string) Style         { return realstyles.ContainerBox(name...) }
func MaxW(v string) Style                       { return realstyles.MaxW(v) }
func BorderTop(v string) Style                  { return realstyles.BorderTop(v) }
func BorderBottom(v string) Style               { return realstyles.BorderBottom(v) }
func Glass(background, blur string) Style       { return realstyles.Glass(background, blur) }
func TextGlow(blur, color string) Style         { return realstyles.TextGlow(blur, color) }
func Px(n int) string                           { return realstyles.Px(n) }
func Rem(n float64) string                      { return realstyles.Rem(n) }
func Pct(n float64) string                      { return realstyles.Pct(n) }
func EdgeAll(v string) string                   { return realstyles.EdgeAll(v) }
func EdgeXY(vertical, horizontal string) string { return realstyles.EdgeXY(vertical, horizontal) }
func Border(widthPx int, color string) string   { return realstyles.Border(widthPx, color) }
`

// loadEntrypoint validates the component or router used by the generated main.
func localGoXRepoExists(root string) bool {
	if !filepath.IsAbs(root) {
		return false
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		return false
	}
	if _, err := os.Stat(filepath.Join(root, "pkg", "runtime", "runtime.go")); err != nil {
		return false
	}
	return true
}

var (
	sdkStampOnce sync.Once
	sdkStampHex  string
)

func embeddedSDKStamp() string {
	sdkStampOnce.Do(func() {
		h := sha256.New()
		fmt.Fprintf(h, "go=%s\n", sdkMinGoVersion)
		_ = fs.WalkDir(goxpkg.EmbeddedSDK, ".", func(p string, d fs.DirEntry, err error) error {
			if err != nil || p == "." || d.IsDir() {
				return err
			}
			data, rErr := fs.ReadFile(goxpkg.EmbeddedSDK, p)
			if rErr != nil {
				return rErr
			}
			fmt.Fprintf(h, "%s:%d\n", p, len(data))
			h.Write(data)
			return nil
		})
		sdkStampHex = hex.EncodeToString(h.Sum(nil))
	})
	return sdkStampHex
}

// extractEmbeddedSDK materializes the bundled GoX runtime/server/styles SDK into `.gox/_sdk/`
// so a precompiled `gox` binary works standalone on any machine without the GoX source repo.
func (b *Builder) extractEmbeddedSDK() error {
	sdkRoot := filepath.Join(b.WorkDir, "_sdk")
	stampPath := filepath.Join(sdkRoot, ".sdk-stamp")
	stamp := embeddedSDKStamp()
	if v := sdkVersion(SDKVersion); v != "" {
		stamp += "\n" + v
	}
	if existing, err := os.ReadFile(stampPath); err == nil && string(existing) == stamp {
		return nil
	}
	if err := os.MkdirAll(sdkRoot, 0o755); err != nil {
		return err
	}
	sdkGoMod := fmt.Sprintf("module github.com/govex-go/govex\n\ngo %s\n", sdkMinGoVersion)
	if err := writeIfChanged(filepath.Join(sdkRoot, "go.mod"), []byte(sdkGoMod)); err != nil {
		return err
	}

	if err := fs.WalkDir(goxpkg.EmbeddedSDK, ".", func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == "." {
			return nil
		}
		dest := filepath.Join(sdkRoot, "pkg", filepath.FromSlash(path))
		if d.IsDir() {
			return os.MkdirAll(dest, 0o755)
		}
		data, err := fs.ReadFile(goxpkg.EmbeddedSDK, path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		return writeIfChanged(dest, data)
	}); err != nil {
		return err
	}
	return writeIfChanged(stampPath, []byte(stamp))
}

func detectGoXRepoRoot() string {
	_, file, _, ok := runtime.Caller(0)
	if ok {
		// internal/cli/builder.go -> ../../
		return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	}
	cwd, _ := os.Getwd()
	return cwd
}

func hasModFile(dir string) bool {
	if _, err := os.Stat(filepath.Join(dir, modfile.FileName)); err == nil {
		return true
	}
	if _, err := os.Stat(filepath.Join(dir, modfile.AltFileName)); err == nil {
		return true
	}
	return false
}

func writeIfChanged(path string, content []byte) error {
	if existing, err := os.ReadFile(path); err == nil && string(existing) == string(content) {
		return nil
	}
	return os.WriteFile(path, content, 0o644)
}

// parseUserGoMod extracts the module path, require/replace directives, and Go version from a root go.mod.
func parseUserGoMod(src string) (modName, directives, goVersion string) {
	var extra []string
	inBlock := false
	for _, rawLine := range strings.Split(src, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "//") {
			continue
		}
		if strings.HasPrefix(line, "module ") {
			modName = strings.TrimSpace(strings.TrimPrefix(line, "module "))
			continue
		}
		if fields := strings.Fields(line); !inBlock && len(fields) >= 2 && fields[0] == "go" {
			goVersion = fields[1]
			continue
		}
		if strings.HasPrefix(line, "toolchain ") {
			continue
		}
		if strings.HasPrefix(line, "require") || strings.HasPrefix(line, "replace") {
			extra = append(extra, rawLine)
			if strings.HasSuffix(line, "(") {
				inBlock = true
			}
			continue
		}
		if inBlock {
			extra = append(extra, rawLine)
			if line == ")" {
				inBlock = false
			}
		}
	}
	return modName, strings.Join(extra, "\n"), goVersion
}

type goModRequire struct {
	path     string
	version  string
	indirect bool
}

type parsedGoMod struct {
	modName   string
	goVersion string
	requires  []goModRequire
	replaces  []string
}

func localGoModVersion(modulePath string) string {
	dir, suffix := path.Split(modulePath)
	major := "0"
	if strings.HasPrefix(modulePath, "gopkg.in/") {
		if dot := strings.LastIndexByte(suffix, '.'); dot >= 0 {
			suffix = strings.TrimSuffix(suffix[dot+1:], "-unstable")
		}
	}
	if number, ok := strings.CutPrefix(suffix, "v"); dir != "" && ok && isVersionNumber(number) {
		major = number
	}
	return "v" + major + ".0.0-00010101000000-000000000000"
}

var goModQuotedToken = regexp.MustCompile(`^"(?:[^"\\]|\\.)*"`)

// A relative replacement is relative to the go.mod that declares it.
func rebaseRootReplace(line, projectDir string) string {
	left, right, ok := strings.Cut(line, "=>")
	if !ok || strings.Contains(left, "//") {
		return line
	}
	value := strings.TrimLeft(right, " \t")
	var token string
	if strings.HasPrefix(value, `"`) {
		token = goModQuotedToken.FindString(value)
	} else {
		body, _, _ := strings.Cut(value, "//")
		if fields := strings.Fields(body); len(fields) == 1 {
			token = fields[0]
		}
	}
	dir := filepath.ToSlash(unquoteGoModToken(token))
	if dir == "." || dir == ".." || strings.HasPrefix(dir, "./") || strings.HasPrefix(dir, "../") {
		absolute := filepath.ToSlash(filepath.Join(projectDir, dir))
		return left + "=>" + right[:len(right)-len(value)] + strconv.Quote(absolute) + value[len(token):]
	}
	return line
}

func (mod parsedGoMod) validateTokens() error {
	// Main modules may use the broader Go import-path character set.
	const pathPunctuation = "/-._~+"
	if mod.modName != "" && !isGoModToken(mod.modName, pathPunctuation) {
		return fmt.Errorf("invalid module path %q", mod.modName)
	}
	for _, req := range mod.requires {
		if !isGoModToken(req.path, pathPunctuation) {
			return fmt.Errorf("invalid require path %q", req.path)
		}
		if !isGoModToken(req.version, ".-+") {
			return fmt.Errorf("invalid require version %q for %q", req.version, req.path)
		}
	}
	return nil
}

// Decoded values must remain single, unquoted tokens in the generated go.mod.
func isGoModToken(value, punctuation string) bool {
	if value == "" || strings.Contains(value, "//") {
		return false
	}
	for _, r := range value {
		if !('a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || '0' <= r && r <= '9' || strings.ContainsRune(punctuation, r)) {
			return false
		}
	}
	return true
}

func parseGoMod(src string) parsedGoMod {
	var out parsedGoMod
	blockKind := "" // "", "require", "replace", or "other"
	for _, rawLine := range strings.Split(src, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "//") {
			continue
		}
		if blockKind != "" {
			beforeComment, _, _ := strings.Cut(line, "//")
			if strings.TrimSpace(beforeComment) == ")" {
				if blockKind == "replace" {
					out.replaces = append(out.replaces, rawLine)
				}
				blockKind = ""
				continue
			}
			switch blockKind {
			case "require":
				if req, ok := parseGoModRequireSpec(line); ok {
					out.requires = append(out.requires, req)
				}
			case "replace":
				out.replaces = append(out.replaces, rawLine)
			}
			continue
		}

		if strings.HasPrefix(line, "module ") || strings.HasPrefix(line, "module\t") {
			body, _, _ := strings.Cut(line, "//")
			if fields := strings.Fields(body); len(fields) >= 2 {
				out.modName = unquoteGoModToken(fields[1])
			}
			continue
		}
		if fields := strings.Fields(line); len(fields) >= 2 && fields[0] == "go" {
			ver, _, _ := strings.Cut(fields[1], "//")
			out.goVersion = strings.TrimSpace(ver)
			continue
		}
		if strings.HasPrefix(line, "toolchain ") || strings.HasPrefix(line, "toolchain\t") {
			continue
		}
		if strings.HasPrefix(line, "require") && (len(line) == len("require") || line[len("require")] == ' ' || line[len("require")] == '\t' || line[len("require")] == '(') {
			rest := strings.TrimSpace(strings.TrimPrefix(line, "require"))
			body, _, _ := strings.Cut(rest, "//")
			body = strings.TrimSpace(body)
			if body == "(" {
				blockKind = "require"
				continue
			}
			if strings.HasPrefix(body, "(") && strings.HasSuffix(body, ")") {
				inner := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(body, "("), ")"))
				if idx := strings.Index(rest, "//"); idx >= 0 {
					inner = inner + " " + rest[idx:]
				}
				if req, ok := parseGoModRequireSpec(inner); ok {
					out.requires = append(out.requires, req)
				}
				continue
			}
			if req, ok := parseGoModRequireSpec(rest); ok {
				out.requires = append(out.requires, req)
			}
			continue
		}
		if strings.HasPrefix(line, "replace") && (len(line) == len("replace") || line[len("replace")] == ' ' || line[len("replace")] == '\t' || line[len("replace")] == '(') {
			out.replaces = append(out.replaces, rawLine)
			body, _, _ := strings.Cut(line, "//")
			if strings.HasSuffix(strings.TrimSpace(body), "(") {
				blockKind = "replace"
			}
			continue
		}
		body, _, _ := strings.Cut(line, "//")
		if strings.HasSuffix(strings.TrimSpace(body), "(") {
			blockKind = "other"
		}
	}
	return out
}

func parseGoModRequireSpec(line string) (goModRequire, bool) {
	body, comment, _ := strings.Cut(line, "//")
	fields := strings.Fields(body)
	if len(fields) < 2 {
		return goModRequire{}, false
	}
	version := unquoteGoModToken(fields[1])
	if strings.Count(version, ".") < 2 {
		if numbers, _, ok := parseGoModVersion(version); ok {
			version = "v" + strings.Join(numbers[:], ".")
		}
	}
	// Match Go's indirect marker, including its optional explanation.
	words := strings.Fields(comment)
	indirect := (len(words) == 1 && words[0] == "indirect") ||
		(len(words) > 1 && words[0] == "indirect;")
	return goModRequire{
		path:     unquoteGoModToken(fields[0]),
		version:  version,
		indirect: indirect,
	}, true
}

func unquoteGoModToken(token string) string {
	if strings.HasPrefix(token, `"`) {
		if unquoted, err := strconv.Unquote(token); err == nil {
			return unquoted
		}
	}
	return token
}

func compareGoModVersion(a, b string) int {
	if a == b {
		return 0
	}
	numbersA, preA, okA := parseGoModVersion(a)
	numbersB, preB, okB := parseGoModVersion(b)
	if !okA || !okB {
		return strings.Compare(a, b)
	}
	if order := slices.CompareFunc(numbersA[:], numbersB[:], compareVersionNumbers); order != 0 {
		return order
	}
	if preA == preB {
		return 0
	}
	if preA == "" {
		return 1
	}
	if preB == "" {
		return -1
	}
	return slices.CompareFunc(strings.Split(preA, "."), strings.Split(preB, "."), comparePrereleaseIdentifiers)
}

func parseGoModVersion(v string) ([3]string, string, bool) {
	numbers := [3]string{"0", "0", "0"}
	v, ok := strings.CutPrefix(v, "v")
	if !ok {
		return numbers, "", false
	}
	v, _, hasBuild := strings.Cut(v, "+")
	core, prerelease, hasPrerelease := strings.Cut(v, "-")
	parts := strings.Split(core, ".")
	if len(parts) > len(numbers) || (len(parts) < len(numbers) && (hasPrerelease || hasBuild)) {
		return numbers, "", false
	}
	for i, part := range parts {
		if !isVersionNumber(part) || (len(part) > 1 && part[0] == '0') {
			return numbers, "", false
		}
		numbers[i] = part
	}
	return numbers, prerelease, true
}

func comparePrereleaseIdentifiers(a, b string) int {
	numericA, numericB := isVersionNumber(a), isVersionNumber(b)
	switch {
	case numericA && numericB:
		return compareVersionNumbers(a, b)
	case numericA:
		return -1
	case numericB:
		return 1
	default:
		return strings.Compare(a, b)
	}
}

func isVersionNumber(part string) bool {
	for _, r := range part {
		if r < '0' || r > '9' {
			return false
		}
	}
	return part != ""
}

func compareVersionNumbers(a, b string) int {
	// SemVer places no size limit on numbers, which have no leading zeros.
	if order := cmp.Compare(len(a), len(b)); order != 0 {
		return order
	}
	return strings.Compare(a, b)
}

func mergeGoSum(paths ...string) string {
	seen := make(map[string]struct{})
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		for _, rawLine := range strings.Split(string(data), "\n") {
			line := strings.TrimSpace(strings.TrimSuffix(rawLine, "\r"))
			if line == "" {
				continue
			}
			seen[line] = struct{}{}
		}
	}
	if len(seen) == 0 {
		return ""
	}
	lines := make([]string, 0, len(seen))
	for line := range seen {
		lines = append(lines, line)
	}
	sort.Strings(lines)
	return strings.Join(lines, "\n") + "\n"
}
