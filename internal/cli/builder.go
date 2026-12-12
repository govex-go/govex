package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"go/ast"
	goparser "go/parser"
	"go/token"
	"go/version"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/newoxanamerym/GoVex/internal/diag"
	"github.com/newoxanamerym/GoVex/internal/modfile"
	"github.com/newoxanamerym/GoVex/internal/parser"
	"github.com/newoxanamerym/GoVex/internal/vex"
	goxpkg "github.com/newoxanamerym/GoVex/pkg"
)

// BuildStats reports timings and counts from a Vex + Go build pass.
type BuildStats struct {
	GoxCompiled int
	GoxSkipped  int
	VexTime     time.Duration
	GoBuildTime time.Duration
	OutputPath  string
}

// Builder performs incremental Vex transpilation and Go compilation for a GoX project.
type Builder struct {
	ProjectDir       string
	WorkDir          string // Hidden `.gox/` workspace directory
	GenDir           string // Where Vex writes generated `*_gox.go` files
	HasCustomMain    bool   // True if the user provides their own root `main.go`
	ForceEmbeddedSDK bool   // Forces extracting the embedded runtime SDK into `.gox/_sdk/`
	hashes           map[string]string
}

// NewBuilder creates a Builder rooted at projectDir.
// If the project has no root `main.go`, all generated files live strictly inside `.gox/`
// (`.gox/gen/`, `.gox/main.go`, `.gox/go.mod`) so the project root stays completely clean.
func NewBuilder(projectDir string) (*Builder, error) {
	abs, err := filepath.Abs(projectDir)
	if err != nil {
		return nil, err
	}
	workDir := filepath.Join(abs, ".gox")
	_, mainErr := os.Stat(filepath.Join(abs, "main.go"))
	hasCustomMain := mainErr == nil

	genDir := filepath.Join(workDir, "gen")
	if hasCustomMain {
		genDir = filepath.Join(abs, "gen")
	}

	return &Builder{
		ProjectDir:    abs,
		WorkDir:       workDir,
		GenDir:        genDir,
		HasCustomMain: hasCustomMain,
		hashes:        make(map[string]string),
	}, nil
}

// CompileGox scans ProjectDir for `.gox` files and compiles only those whose content changed.
func (b *Builder) CompileGox() (compiled int, skipped int, elapsed time.Duration, err error) {
	start := time.Now()
	err = b.walkGox(func(path string, opts vex.Options) error {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		hash := hex.EncodeToString(sum[:])

		if b.hashes[path] == hash {
			skipped++
			return nil
		}

		if _, err := vex.CompileFile(path, b.GenDir, opts); err != nil {
			return err
		}
		if astFile, parseErr := parser.Parse(string(data)); parseErr == nil {
			lintOpts := opts
			lintOpts.SourceFile = path
			for _, w := range vex.Lint(astFile, lintOpts) {
				fmt.Printf("  %s %s\n", Yellow("⚠"), Yellow(w.Format()))
			}
		}
		b.hashes[path] = hash
		compiled++
		return nil
	})
	elapsed = time.Since(start)
	return compiled, skipped, elapsed, err
}

// Check validates project sources with Vex without writing generated files or running Go.
func (b *Builder) Check() (int, error) {
	if err := b.validateGoFiles(); err != nil {
		return 0, err
	}
	checked := 0
	var fileErrors []error
	err := b.walkGox(func(path string, opts vex.Options) error {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		file, err := parser.Parse(string(data))
		if err != nil {
			fileErrors = append(fileErrors, fmt.Errorf("vex parse %s: %w", path, err))
			return nil
		}
		opts.SourceFile, opts.SourceDir = path, filepath.Dir(path)
		opts.PackageName = vex.EffectiveModuleName(path, file.Module, opts.ModFile)
		if _, err := vex.Compile(file, opts); err != nil {
			fileErrors = append(fileErrors, fmt.Errorf("vex compile %s: %w", path, err))
			return nil
		}
		for _, w := range vex.Lint(file, opts) {
			fmt.Printf("  %s %s\n", Yellow("⚠"), Yellow(w.Format()))
		}
		checked++
		return nil
	})
	if len(fileErrors) > 0 {
		return checked, errors.Join(append(fileErrors, err)...)
	}
	if err == nil && !b.HasCustomMain {
		_, err = b.loadEntrypoint()
	}
	return checked, err
}

// walkGox visits sources in the same scope and module context for check and build.
func (b *Builder) walkGox(visit func(string, vex.Options) error) error {
	var mf *modfile.ModFile
	if hasModFile(b.ProjectDir) {
		var err error
		mf, err = modfile.Load(b.ProjectDir)
		if err != nil {
			return err
		}
		for _, w := range mf.Warnings {
			fmt.Printf("  %s %s\n", Yellow("⚠"), Yellow(w.Format()))
		}
	}

	userMod := ""
	if userModBytes, readErr := os.ReadFile(filepath.Join(b.ProjectDir, "go.mod")); readErr == nil {
		userMod, _, _ = parseUserGoMod(string(userModBytes))
	}
	genMod := "__gox_internal__"
	if b.HasCustomMain && userMod != "" {
		genMod = userMod
	}

	var allowedDirs []string
	var rootEntryFile string
	if rootPath, rootErr := b.findRootGox(); rootErr == nil {
		if rootBytes, readErr := os.ReadFile(rootPath); readErr == nil {
			if rootAST, parseErr := parser.Parse(string(rootBytes)); parseErr == nil && rootAST.App != nil && rootAST.App.Src != "" {
				rootEntryFile = filepath.Clean(rootPath)
				srcDir := filepath.Clean(filepath.Join(b.ProjectDir, filepath.FromSlash(rootAST.App.Src)))
				allowedDirs = append(allowedDirs, srcDir)
				if mf != nil {
					for _, entry := range mf.Entries {
						if target, rErr := mf.Resolve(entry.Alias); rErr == nil {
							allowedDirs = append(allowedDirs, filepath.Clean(target))
						}
					}
				}
			}
		}
	}

	inSrcScope := func(p string) bool {
		if len(allowedDirs) == 0 {
			return true
		}
		clean := filepath.Clean(p)
		if clean == rootEntryFile {
			return true
		}
		for _, dir := range allowedDirs {
			if clean == dir || strings.HasPrefix(clean, dir+string(filepath.Separator)) {
				return true
			}
		}
		return false
	}

	return filepath.WalkDir(b.ProjectDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == ".gox" || name == "node_modules" || name == "dist" || name == "gen" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".gox") || modfile.IsModFile(d.Name()) {
			return nil
		}
		if !inSrcScope(path) {
			return nil
		}

		opts := vex.DefaultOptions()
		opts.ModFile = mf
		opts.GenModule = genMod
		opts.UserModule = userMod
		opts.ProjectDir = b.ProjectDir

		return visit(path, opts)
	})
}

// Build runs incremental Vex compilation followed by `go build`.
// When devMode is true, uses `-gcflags="-N -l"` for fastest incremental rebuilds.
// When devMode is false (production `gox build`), strips debug info (`-ldflags="-s -w" -trimpath`).
func (b *Builder) Build(outputBin string, devMode bool) (BuildStats, error) {
	var stats BuildStats
	if err := b.validateGoFiles(); err != nil {
		return stats, err
	}
	compiled, skipped, vexDur, err := b.CompileGox()
	if err != nil {
		return stats, err
	}
	stats.GoxCompiled = compiled
	stats.GoxSkipped = skipped
	stats.VexTime = vexDur

	buildDir := b.ProjectDir
	if !b.HasCustomMain {
		if err := b.ensureAutoMain(); err != nil {
			return stats, err
		}
		buildDir = b.WorkDir
	}

	if !filepath.IsAbs(outputBin) {
		outputBin = filepath.Join(b.ProjectDir, outputBin)
	}
	if err := os.MkdirAll(filepath.Dir(outputBin), 0o755); err != nil {
		return stats, err
	}

	args := []string{"build"}
	if devMode {
		args = append(args, `-gcflags=-N -l`)
	} else {
		args = append(args, "-trimpath", `-ldflags=-s -w`)
	}
	args = append(args, "-o", outputBin, ".")

	goStart := time.Now()
	cmd := exec.Command("go", args...)
	cmd.Dir = buildDir
	if !b.HasCustomMain {
		cmd.Env = append(os.Environ(), "GOWORK=off")
	}
	out, err := cmd.CombinedOutput()
	stats.GoBuildTime = time.Since(goStart)
	stats.OutputPath = outputBin
	if err != nil {
		return stats, fmt.Errorf("go build failed:\n%s", strings.TrimSpace(string(out)))
	}
	return stats, nil
}

// findRootGox locates the project's entrypoint `.gox` file (`_app.gox` or `App.gox`):
//  1. `root` (or `app` / `route`) alias in `_mod.gox` or `_mods.gox`
//  2. `_app.gox`
//  3. `core/App.gox`
//  4. `src/App.gox`
//  5. `App.gox`
func (b *Builder) findRootGox() (string, error) {
	if mf, err := modfile.Load(b.ProjectDir); err == nil {
		for _, key := range []string{"root", "app", "route"} {
			rootPath, err := mf.Resolve(key)
			if err != nil {
				continue
			}
			info, statErr := os.Stat(rootPath)
			if statErr != nil {
				return "", fmt.Errorf("%s alias target not found (%s): %w", key, rootPath, statErr)
			}
			if info.IsDir() {
				for _, name := range []string{"_app.gox", "App.gox"} {
					candidate := filepath.Join(rootPath, name)
					if _, err := os.Stat(candidate); err == nil {
						return candidate, nil
					}
				}
				return "", fmt.Errorf("%s directory %s must contain _app.gox or App.gox", key, rootPath)
			}
			return rootPath, nil
		}
	}

	candidates := []string{
		filepath.Join(b.ProjectDir, "_app.gox"),
		filepath.Join(b.ProjectDir, "core", "App.gox"),
		filepath.Join(b.ProjectDir, "src", "App.gox"),
		filepath.Join(b.ProjectDir, "App.gox"),
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c, nil
		}
	}
	return "", fmt.Errorf("no entrypoint found: create _app.gox (`mod __app__`), core/App.gox (`export component App()`), or set `root -> \"...\"` in _mod.gox")
}

const sdkMinGoVersion = "1.22"

// EnsureGoMod creates `.gox/` and writes `.gox/go.mod` (inheriting any optional root `go.mod` & `go.sum`).
func (b *Builder) EnsureGoMod() error {
	if err := os.MkdirAll(b.WorkDir, 0o755); err != nil {
		return err
	}

	goxRepoRoot := detectGoXRepoRoot()
	goVer := sdkMinGoVersion
	var userModName, extraDirectives string
	userModBytes, userModErr := os.ReadFile(filepath.Join(b.ProjectDir, "go.mod"))
	if userModErr == nil {
		var userGoVersion string
		userModName, extraDirectives, userGoVersion = parseUserGoMod(string(userModBytes))
		// The generated module cannot require less than its SDK dependency.
		if version.Compare("go"+userGoVersion, "go"+sdkMinGoVersion) > 0 {
			goVer = userGoVersion
		}
	}

	var goModBuf strings.Builder
	fmt.Fprintf(&goModBuf, "module __gox_internal__\n\ngo %s\n\n", goVer)
	fmt.Fprintf(&goModBuf, "require github.com/newoxanamerym/GoVex v0.0.0-00010101000000-000000000000\n")
	if !b.ForceEmbeddedSDK && localGoXRepoExists(goxRepoRoot) {
		fmt.Fprintf(&goModBuf, "replace github.com/newoxanamerym/GoVex => %s\n", goxRepoRoot)
	} else {
		if err := b.extractEmbeddedSDK(); err != nil {
			return fmt.Errorf("extract embedded SDK: %w", err)
		}
		fmt.Fprintf(&goModBuf, "replace github.com/newoxanamerym/GoVex => ./_sdk\n")
	}

	// If the user has an optional root `go.mod` (for local Go packages or third-party deps),
	// inherit its module path, requires, replaces, and go.sum automatically.
	if userModErr == nil {
		if userModName != "" && userModName != "github.com/newoxanamerym/GoVex" && userModName != "__gox_internal__" {
			fmt.Fprintf(&goModBuf, "\nrequire %s v0.0.0-00010101000000-000000000000\n", userModName)
			fmt.Fprintf(&goModBuf, "replace %s => %s\n", userModName, b.ProjectDir)
		}
		if extraDirectives != "" {
			goModBuf.WriteString("\n")
			goModBuf.WriteString(extraDirectives)
			goModBuf.WriteString("\n")
		}
		if sumBytes, err := os.ReadFile(filepath.Join(b.ProjectDir, "go.sum")); err == nil {
			_ = writeIfChanged(filepath.Join(b.WorkDir, "go.sum"), sumBytes)
		}
	}

	goModPath := filepath.Join(b.WorkDir, "go.mod")
	if err := writeIfChanged(goModPath, []byte(goModBuf.String())); err != nil {
		return err
	}
	return b.ensureProjectWorkspace(userModErr == nil, userModName, extraDirectives, goVer)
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
		if found {
			return nil
		}
		for _, imp := range f.Imports {
			impPath, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				continue
			}
			if impPath == "github.com/newoxanamerym/GoVex" || strings.HasPrefix(impPath, "github.com/newoxanamerym/GoVex/") {
				found = true
				break
			}
		}
		return nil
	})
	return found
}

// ensureProjectWorkspace writes a managed root go.work linking `.` and `./.gox/_sdk`
// when the project has a root go.mod and plain .go packages importing GoVex SDK packages,
// so standard `go test ./...`, `go vet ./...`, and `gopls` resolve without manual go.mod hacks.
func (b *Builder) ensureProjectWorkspace(hasRootGoMod bool, userModName, extraDirectives, goVer string) error {
	if !hasRootGoMod || userModName == "github.com/newoxanamerym/GoVex" || strings.Contains(extraDirectives, "github.com/newoxanamerym/GoVex") {
		return nil
	}
	if !b.projectGoImportsSDK() {
		return nil
	}
	if err := b.extractEmbeddedSDK(); err != nil {
		return fmt.Errorf("extract embedded SDK for go.work: %w", err)
	}
	workPath := filepath.Join(b.ProjectDir, "go.work")
	if existing, err := os.ReadFile(workPath); err == nil {
		if !strings.HasPrefix(string(existing), managedGoWorkHeader) {
			return nil
		}
	}
	content := fmt.Sprintf("%s\ngo %s\n\nuse (\n\t.\n\t./.gox/_sdk\n)\n", managedGoWorkHeader, goVer)
	return writeIfChanged(workPath, []byte(content))
}

// loadEntrypoint validates the component or router used by the generated main.
func (b *Builder) loadEntrypoint() (*parser.File, error) {
	rootPath, err := b.findRootGox()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(rootPath)
	if err != nil {
		return nil, err
	}
	astFile, err := parser.Parse(string(data))
	if err != nil {
		return nil, fmt.Errorf("parse root %s: %w", rootPath, err)
	}

	if astFile.App != nil || len(astFile.Routes) > 0 {
		if astFile.Module != "__app__" {
			return nil, fmt.Errorf("app manifest %s must declare `mod __app__` (got `mod %s`)", rootPath, astFile.Module)
		}
		if len(astFile.Routes) == 0 {
			return nil, fmt.Errorf("app manifest %s must declare a `routes { ... }` block", rootPath)
		}
		return astFile, nil
	}
	if filepath.Base(rootPath) != "App.gox" {
		return nil, fmt.Errorf("root entrypoint must be named App.gox (or declare `mod __app__` with `routes { ... }`, got %s)", filepath.Base(rootPath))
	}

	var rootComp *parser.Component
	for _, c := range astFile.Components {
		if c.Name == "App" {
			rootComp = c
			break
		}
	}
	if rootComp == nil {
		return nil, fmt.Errorf("root file %s must declare `export component App()` (or `mod __app__` with `app`/`routes`)", rootPath)
	}
	if !rootComp.Exported {
		return nil, fmt.Errorf("root component App() in %s must be exported: use `export component App()`", rootPath)
	}
	if len(rootComp.Params) > 0 {
		return nil, fmt.Errorf("root component App() must take no parameters")
	}

	return astFile, nil
}

// ensureAutoMain generates `.gox/go.mod` and `.gox/main.go` mounting either `_app.gox` router or root component.
func (b *Builder) ensureAutoMain() error {
	astFile, err := b.loadEntrypoint()
	if err != nil {
		return err
	}
	if astFile.App != nil || len(astFile.Routes) > 0 {
		return b.ensureRouterAutoMain(astFile)
	}

	if err := b.EnsureGoMod(); err != nil {
		return err
	}

	appTitle := filepath.Base(b.ProjectDir)
	mainContent := fmt.Sprintf(`// Code generated by GoVex. DO NOT EDIT.
package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	rootpkg "__gox_internal__/gen/%s"
	goxrt "github.com/newoxanamerym/GoVex/pkg/runtime"
	"github.com/newoxanamerym/GoVex/pkg/server"
)

func main() {
	app := server.New(%q, func(ctx *goxrt.Context) goxrt.Component {
		return rootpkg.NewApp(ctx)
	})
	port := os.Getenv("PORT")
	if port == "" {
		port = "3000"
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	shutdownTimeout := 10 * time.Second
	if err := app.ListenAndServeContext(ctx, ":"+port, shutdownTimeout); err != nil {
		log.Fatal(err)
	}
}
`, astFile.Module, appTitle)

	mainPath := filepath.Join(b.WorkDir, "main.go")
	return writeIfChanged(mainPath, []byte(mainContent))
}

func (b *Builder) ensureRouterAutoMain(astFile *parser.File) error {
	if err := b.EnsureGoMod(); err != nil {
		return err
	}

	var hasStatic bool
	var absStaticDir string
	if astFile.App != nil && astFile.App.Static != "" {
		absStaticDir = filepath.Clean(filepath.Join(b.ProjectDir, filepath.FromSlash(astFile.App.Static)))
		copied, copyErr := b.syncStaticAssets(absStaticDir)
		if copyErr != nil {
			return fmt.Errorf("sync static assets from %s: %w", absStaticDir, copyErr)
		}
		hasStatic = copied
	} else {
		_ = os.RemoveAll(filepath.Join(b.WorkDir, "_static"))
	}

	defaultTitle := filepath.Base(b.ProjectDir)
	configApply := fmt.Sprintf("\ttitle := %q\n", defaultTitle)
	if astFile.App != nil {
		configApply = fmt.Sprintf(`	cfg := rootpkg.AppConfig()
	title := cfg.Title
	if title == "" {
		title = %q
	}
`, defaultTitle)
	}

	var extraImports, embedDecl, staticWire string
	if hasStatic {
		extraImports = "\t\"embed\"\n\t\"io/fs\"\n"
		embedDecl = "//go:embed all:_static\nvar embeddedStatic embed.FS\n\n"
		staticWire = fmt.Sprintf(`	if sub, err := fs.Sub(embeddedStatic, "_static"); err == nil {
		app.StaticFS = sub
	}
	app.StaticDir = %q
`, absStaticDir)
	} else if absStaticDir != "" {
		staticWire = fmt.Sprintf("\tapp.StaticDir = %q\n", absStaticDir)
	}

	cfgWire := ""
	if astFile.App != nil {
		cfgWire = `	if cfg.Lang != "" {
		app.Lang = cfg.Lang
	}
	app.TitleTemplate = cfg.TitleTemplate
	app.Transitions = cfg.Transitions
	app.HeadHTML = cfg.HeadHTML
`
	}

	mainContent := fmt.Sprintf(`// Code generated by GoVex. DO NOT EDIT.
package main

import (
%s	"context"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	rootpkg "__gox_internal__/gen/%s"
	"github.com/newoxanamerym/GoVex/pkg/server"
)

%sfunc main() {
%s	app := server.NewWithRouter(title, rootpkg.BuildRouter())
%s%s	port := os.Getenv("PORT")
	if port == "" {
		port = "3000"
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	shutdownTimeout := 10 * time.Second
	if err := app.ListenAndServeContext(ctx, ":"+port, shutdownTimeout); err != nil {
		log.Fatal(err)
	}
}
`, extraImports, astFile.Module, embedDecl, configApply, cfgWire, staticWire)

	mainPath := filepath.Join(b.WorkDir, "main.go")
	return writeIfChanged(mainPath, []byte(mainContent))
}

func (b *Builder) syncStaticAssets(srcDir string) (bool, error) {
	info, err := os.Stat(srcDir)
	if err != nil {
		return false, fmt.Errorf("app.static directory %q does not exist: %w", srcDir, err)
	}
	if !info.IsDir() {
		return false, fmt.Errorf("app.static path %q is not a directory", srcDir)
	}
	destRoot := filepath.Join(b.WorkDir, "_static")
	if err := os.RemoveAll(destRoot); err != nil {
		return false, err
	}
	fileCount := 0
	walkErr := filepath.WalkDir(srcDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(srcDir, p)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		dest := filepath.Join(destRoot, rel)
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		fileCount++
		return os.WriteFile(dest, data, 0o644)
	})
	if walkErr != nil {
		return false, walkErr
	}
	return fileCount > 0, nil
}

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

// extractEmbeddedSDK materializes the bundled GoX runtime/server/styles SDK into `.gox/_sdk/`
// so a precompiled `gox` binary works standalone on any machine without the GoX source repo.
func (b *Builder) extractEmbeddedSDK() error {
	sdkRoot := filepath.Join(b.WorkDir, "_sdk")
	if err := os.MkdirAll(sdkRoot, 0o755); err != nil {
		return err
	}
	sdkGoMod := fmt.Sprintf("module github.com/newoxanamerym/GoVex\n\ngo %s\n", sdkMinGoVersion)
	if err := writeIfChanged(filepath.Join(sdkRoot, "go.mod"), []byte(sdkGoMod)); err != nil {
		return err
	}

	return fs.WalkDir(goxpkg.EmbeddedSDK, ".", func(path string, d fs.DirEntry, walkErr error) error {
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
	})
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
