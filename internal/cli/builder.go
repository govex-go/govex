package cli

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/govex-go/govex/internal/diag"
	"github.com/govex-go/govex/internal/modfile"
	"github.com/govex-go/govex/internal/parser"
	"github.com/govex-go/govex/internal/vex"
	"github.com/govex-go/govex/internal/vex/clientjs"
)

// BuildStats reports timings and counts from a Vex + Go build pass.
type BuildStats struct {
	GoxCompiled int
	GoxSkipped  int
	VexTime     time.Duration
	GoBuildTime time.Duration
	OutputPath  string
	Client      []clientjs.Package // With ClientJS, what became of every component
}

// Builder performs incremental Vex transpilation and Go compilation for a GoX project.
type Builder struct {
	ProjectDir       string
	WorkDir          string // Hidden `.gox/` workspace directory
	AutoDir          string // Hidden `.gox/_auto/` module directory for auto-generated main.go
	GenDir           string // Where Vex writes generated `*_gox.go` files
	HasCustomMain    bool   // True if the user provides their own root `main.go`
	ForceEmbeddedSDK bool   // Forces extracting the embedded runtime SDK into `.gox/_sdk/`
	DefaultPort      int    // Default fallback port in generated main.go when PORT is unset (defaults to 3000)
	ClientJS         bool   // Runs components in the browser where possible
	AllowLocalExt    bool   // Allows relative .. alias targets in _mod.gox for local extension testing
	PreviewFile      string // Optional .gox file to preview inside a pkg { ... } extension repo

	// OnNewerSDK lets the LSP reuse a newer cached SDK and warn about its outdated binary.
	OnNewerSDK func(string)

	sources map[goxSourceKey]*goxSource
}

// BuildDir returns the Go module directory where `go build`, `go test`, and `gopls` run.
func (b *Builder) BuildDir() string {
	if b.HasCustomMain {
		return b.ProjectDir
	}
	return b.AutoDir
}

func (b *Builder) defaultPortStr() string {
	if b.DefaultPort > 0 && b.DefaultPort <= 65535 {
		return strconv.Itoa(b.DefaultPort)
	}
	return "3000"
}

// NewBuilder creates a Builder rooted at projectDir.
// All generated files always live inside `.gox/` so the project root stays clean:
// - without a root `main.go`: `.gox/_auto/{go.mod,main.go,gen/,_static/}`
// - with a root `main.go`: `.gox/gen/` (part of the root Go module)
func NewBuilder(projectDir string) (*Builder, error) {
	abs, err := filepath.Abs(projectDir)
	if err != nil {
		return nil, err
	}
	workDir := filepath.Join(abs, ".gox")
	autoDir := filepath.Join(workDir, "_auto")
	_, mainErr := os.Stat(filepath.Join(abs, "main.go"))
	hasCustomMain := mainErr == nil

	genDir := filepath.Join(autoDir, "gen")
	if hasCustomMain {
		genDir = filepath.Join(workDir, "gen")
	}

	return &Builder{
		ProjectDir:    abs,
		WorkDir:       workDir,
		AutoDir:       autoDir,
		GenDir:        genDir,
		HasCustomMain: hasCustomMain,
		DefaultPort:   3000,
	}, nil
}

type goxTask struct {
	path string
	opts vex.Options
	data []byte
}

func hasNestedProjectManifest(dir string) bool {
	for _, name := range []string{modfile.FileName, modfile.AltFileName, "go.mod"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			return true
		}
	}
	return false
}

func runWorkerPool(n int, fn func(int)) {
	if n <= 1 {
		for i := 0; i < n; i++ {
			fn(i)
		}
		return
	}
	workers := runtime.GOMAXPROCS(0)
	if workers < 1 {
		workers = 1
	}
	if workers > n {
		workers = n
	}
	var next atomic.Int64
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for {
				idx := int(next.Add(1) - 1)
				if idx >= n {
					return
				}
				fn(idx)
			}
		}()
	}
	wg.Wait()
}

// One source can be compiled as both a local and a namespaced package
// during an extension preview. Each output needs its own cache entry.
type goxSourceKey struct {
	path      string
	genPrefix string
}

func (t goxTask) sourceKey() goxSourceKey {
	return goxSourceKey{path: t.path, genPrefix: t.opts.GenPrefix}
}

type goxSource struct {
	hash    [sha256.Size]byte
	file    *parser.File
	api     string
	output  string
	lineMap *vex.LineMap
}

// Only the declarations used by Vex's module scan affect callers. A body-only
// edit should not cause the rest of the package to be regenerated.
func moduleAPI(file *parser.File) string {
	var api strings.Builder
	fmt.Fprintf(&api, "%q", file.Module)
	for _, c := range file.Components {
		fmt.Fprintf(&api, " component %q %t %q", c.Name, c.Exported, c.Params)
	}
	for _, r := range file.Routes {
		fmt.Fprintf(&api, " routes %q %t", r.Name, r.Exported)
	}
	return api.String()
}

func (t goxTask) needsRebuild(changed map[string]bool) bool {
	// Vex also resolves components declared by siblings without an import.
	if changed[filepath.Dir(t.path)] {
		return true
	}
	for _, imp := range t.opts.ParsedFiles[t.path].GoxImports {
		// The stylesheet is part of the output, and only its name is in the .gox file.
		if imp.IsCSS || t.opts.ModFile == nil {
			return true
		}
		target, err := t.opts.ModFile.Resolve(imp.From)
		if err != nil || changed[target] {
			return true
		}
	}
	return false
}

// CompileGox builds changed sources and callers of changed modules.
func (b *Builder) CompileGox() (compiled int, skipped int, elapsed time.Duration, err error) {
	return b.compileGox(true)
}

func (b *Builder) compileGox(reportWarnings bool) (compiled int, skipped int, elapsed time.Duration, err error) {
	start := time.Now()
	var tasks []goxTask
	current := make(map[goxSourceKey]*goxSource)
	files := make(map[string]*parser.File)
	changed := make(map[string]bool)
	markChanged := func(path string) {
		changed[path], changed[filepath.Dir(path)] = true, true
	}
	err = b.walkGox(reportWarnings, func(path string, opts vex.Options) error {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		task := goxTask{path: path, opts: opts}
		key := task.sourceKey()
		old := b.sources[key]
		src := old
		if old == nil || old.hash != sum {
			file, err := parser.Parse(string(data))
			if err != nil {
				return fmt.Errorf("vex parse %s: %w", path, err)
			}
			src = &goxSource{hash: sum, file: file, api: moduleAPI(file)}
		}
		if old == nil || old.api != src.api {
			markChanged(path)
		}
		current[key], files[path] = src, src.file
		task.opts.ParsedFiles = files
		tasks = append(tasks, task)
		return nil
	})
	if err != nil {
		return compiled, skipped, time.Since(start), err
	}
	for key := range b.sources {
		if current[key] == nil {
			markChanged(key.path)
		}
	}
	outputs := make(map[string]bool)
	pending := tasks[:0]
	for _, t := range tasks {
		src := current[t.sourceKey()]
		if src.output != "" && !t.needsRebuild(changed) {
			if _, err := os.Stat(src.output); err == nil {
				outputs[src.output] = true
				skipped++
				continue
			}
		}
		pending = append(pending, t)
	}
	tasks = pending
	// A failed parallel build can leave some outputs updated. A retry must
	// not skip those files on the strength of the last successful build.
	prune := b.sources == nil || len(changed) > 0
	b.sources = nil

	type compileResult struct {
		warnings []string
		err      error
	}
	results := make([]compileResult, len(tasks))
	runWorkerPool(len(tasks), func(i int) {
		t := tasks[i]
		output, lineMap, err := vex.CompileFileWithLineMap(t.path, b.GenDir, t.opts)
		if err != nil {
			results[i].err = err
			return
		}
		src := current[t.sourceKey()]
		src.output = output
		src.lineMap = lineMap
		t.opts.SourceFile = t.path
		if reportWarnings && !isExternalGoxFile(b.ProjectDir, t.path) {
			for _, w := range vex.Lint(src.file, t.opts) {
				results[i].warnings = append(results[i].warnings, w.Format())
			}
		}
	})

	for i, res := range results {
		for _, w := range res.warnings {
			fmt.Printf("  %s %s\n", Yellow("⚠"), Yellow(w))
		}
		if res.err != nil {
			return compiled, skipped, time.Since(start), res.err
		}
		outputs[current[tasks[i].sourceKey()].output] = true
		compiled++
	}
	if prune {
		if err := b.pruneGenerated(outputs); err != nil {
			return compiled, skipped, time.Since(start), err
		}
	}
	b.sources = current
	return compiled, skipped, time.Since(start), nil
}

// A fresh builder can inherit generated files from a previous invocation.
// The gen directory may also contain handwritten files in custom-main projects.
func (b *Builder) pruneGenerated(outputs map[string]bool) error {
	return filepath.WalkDir(b.GenDir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			if path == b.GenDir && os.IsNotExist(err) {
				return nil
			}
			return err
		}
		// CompileFile writes to gen/<package>/ or gen/__pkg__/<pkg>/<package>/.
		if entry.IsDir() && path != b.GenDir && filepath.Dir(path) != b.GenDir {
			rel, relErr := filepath.Rel(b.GenDir, path)
			if relErr != nil || !strings.HasPrefix(filepath.ToSlash(rel), "__pkg__") {
				return filepath.SkipDir
			}
		}
		if !entry.Type().IsRegular() || filepath.Dir(path) == b.GenDir || !strings.HasSuffix(path, "_gox.go") || outputs[path] {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.HasPrefix(string(data), vex.GeneratedHeader) {
			return os.Remove(path)
		}
		return nil
	})
}

// Check validates project sources with Vex without running Go, and refreshes
// any existing managed go.work if go.mod declares a newer Go directive.
func (b *Builder) Check() (int, error) {
	if err := b.validateGoFiles(); err != nil {
		return 0, err
	}
	var tasks []goxTask
	var hasPackageEntry bool
	walkErr := b.walkGox(true, func(path string, opts vex.Options) error {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		// An imported package's entry cannot stand in for the root project's entrypoint.
		if mf := opts.ModFile; mf.IsPackage() && mf.RootDir == b.ProjectDir && path == mf.EntryPath() {
			hasPackageEntry = true
		}
		tasks = append(tasks, goxTask{path: path, opts: opts, data: data})
		return nil
	})

	type checkResult struct {
		warnings []string
		err      error
		ok       bool
	}
	results := make([]checkResult, len(tasks))
	runWorkerPool(len(tasks), func(i int) {
		t := tasks[i]
		text := string(t.data)
		file, err := parser.Parse(text)
		if err != nil {
			results[i].err = fmt.Errorf("vex parse %s: %w", t.path, err)
			return
		}
		opts := t.opts
		opts.SourceFile, opts.SourceDir = t.path, filepath.Dir(t.path)
		opts.PackageName = vex.EffectiveModuleName(t.path, file.Module, opts.ModFile)
		if err := vex.Check(file, opts); err != nil {
			results[i].err = fmt.Errorf("vex compile %s: %w", t.path, err)
			return
		}
		if !isExternalGoxFile(b.ProjectDir, t.path) {
			for _, w := range diag.FilterIgnored(vex.Lint(file, opts), text) {
				results[i].warnings = append(results[i].warnings, w.Format())
			}
		}
		results[i].ok = true
	})

	checked := 0
	var fileErrors []error
	for _, res := range results {
		for _, w := range res.warnings {
			fmt.Printf("  %s %s\n", Yellow("⚠"), Yellow(w))
		}
		if res.err != nil {
			fileErrors = append(fileErrors, res.err)
			continue
		}
		if res.ok {
			checked++
		}
	}
	if len(fileErrors) > 0 {
		return checked, errors.Join(append(fileErrors, walkErr)...)
	}
	if walkErr == nil && !b.HasCustomMain && !hasPackageEntry {
		_, walkErr = b.loadEntrypoint()
	}
	if walkErr == nil {
		walkErr = b.refreshManagedGoWork()
	}
	return checked, walkErr
}

// walkGox visits sources in the same scope and module context for check and build.
func (b *Builder) walkGox(reportWarnings bool, visit func(string, vex.Options) error) error {
	var mf *modfile.ModFile
	if hasModFile(b.ProjectDir) {
		var err error
		mf, err = modfile.LoadWithOptions(b.ProjectDir, modfile.LoadOptions{AllowLocalExt: b.AllowLocalExt})
		if err != nil {
			return err
		}
		if reportWarnings {
			for _, w := range mf.Warnings {
				fmt.Printf("  %s %s\n", Yellow("⚠"), Yellow(w.Format()))
			}
		}
	}

	userMod := ""
	if userModBytes, readErr := os.ReadFile(filepath.Join(b.ProjectDir, "go.mod")); readErr == nil {
		userMod, _, _ = parseUserGoMod(string(userModBytes))
	}
	genMod := "__gox_internal__"
	if b.HasCustomMain && userMod != "" {
		genMod = userMod + "/.gox"
	}

	var allowedDirs []string
	var rootEntryFile string
	if b.PreviewFile != "" {
		previewPath, pkgMF, prevErr := b.validatePreviewFile()
		if prevErr != nil {
			return prevErr
		}
		mf = pkgMF
		if mf.Pkg.Name != "" {
			if mf.Aliases == nil {
				mf.Aliases = make(map[string]string)
			}
			if _, exists := mf.Aliases[mf.Pkg.Name]; !exists {
				mf.Aliases[mf.Pkg.Name] = "."
			}
		}
		rootEntryFile = previewPath
		allowedDirs = append(allowedDirs, filepath.Dir(previewPath))
		for _, entry := range mf.Entries {
			if target, rErr := mf.Resolve(entry.Alias); rErr == nil {
				allowedDirs = append(allowedDirs, filepath.Clean(target))
			}
		}
	} else if rootPath, rootErr := b.findRootGox(); rootErr == nil {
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

	scans := &vex.ScanCache{}
	var appFiles []string
	if err := filepath.WalkDir(b.ProjectDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == ".gox" || name == "node_modules" || name == "dist" || name == "gen" {
				return filepath.SkipDir
			}
			if path != b.ProjectDir && hasNestedProjectManifest(path) {
				explicit := false
				cleanPath := filepath.Clean(path)
				for _, dir := range allowedDirs {
					if cleanPath == dir || strings.HasPrefix(dir, cleanPath+string(filepath.Separator)) {
						explicit = true
						break
					}
				}
				if !explicit {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".gox") || modfile.IsModFile(d.Name()) {
			return nil
		}
		if !inSrcScope(path) {
			return nil
		}

		appFiles = append(appFiles, path)
		opts := vex.DefaultOptions()
		opts.Scans = scans
		opts.ModFile = mf
		opts.GenModule = genMod
		opts.UserModule = userMod
		opts.ProjectDir = b.ProjectDir

		return visit(path, opts)
	}); err != nil {
		return err
	}

	// Visit only the `.gox/pkg/...` or `pkg`-enabled external package files actually reachable
	// from the app's imports (import-level tree-shaking).
	pkgModCache := make(map[string]string)
	for _, ef := range collectReachableExternalFiles(appFiles, mf) {
		pkgMF := ef.modFile
		pkgUserMod, ok := pkgModCache[pkgMF.RootDir]
		if !ok {
			if pkgModBytes, readErr := os.ReadFile(filepath.Join(pkgMF.RootDir, "go.mod")); readErr == nil {
				pkgUserMod, _, _ = parseUserGoMod(string(pkgModBytes))
			}
			pkgModCache[pkgMF.RootDir] = pkgUserMod
		}
		opts := vex.DefaultOptions()
		opts.Scans = scans
		opts.ModFile = pkgMF
		opts.GenModule = genMod
		opts.GenPrefix = vex.PackageGenPrefix(pkgMF.RootDir)
		opts.UserModule = pkgUserMod
		opts.ProjectDir = pkgMF.RootDir
		if err := visit(ef.path, opts); err != nil {
			return err
		}
	}
	return nil
}

func (b *Builder) Build(outputBin string, devMode bool) (BuildStats, error) {
	return b.BuildContext(context.Background(), outputBin, devMode)
}

// BuildContext allows callers such as the LSP to cancel the diagnostic Go build.
func (b *Builder) BuildContext(ctx context.Context, outputBin string, devMode bool) (BuildStats, error) {
	var stats BuildStats
	if err := ctx.Err(); err != nil {
		return stats, err
	}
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

	buildDir := b.BuildDir()
	if !b.HasCustomMain {
		if err := b.ensureAutoMain(); err != nil {
			return stats, err
		}
	} else {
		// Custom mains skip ensureAutoMain but still clean legacy `.gox/go.mod` and ensure root SDK workspace.
		if err := b.EnsureGoMod(); err != nil {
			return stats, err
		}
	}

	if b.ClientJS {
		if stats.Client, err = b.translateClientJS(); err != nil {
			return stats, fmt.Errorf("client JavaScript: %w", err)
		}
	}

	// The LSP discards diagnostic builds. On Windows os.DevNull is "NUL",
	// which looks like a relative path but must reach go build unchanged.
	if outputBin != os.DevNull {
		if !filepath.IsAbs(outputBin) {
			outputBin = filepath.Join(b.ProjectDir, outputBin)
		}
		if err := os.MkdirAll(filepath.Dir(outputBin), 0o755); err != nil {
			return stats, err
		}
	}

	args := []string{"build"}
	if devMode {
		args = append(args, `-gcflags=-N -l`)
	} else {
		args = append(args, "-trimpath", `-ldflags=-s -w`)
	}
	args = append(args, "-o", outputBin, ".")

	goStart := time.Now()
	cmd := exec.CommandContext(ctx, "go", args...)
	if ctx.Done() != nil {
		cmd.WaitDelay = time.Second
	}
	cmd.Dir = buildDir
	if !b.HasCustomMain {
		cmd.Env = append(os.Environ(), "GOWORK=off")
	}
	out, err := cmd.CombinedOutput()
	stats.GoBuildTime = time.Since(goStart)
	stats.OutputPath = outputBin
	if err != nil {
		msg := strings.TrimSpace(b.remapGoBuildErrors(string(out), buildDir))
		if strings.Contains(msg, "contains no embeddable files") {
			msg += "\n  hint: Go's //go:embed cannot embed an empty directory — add a file (e.g. public/.gitkeep) or remove the //go:embed directive from main.go"
		}
		return stats, fmt.Errorf("go build failed:\n%s", msg)
	}
	return stats, nil
}

// remapGoBuildErrors rewrites compiler error paths pointing at generated `*_gox.go` files
// back to their originating `.gox` file and best-matching source line.
func (b *Builder) syncStaticAssets(srcDir string) (bool, error) {
	info, err := os.Stat(srcDir)
	if err != nil {
		return false, fmt.Errorf("app.static directory %q does not exist: %w", srcDir, err)
	}
	if !info.IsDir() {
		return false, fmt.Errorf("app.static path %q is not a directory", srcDir)
	}
	destRoot := filepath.Join(b.AutoDir, "_static")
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

// isExternalGoxFile reports whether path is outside projectDir or inside its
// .gox/ directory (installed packages / generated files).
func isExternalGoxFile(projectDir, path string) bool {
	if projectDir == "" || path == "" {
		return false
	}
	rel, err := filepath.Rel(projectDir, path)
	if err != nil {
		return true
	}
	slash := filepath.ToSlash(rel)
	return strings.HasPrefix(slash, "..") || strings.HasPrefix(slash, ".gox/")
}
