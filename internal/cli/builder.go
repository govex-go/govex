package cli

import (
	"cmp"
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
	"regexp"
	"runtime"
	"slices"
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
	AutoDir          string // Hidden `.gox/_auto/` module directory for auto-generated main.go
	GenDir           string // Where Vex writes generated `*_gox.go` files
	HasCustomMain    bool   // True if the user provides their own root `main.go`
	ForceEmbeddedSDK bool   // Forces extracting the embedded runtime SDK into `.gox/_sdk/`
	DefaultPort      int    // Default fallback port in generated main.go when PORT is unset (defaults to 3000)
	ClientJS         bool   // Runs components in the browser where possible
	AllowLocalExt    bool   // Allows relative .. alias targets in _mod.gox for local extension testing
	PreviewFile      string // Optional .gox file to preview inside a pkg { ... } extension repo
	sources          map[goxSourceKey]*goxSource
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
	current := make(map[goxSourceKey]*goxSource)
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

// Check validates project sources with Vex without writing generated files or running Go.
func (b *Builder) Check() (int, error) {
	if err := b.validateGoFiles(); err != nil {
		return 0, err
	}
	var tasks []goxTask
	var hasPackageEntry bool
	walkErr := b.walkGox(func(path string, opts vex.Options) error {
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
	if walkErr == nil && !b.HasCustomMain && !hasPackageEntry {
		_, walkErr = b.loadEntrypoint()
	}
	return checked, walkErr
}

// walkGox visits sources in the same scope and module context for check and build.
func (b *Builder) walkGox(visit func(string, vex.Options) error) error {
	var mf *modfile.ModFile
	if hasModFile(b.ProjectDir) {
		var err error
		mf, err = modfile.LoadWithOptions(b.ProjectDir, modfile.LoadOptions{AllowLocalExt: b.AllowLocalExt})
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
		parsed  *parser.File // available when this file was just parsed for its exports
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

	enqueueFile := func(filePath string, mf *modfile.ModFile, parsed *parser.File) {
		clean := filepath.Clean(filePath)
		if visitedFiles[clean] {
			return
		}
		visitedFiles[clean] = true
		out = append(out, externalGoxFile{path: clean, modFile: mf})
		queue = append(queue, queueItem{path: clean, modFile: mf, parsed: parsed})
	}

	getFileExports := func(filePath string) ([]string, *parser.File) {
		if exports, ok := fileExportsCache[filePath]; ok {
			return exports, nil
		}
		raw, err := os.ReadFile(filePath)
		if err != nil {
			fileExportsCache[filePath] = nil
			return nil, nil
		}
		astFile, err := parser.Parse(string(raw))
		if err != nil {
			fileExportsCache[filePath] = nil
			return nil, nil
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
		return exports, astFile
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
				enqueueFile(f, mf, nil)
				continue
			}
			exports, parsed := getFileExports(f)
			// Always keep helper files that declare no exported components/routes;
			// otherwise enqueue only if at least one exported symbol is requested.
			if len(exports) == 0 {
				enqueueFile(f, mf, parsed)
				continue
			}
			for _, sym := range exports {
				if wantedSymbols[sym] {
					enqueueFile(f, mf, parsed)
					break
				}
			}
		}
	}

	for len(queue) > 0 {
		cur := queue[0]
		queue[0].parsed = nil // release the AST as soon as this file has been walked
		queue = queue[1:]

		astFile := cur.parsed
		if astFile == nil {
			raw, err := os.ReadFile(cur.path)
			if err != nil {
				continue
			}
			astFile, err = parser.Parse(string(raw))
			if err != nil {
				continue
			}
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
					enqueueFile(entryPath, extMF, nil)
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
	cmd := exec.Command("go", args...)
	cmd.Dir = buildDir
	if !b.HasCustomMain {
		cmd.Env = append(os.Environ(), "GOWORK=off")
	}
	out, err := cmd.CombinedOutput()
	stats.GoBuildTime = time.Since(goStart)
	stats.OutputPath = outputBin
	if err != nil {
		return stats, fmt.Errorf("go build failed:\n%s", strings.TrimSpace(b.remapGoBuildErrors(string(out), buildDir)))
	}
	return stats, nil
}

// remapGoBuildErrors rewrites compiler error paths pointing at generated `*_gox.go` files
// back to their originating `.gox` file and best-matching source line.
func (b *Builder) remapGoBuildErrors(rawOut, buildDir string) string {
	if len(b.sources) == 0 {
		return rawOut
	}
	type goxTarget struct {
		path    string
		lineMap *vex.LineMap
	}
	genToGox := make(map[string]goxTarget, len(b.sources))
	for key, src := range b.sources {
		if src != nil && src.output != "" {
			genToGox[filepath.Clean(src.output)] = goxTarget{path: key.path, lineMap: src.lineMap}
		}
	}
	if len(genToGox) == 0 {
		return rawOut
	}

	lines := strings.Split(rawOut, "\n")
	goxCache := make(map[string][]string)
	genCache := make(map[string][]string)
	readLines := func(cache map[string][]string, p string) []string {
		if ls, ok := cache[p]; ok {
			return ls
		}
		data, err := os.ReadFile(p)
		if err != nil {
			cache[p] = nil
			return nil
		}
		ls := strings.Split(string(data), "\n")
		cache[p] = ls
		return ls
	}

	for i, rawLine := range lines {
		trimmed := strings.TrimSpace(rawLine)
		parts := strings.SplitN(trimmed, ":", 4)
		if len(parts) < 4 {
			continue
		}
		genLineNum, err := strconv.Atoi(parts[1])
		colNum, colErr := strconv.Atoi(parts[2])
		if err != nil || genLineNum <= 0 || colErr != nil {
			continue
		}
		cand := parts[0]
		if !filepath.IsAbs(cand) {
			cand = filepath.Join(buildDir, cand)
		}
		target, ok := genToGox[filepath.Clean(cand)]
		if !ok {
			continue
		}
		relGox, relErr := filepath.Rel(b.ProjectDir, target.path)
		if relErr != nil {
			relGox = target.path
		}
		mappedLine := mapGenLineToGox(readLines(genCache, filepath.Clean(cand)), genLineNum, colNum, readLines(goxCache, target.path), strings.TrimSpace(parts[3]), target.lineMap)
		indent := rawLine[:len(rawLine)-len(strings.TrimLeft(rawLine, " \t"))]
		lines[i] = fmt.Sprintf("%s%s:%d:%s:%s", indent, filepath.ToSlash(relGox), mappedLine, parts[2], parts[3])
	}
	return strings.Join(lines, "\n")
}

func mapGenLineToGox(genLines []string, genLineNum, genCol int, goxLines []string, errMsg string, lm *vex.LineMap) int {
	if len(goxLines) == 0 {
		return 1
	}
	var genLine, needle string
	if genLineNum >= 1 && genLineNum <= len(genLines) {
		genLine = genLines[genLineNum-1]
		needle = strings.TrimSpace(genLine)
	}
	if lr, ok := lm.Range(genLineNum); ok {
		if line := matchSpanLine(lr.Spans, genLine, genCol); line > 0 {
			return line
		}
		if lr.Start == lr.End {
			return lr.Start
		}
		if line := matchGoxLineInRange(needle, goxLines, errMsg, lr.Start, lr.End); line > 0 {
			return line
		}
		return lr.Start
	}
	if line := matchGoxLineInRange(needle, goxLines, errMsg, 1, len(goxLines)); line > 0 {
		return line
	}
	return 1
}

func matchSpanLine(spans []vex.LineSpan, genLine string, genCol int) int {
	if len(spans) == 0 || genCol <= 0 || genLine == "" {
		return 0
	}
	colIdx, bestLine, bestLen := genCol-1, 0, 0
	for _, sp := range spans {
		snippet, _, _ := strings.Cut(sp.Snippet, "\n")
		snippet = strings.TrimSpace(snippet)
		if snippet == "" {
			continue
		}
		for off := 0; ; {
			idx := strings.Index(genLine[off:], snippet)
			if idx == -1 {
				break
			}
			start := off + idx
			if colIdx >= start && colIdx <= start+len(snippet) && (bestLine == 0 || len(snippet) < bestLen) {
				bestLine, bestLen = sp.Line, len(snippet)
			}
			off = start + 1
		}
	}
	return bestLine
}

func matchGoxLineInRange(needle string, goxLines []string, errMsg string, startLine, endLine int) int {
	startLine, endLine = max(1, startLine), min(len(goxLines), endLine)
	if needle != "" {
		for i := startLine - 1; i < endLine; i++ {
			if strings.TrimSpace(goxLines[i]) == needle {
				return i + 1
			}
		}
	}
	if fields := strings.Fields(errMsg); len(fields) > 0 {
		tok := strings.Trim(fields[0], "`\"'():;,")
		if len(tok) >= 2 && (strings.Contains(tok, ".") || isIdentToken(tok)) {
			for i := startLine - 1; i < endLine; i++ {
				if strings.Contains(goxLines[i], tok) {
					return i + 1
				}
			}
		}
	}
	if len(needle) > 6 {
		prefix := needle[:min(len(needle), 16)]
		for i := startLine - 1; i < endLine; i++ {
			if strings.Contains(goxLines[i], prefix) {
				return i + 1
			}
		}
	}
	return 0
}

func isIdentToken(s string) bool {
	for i, r := range s {
		if !(r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (i > 0 && r >= '0' && r <= '9')) {
			return false
		}
	}
	return s != ""
}

// findRootGox locates the project's entrypoint `.gox` file (`_app.gox` or `App.gox`):
//  1. `root` (or `app` / `route`) alias in `_mod.gox` or `_mods.gox`
//  2. `_app.gox`
//  3. `core/App.gox`
//  4. `src/App.gox`
//  5. `App.gox`
func (b *Builder) validatePreviewFile() (string, *modfile.ModFile, error) {
	if !hasModFile(b.ProjectDir) {
		return "", nil, fmt.Errorf("--preview is only supported in a GoVex extension project (missing _mod.gox with pkg { ... })")
	}
	mf, err := modfile.LoadWithOptions(b.ProjectDir, modfile.LoadOptions{AllowLocalExt: b.AllowLocalExt})
	if err != nil {
		return "", nil, err
	}
	if !mf.IsPackage() {
		return "", nil, fmt.Errorf("--preview is only supported in a GoVex extension project (missing pkg { ... } in %s)", mf.FileName)
	}
	previewPath := b.PreviewFile
	if !filepath.IsAbs(previewPath) {
		previewPath = filepath.Join(b.ProjectDir, previewPath)
	}
	previewPath = filepath.Clean(previewPath)
	if !strings.HasSuffix(previewPath, ".gox") {
		return "", nil, fmt.Errorf("--preview target must be a .gox file: %s", b.PreviewFile)
	}
	info, err := os.Stat(previewPath)
	if err != nil {
		return "", nil, fmt.Errorf("--preview file not found (%s): %w", b.PreviewFile, err)
	}
	if info.IsDir() {
		return "", nil, fmt.Errorf("--preview target is a directory, expected a .gox file: %s", b.PreviewFile)
	}
	return previewPath, mf, nil
}

func (b *Builder) findRootGox() (string, error) {
	if b.PreviewFile != "" {
		previewPath, _, err := b.validatePreviewFile()
		if err != nil {
			return "", err
		}
		return previewPath, nil
	}
	if mf, err := modfile.LoadWithOptions(b.ProjectDir, modfile.LoadOptions{AllowLocalExt: b.AllowLocalExt}); err == nil {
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
	if err := os.MkdirAll(b.WorkDir, 0o755); err != nil {
		return err
	}
	b.cleanLegacyWorkDir()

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

	if b.HasCustomMain {
		return b.ensureProjectWorkspace(userModErr == nil, userModName, extraDirectives, goVer)
	}

	if err := os.MkdirAll(b.AutoDir, 0o755); err != nil {
		return err
	}

	var goModBuf strings.Builder
	fmt.Fprintf(&goModBuf, "module __gox_internal__\n\ngo %s\n\n", goVer)
	fmt.Fprintf(&goModBuf, "require github.com/newoxanamerym/GoVex v0.0.0-00010101000000-000000000000\n")
	sdkTargetForGovex := "../_sdk"
	if !b.ForceEmbeddedSDK && localGoXRepoExists(goxRepoRoot) {
		fmt.Fprintf(&goModBuf, "replace github.com/newoxanamerym/GoVex => %q\n", filepath.ToSlash(goxRepoRoot))
		sdkTargetForGovex = goxRepoRoot
	} else {
		if err := b.extractEmbeddedSDK(); err != nil {
			return fmt.Errorf("extract embedded SDK: %w", err)
		}
		fmt.Fprintf(&goModBuf, "replace github.com/newoxanamerym/GoVex => ../_sdk\n")
	}
	if err := b.extractGovexModule(sdkTargetForGovex, goVer); err != nil {
		return fmt.Errorf("extract govex alias module: %w", err)
	}
	fmt.Fprintf(&goModBuf, "require govex v0.0.0-00010101000000-000000000000\n")
	fmt.Fprintf(&goModBuf, "replace govex => ../_govex\n")

	localMods := map[string]bool{
		"github.com/newoxanamerym/GoVex": true,
		"govex":                          true,
		"__gox_internal__":               true,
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
			if impPath == "govex/styles" || impPath == "github.com/newoxanamerym/GoVex" || strings.HasPrefix(impPath, "github.com/newoxanamerym/GoVex/") {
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
func (b *Builder) ensureProjectWorkspace(hasRootGoMod bool, userModName, extraDirectives, goVer string) error {
	if !hasRootGoMod || userModName == "github.com/newoxanamerym/GoVex" || strings.Contains(extraDirectives, "github.com/newoxanamerym/GoVex") {
		return nil
	}
	if !b.HasCustomMain && !b.projectGoImportsSDK() {
		return nil
	}
	if err := b.extractEmbeddedSDK(); err != nil {
		return fmt.Errorf("extract embedded SDK for go.work: %w", err)
	}
	if err := b.extractGovexModule("../_sdk", goVer); err != nil {
		return fmt.Errorf("extract govex alias module for go.work: %w", err)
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
	content := fmt.Sprintf("%s\ngo %s\n\nuse (\n\t.\n\t./.gox/_sdk\n\t./.gox/_govex\n)\n", managedGoWorkHeader, goVer)
	return writeIfChanged(workPath, []byte(content))
}

func (b *Builder) extractGovexModule(sdkTarget, goVer string) error {
	govexRoot := filepath.Join(b.WorkDir, "_govex")
	stylesDir := filepath.Join(govexRoot, "styles")
	if err := os.MkdirAll(stylesDir, 0o755); err != nil {
		return err
	}
	goMod := fmt.Sprintf("module govex\n\ngo %s\n\nrequire github.com/newoxanamerym/GoVex v0.0.0-00010101000000-000000000000\nreplace github.com/newoxanamerym/GoVex => %q\n", goVer, filepath.ToSlash(sdkTarget))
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

	mainPath := filepath.Join(b.AutoDir, "main.go")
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
		_ = os.RemoveAll(filepath.Join(b.AutoDir, "_static"))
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

	mainPath := filepath.Join(b.AutoDir, "main.go")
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
