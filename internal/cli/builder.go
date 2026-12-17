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
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/newoxanamerym/GoVex/internal/diag"
	"github.com/newoxanamerym/GoVex/internal/modfile"
	"github.com/newoxanamerym/GoVex/internal/parser"
	"github.com/newoxanamerym/GoVex/internal/vex"
	"github.com/newoxanamerym/GoVex/internal/vex/clientjs"
	goxpkg "github.com/newoxanamerym/GoVex/pkg"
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
	GenDir           string // Where Vex writes generated `*_gox.go` files
	HasCustomMain    bool   // True if the user provides their own root `main.go`
	ForceEmbeddedSDK bool   // Forces extracting the embedded runtime SDK into `.gox/_sdk/`
	DefaultPort      int    // Default fallback port in generated main.go when PORT is unset (defaults to 3000)
	ClientJS         bool   // Runs components in the browser where possible
	sources          map[string]*goxSource
}

func (b *Builder) defaultPortStr() string {
	if b.DefaultPort > 0 && b.DefaultPort <= 65535 {
		return strconv.Itoa(b.DefaultPort)
	}
	return "3000"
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
		DefaultPort:   3000,
	}, nil
}

type goxTask struct {
	path string
	opts vex.Options
	data []byte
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

type goxSource struct {
	hash   [sha256.Size]byte
	file   *parser.File
	api    string
	output string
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
		if imp.IsCSS {
			continue
		}
		if t.opts.ModFile == nil {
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
	start := time.Now()
	var tasks []goxTask
	current := make(map[string]*goxSource)
	files := make(map[string]*parser.File)
	changed := make(map[string]bool)
	markChanged := func(path string) {
		changed[path], changed[filepath.Dir(path)] = true, true
	}
	err = b.walkGox(func(path string, opts vex.Options) error {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		old := b.sources[path]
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
		current[path], files[path] = src, src.file
		opts.ParsedFiles = files
		tasks = append(tasks, goxTask{path: path, opts: opts})
		return nil
	})
	if err != nil {
		return compiled, skipped, time.Since(start), err
	}
	for path := range b.sources {
		if current[path] == nil {
			markChanged(path)
		}
	}
	outputs := make(map[string]bool)
	pending := tasks[:0]
	for _, t := range tasks {
		src := current[t.path]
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
		output, err := vex.CompileFile(t.path, b.GenDir, t.opts)
		if err != nil {
			results[i].err = err
			return
		}
		src := current[t.path]
		src.output = output
		t.opts.SourceFile = t.path
		for _, w := range vex.Lint(src.file, t.opts) {
			results[i].warnings = append(results[i].warnings, w.Format())
		}
	})

	for i, res := range results {
		for _, w := range res.warnings {
			fmt.Printf("  %s %s\n", Yellow("⚠"), Yellow(w))
		}
		if res.err != nil {
			return compiled, skipped, time.Since(start), res.err
		}
		outputs[current[tasks[i].path].output] = true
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

// Check validates project sources with Vex without writing generated files or running Go.
func (b *Builder) Check() (int, error) {
	if err := b.validateGoFiles(); err != nil {
		return 0, err
	}
	var tasks []goxTask
	walkErr := b.walkGox(func(path string, opts vex.Options) error {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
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
		file, err := parser.Parse(string(t.data))
		if err != nil {
			results[i].err = fmt.Errorf("vex parse %s: %w", t.path, err)
			return
		}
		opts := t.opts
		opts.SourceFile, opts.SourceDir = t.path, filepath.Dir(t.path)
		opts.PackageName = vex.EffectiveModuleName(t.path, file.Module, opts.ModFile)
		if _, err := vex.Compile(file, opts); err != nil {
			results[i].err = fmt.Errorf("vex compile %s: %w", t.path, err)
			return
		}
		for _, w := range vex.Lint(file, opts) {
			results[i].warnings = append(results[i].warnings, w.Format())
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
	if walkErr == nil && !b.HasCustomMain {
		_, walkErr = b.loadEntrypoint()
	}
	return checked, walkErr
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

type externalGoxFile struct {
	path    string
	modFile *modfile.ModFile
}

func collectReachableExternalFiles(appFiles []string, rootMF *modfile.ModFile) []externalGoxFile {
	if rootMF == nil || len(appFiles) == 0 {
		return nil
	}

	type queueItem struct {
		path    string
		modFile *modfile.ModFile
		isApp   bool
	}

	var queue []queueItem
	for _, f := range appFiles {
		queue = append(queue, queueItem{path: filepath.Clean(f), modFile: rootMF, isApp: true})
	}

	visitedFiles := make(map[string]bool)
	visitedFullTargets := make(map[string]bool)
	dirEntriesCache := make(map[string][]string)
	fileExportsCache := make(map[string][]string) // file -> exported component/route names (nil = none)
	var out []externalGoxFile

	enqueueFile := func(filePath string, mf *modfile.ModFile) {
		clean := filepath.Clean(filePath)
		if visitedFiles[clean] {
			return
		}
		visitedFiles[clean] = true
		out = append(out, externalGoxFile{path: clean, modFile: mf})
		queue = append(queue, queueItem{path: clean, modFile: mf})
	}

	getFileExports := func(filePath string) []string {
		if exports, ok := fileExportsCache[filePath]; ok {
			return exports
		}
		raw, err := os.ReadFile(filePath)
		if err != nil {
			fileExportsCache[filePath] = nil
			return nil
		}
		astFile, err := parser.Parse(string(raw))
		if err != nil {
			fileExportsCache[filePath] = nil
			return nil
		}
		var exports []string
		for _, comp := range astFile.Components {
			if comp.Exported {
				exports = append(exports, comp.Name)
			}
		}
		for _, rb := range astFile.Routes {
			if rb.Exported {
				exports = append(exports, rb.Name)
			}
		}
		fileExportsCache[filePath] = exports
		return exports
	}

	enqueueTarget := func(targetPath string, mf *modfile.ModFile, wantedSymbols map[string]bool) {
		cleanTarget := filepath.Clean(targetPath)
		key := filepath.Clean(mf.RootDir) + "::" + cleanTarget
		if visitedFullTargets[key] {
			return
		}
		if len(wantedSymbols) == 0 {
			visitedFullTargets[key] = true
		}

		files, cached := dirEntriesCache[cleanTarget]
		if !cached {
			info, err := os.Stat(cleanTarget)
			if err != nil {
				return
			}
			if !info.IsDir() {
				if strings.HasSuffix(cleanTarget, ".gox") && !modfile.IsModFile(filepath.Base(cleanTarget)) {
					files = []string{cleanTarget}
				}
			} else if entries, err := os.ReadDir(cleanTarget); err == nil {
				for _, e := range entries {
					if !e.IsDir() && strings.HasSuffix(e.Name(), ".gox") && !modfile.IsModFile(e.Name()) {
						files = append(files, filepath.Join(cleanTarget, e.Name()))
					}
				}
			}
			dirEntriesCache[cleanTarget] = files
		}

		for _, f := range files {
			if visitedFiles[f] {
				continue
			}
			if len(wantedSymbols) == 0 {
				enqueueFile(f, mf)
				continue
			}
			exports := getFileExports(f)
			// Always keep helper files that declare no exported components/routes;
			// otherwise enqueue only if at least one exported symbol is requested.
			if len(exports) == 0 {
				enqueueFile(f, mf)
				continue
			}
			for _, sym := range exports {
				if wantedSymbols[sym] {
					enqueueFile(f, mf)
					break
				}
			}
		}
	}

	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]

		raw, err := os.ReadFile(cur.path)
		if err != nil {
			continue
		}
		astFile, err := parser.Parse(string(raw))
		if err != nil {
			continue
		}

		isEntry := cur.modFile.IsPackage() && filepath.Clean(cur.path) == filepath.Clean(cur.modFile.EntryPath())
		for _, imp := range astFile.GoxImports {
			if imp.IsCSS {
				continue
			}
			// Re-exports in a package entry file are selectively enqueued via
			// enqueueMatchingEntryExports when a consumer actually imports them.
			if imp.IsExport && isEntry {
				continue
			}
			target, err := cur.modFile.Resolve(imp.From)
			if err != nil {
				continue
			}
			cleanTarget := filepath.Clean(target)

			if extMF, isExt := loadExternalPackageMod(cleanTarget); isExt {
				if extMF.IsPackage() {
					entryPath := filepath.Clean(extMF.EntryPath())
					enqueueFile(entryPath, extMF)
					enqueueMatchingEntryExports(entryPath, extMF, imp, enqueueTarget)
				} else {
					enqueueTarget(cleanTarget, extMF, wantedFromImport(imp))
				}
				continue
			}

			if !cur.isApp {
				enqueueTarget(cleanTarget, cur.modFile, wantedFromImport(imp))
			}
		}
	}

	sort.Slice(out, func(i, j int) bool {
		return out[i].path < out[j].path
	})
	return out
}

func loadExternalPackageMod(dir string) (*modfile.ModFile, bool) {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return nil, false
	}
	pkgMF, err := modfile.Load(dir)
	if err != nil {
		return nil, false
	}
	if !pkgMF.IsPackage() && !strings.Contains(filepath.ToSlash(filepath.Clean(dir)), "/.gox/pkg/") {
		return nil, false
	}
	return pkgMF, true
}

func wantedFromImport(imp parser.GoxImport) map[string]bool {
	if !imp.IsNamed || len(imp.Items) == 0 {
		return nil
	}
	wanted := make(map[string]bool, len(imp.Items))
	for _, it := range imp.Items {
		wanted[it.Name] = true
	}
	return wanted
}

func enqueueMatchingEntryExports(
	entryPath string,
	extMF *modfile.ModFile,
	callerImp parser.GoxImport,
	enqueueTarget func(targetPath string, mf *modfile.ModFile, wantedSymbols map[string]bool),
) {
	raw, err := os.ReadFile(entryPath)
	if err != nil {
		return
	}
	entryAST, err := parser.Parse(string(raw))
	if err != nil {
		return
	}

	wanted := wantedFromImport(callerImp)

	for _, eImp := range entryAST.GoxImports {
		if eImp.IsCSS {
			continue
		}
		target, err := extMF.Resolve(eImp.From)
		if err != nil {
			continue
		}
		if !eImp.IsExport || !callerImp.IsNamed {
			enqueueTarget(target, extMF, nil)
			continue
		}
		if eImp.IsWildcard {
			enqueueTarget(target, extMF, wanted)
			continue
		}
		matched := make(map[string]bool)
		for _, exported := range eImp.Items {
			exposedName := exported.Name
			if exported.Alias != "" {
				exposedName = exported.Alias
			}
			if wanted[exposedName] {
				matched[exported.Name] = true
			}
		}
		if len(matched) > 0 {
			enqueueTarget(target, extMF, matched)
		}
	}
}

func collectExternalPackages(mf *modfile.ModFile) []*modfile.ModFile {
	if mf == nil {
		return nil
	}
	var out []*modfile.ModFile
	seen := make(map[string]bool)
	queue := []*modfile.ModFile{mf}

	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, entry := range cur.Entries {
			target, err := cur.Resolve(entry.Alias)
			if err != nil {
				continue
			}
			cleanTarget := filepath.Clean(target)
			if seen[cleanTarget] {
				continue
			}
			info, statErr := os.Stat(cleanTarget)
			if statErr != nil || !info.IsDir() {
				continue
			}
			pkgMF, loadErr := modfile.Load(cleanTarget)
			if loadErr != nil {
				continue
			}
			if !pkgMF.IsPackage() && !strings.Contains(filepath.ToSlash(cleanTarget), "/.gox/pkg/") {
				continue
			}
			seen[cleanTarget] = true
			out = append(out, pkgMF)
			queue = append(queue, pkgMF)
		}
	}
	return out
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
	} else if b.projectGoImportsSDK() {
		// Custom mains skip ensureAutoMain but still need the root SDK workspace.
		if err := b.EnsureGoMod(); err != nil {
			return stats, err
		}
	}

	if b.ClientJS {
		if stats.Client, err = b.translateClientJS(); err != nil {
			return stats, fmt.Errorf("client JavaScript: %w", err)
		}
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
	sdkTargetForGovex := "../_sdk"
	if !b.ForceEmbeddedSDK && localGoXRepoExists(goxRepoRoot) {
		fmt.Fprintf(&goModBuf, "replace github.com/newoxanamerym/GoVex => %s\n", goxRepoRoot)
		sdkTargetForGovex = goxRepoRoot
	} else {
		if err := b.extractEmbeddedSDK(); err != nil {
			return fmt.Errorf("extract embedded SDK: %w", err)
		}
		fmt.Fprintf(&goModBuf, "replace github.com/newoxanamerym/GoVex => ./_sdk\n")
	}
	if err := b.extractGovexModule(sdkTargetForGovex, goVer); err != nil {
		return fmt.Errorf("extract govex alias module: %w", err)
	}
	fmt.Fprintf(&goModBuf, "require govex v0.0.0-00010101000000-000000000000\n")
	fmt.Fprintf(&goModBuf, "replace govex => ./_govex\n")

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

	// Bridge any external GoVex packages that bring their own `go.mod`.
	if hasModFile(b.ProjectDir) {
		if mf, mfErr := modfile.Load(b.ProjectDir); mfErr == nil {
			for _, pkgMF := range collectExternalPackages(mf) {
				pkgModBytes, err := os.ReadFile(filepath.Join(pkgMF.RootDir, "go.mod"))
				if err != nil {
					continue
				}
				pkgModName, pkgDirectives, pkgGoVer := parseUserGoMod(string(pkgModBytes))
				if pkgGoVer != "" && version.Compare("go"+pkgGoVer, "go"+goVer) > 0 {
					goVer = pkgGoVer
				}
				if pkgModName != "" && pkgModName != userModName && pkgModName != "github.com/newoxanamerym/GoVex" && pkgModName != "__gox_internal__" {
					fmt.Fprintf(&goModBuf, "\nrequire %s v0.0.0-00010101000000-000000000000\n", pkgModName)
					fmt.Fprintf(&goModBuf, "replace %s => %s\n", pkgModName, pkgMF.RootDir)
				}
				if pkgDirectives != "" {
					goModBuf.WriteString("\n")
					goModBuf.WriteString(pkgDirectives)
					goModBuf.WriteString("\n")
				}
			}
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
		if found {
			return nil
		}
		for _, imp := range f.Imports {
			impPath, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				continue
			}
			if impPath == "govex/styles" || impPath == "github.com/newoxanamerym/GoVex" || strings.HasPrefix(impPath, "github.com/newoxanamerym/GoVex/") {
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
	if err := b.extractGovexModule("../_sdk", goVer); err != nil {
		return fmt.Errorf("extract govex alias module for go.work: %w", err)
	}
	workPath := filepath.Join(b.ProjectDir, "go.work")
	if existing, err := os.ReadFile(workPath); err == nil {
		if !strings.HasPrefix(string(existing), managedGoWorkHeader) {
			return nil
		}
	}
	content := fmt.Sprintf("%s\ngo %s\n\nuse (\n\t.\n\t./.gox/_sdk\n\t./.gox/_govex\n)\n", managedGoWorkHeader, goVer)
	return writeIfChanged(workPath, []byte(content))
}

func (b *Builder) extractGovexModule(sdkTarget, goVer string) error {
	govexRoot := filepath.Join(b.WorkDir, "_govex")
	stylesDir := filepath.Join(govexRoot, "styles")
	if err := os.MkdirAll(stylesDir, 0o755); err != nil {
		return err
	}
	goMod := fmt.Sprintf("module govex\n\ngo %s\n\nrequire github.com/newoxanamerym/GoVex v0.0.0-00010101000000-000000000000\nreplace github.com/newoxanamerym/GoVex => %s\n", goVer, sdkTarget)
	if err := writeIfChanged(filepath.Join(govexRoot, "go.mod"), []byte(goMod)); err != nil {
		return err
	}
	return writeIfChanged(filepath.Join(stylesDir, "styles.go"), []byte(govexStylesAliasSource))
}

const govexStylesAliasSource = `// Code generated by GoVex (govex). DO NOT EDIT.
package styles

import realstyles "github.com/newoxanamerym/GoVex/pkg/styles"

type Style = realstyles.Style
type Keyframes = realstyles.Keyframes

var Colors = realstyles.Colors

func DefineKeyframes(name string, steps map[string]Style) Keyframes {
	return realstyles.DefineKeyframes(name, steps)
}
func ReducedMotionNone() *Style                 { return realstyles.ReducedMotionNone() }
func Fluid(min, preferred, max string) string   { return realstyles.Fluid(min, preferred, max) }
func AutoGrid(minColWidth, gap string) Style    { return realstyles.AutoGrid(minColWidth, gap) }
func Row(gap string) Style                      { return realstyles.Row(gap) }
func Col(gap string) Style                      { return realstyles.Col(gap) }
func Stack(gap string, from ...string) Style    { return realstyles.Stack(gap, from...) }
func ContainerBox(name ...string) Style         { return realstyles.ContainerBox(name...) }
func Px(n int) string                           { return realstyles.Px(n) }
func Rem(n float64) string                      { return realstyles.Rem(n) }
func Pct(n float64) string                      { return realstyles.Pct(n) }
func EdgeAll(v string) string                   { return realstyles.EdgeAll(v) }
func EdgeXY(vertical, horizontal string) string { return realstyles.EdgeXY(vertical, horizontal) }
func Border(widthPx int, color string) string   { return realstyles.Border(widthPx, color) }
`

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
		port = %q
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	shutdownTimeout := 10 * time.Second
	if err := app.ListenAndServeContext(ctx, ":"+port, shutdownTimeout); err != nil {
		log.Fatal(err)
	}
}
`, astFile.Module, appTitle, b.defaultPortStr())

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
		port = %q
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	shutdownTimeout := 10 * time.Second
	if err := app.ListenAndServeContext(ctx, ":"+port, shutdownTimeout); err != nil {
		log.Fatal(err)
	}
}
`, extraImports, astFile.Module, embedDecl, configApply, cfgWire, staticWire, b.defaultPortStr())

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
	if existing, err := os.ReadFile(stampPath); err == nil && string(existing) == stamp {
		return nil
	}
	if err := os.MkdirAll(sdkRoot, 0o755); err != nil {
		return err
	}
	sdkGoMod := fmt.Sprintf("module github.com/newoxanamerym/GoVex\n\ngo %s\n", sdkMinGoVersion)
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
