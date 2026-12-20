package vex

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode"

	"github.com/newoxanamerym/GoVex/internal/modfile"
	"github.com/newoxanamerym/GoVex/internal/parser"
)

type scannedComp struct {
	Exported bool
	Params   []parser.Param
	File     string
	Line     int
}

type scannedRoute struct {
	Exported bool
	File     string
	Line     int
}

type scannedGoxModule struct {
	Name       string
	Effective  string
	Components map[string]scannedComp
	Routes     map[string]scannedRoute
}

// EffectiveModuleName resolves the Go package name for a GoX file.
// Files declaring `mod __route__` derive their package name from their matching _mod.gox alias
// (or parent directory name) so multiple modular routers never collide.
func EffectiveModuleName(srcPath, declaredMod string, mf *modfile.ModFile) string {
	if declaredMod != "__route__" {
		return declaredMod
	}
	if mf != nil && srcPath != "" {
		if absDir, err := filepath.Abs(filepath.Dir(srcPath)); err == nil {
			absFile, _ := filepath.Abs(srcPath)
			for _, entry := range mf.Entries {
				if entry.Alias == "root" {
					continue
				}
				target, err := mf.Resolve(entry.Alias)
				if err != nil {
					continue
				}
				if absTarget, err := filepath.Abs(target); err == nil {
					if absTarget == absDir || (absFile != "" && absTarget == absFile) {
						return sanitizeGoIdent(entry.Alias)
					}
				}
			}
		}
	}
	if srcPath != "" {
		base := filepath.Base(filepath.Dir(srcPath))
		if s := sanitizeGoIdent(base); s != "" {
			return s
		}
	}
	return "routes"
}

func sanitizeGoIdent(s string) string {
	var b strings.Builder
	for i, r := range s {
		if unicode.IsLetter(r) || r == '_' || (i > 0 && unicode.IsDigit(r)) {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), "_")
	if out == "" {
		return "mod"
	}
	if unicode.IsDigit(rune(out[0])) {
		return "m_" + out
	}
	return out
}

// detectImportCycle performs a DFS over GoX module imports starting from rootFile.
func (opts Options) detectImportCycle(rootFile *parser.File) []string {
	mf := opts.ModFile
	if mf == nil || len(rootFile.GoxImports) == 0 {
		return nil
	}
	// Cache alias -> list of imported aliases
	depsCache := make(map[string][]string)
	getDeps := func(alias string) []string {
		if deps, ok := depsCache[alias]; ok {
			return deps
		}
		target, err := mf.Resolve(alias)
		if err != nil {
			depsCache[alias] = nil
			return nil
		}
		if _, isPkg := loadPackageModFile(target); isPkg {
			// Encapsulated packages have their own scoped _mod.gox; their internal
			// aliases (e.g. "components") are distinct from the caller's aliases.
			depsCache[alias] = nil
			return nil
		}
		var deps []string
		seen := make(map[string]bool)
		addFromFile := func(fp string) {
			f, err := opts.parseFile(fp)
			if err != nil {
				return
			}
			for _, imp := range f.GoxImports {
				if imp.IsCSS {
					continue
				}
				a := strings.SplitN(imp.From, "/", 2)[0]
				if !seen[a] {
					seen[a] = true
					deps = append(deps, a)
				}
			}
		}
		if info, err := os.Stat(target); err == nil {
			if !info.IsDir() {
				addFromFile(target)
			} else if entries, err := os.ReadDir(target); err == nil {
				for _, e := range entries {
					if !e.IsDir() && strings.HasSuffix(e.Name(), ".gox") && !modfile.IsModFile(e.Name()) {
						addFromFile(filepath.Join(target, e.Name()))
					}
				}
			}
		}
		depsCache[alias] = deps
		return deps
	}

	startNode := rootFile.Module
	// Determine if rootFile corresponds to an alias (e.g. "root" or its module name)
	if _, ok := mf.Aliases[startNode]; !ok {
		if _, hasRoot := mf.Aliases["root"]; hasRoot {
			startNode = "root"
		}
	}

	visited := make(map[string]bool)
	inStack := map[string]bool{startNode: true}
	path := []string{startNode}

	var dfs func(node string) []string
	dfs = func(node string) []string {
		for _, next := range getDeps(node) {
			if inStack[next] {
				// Found cycle: slice from where `next` first appears
				for i, n := range path {
					if n == next {
						return append(append([]string{}, path[i:]...), next)
					}
				}
				return append(append([]string{}, path...), next)
			}
			if visited[next] {
				continue
			}
			inStack[next] = true
			path = append(path, next)
			if cyc := dfs(next); len(cyc) > 0 {
				return cyc
			}
			path = path[:len(path)-1]
			delete(inStack, next)
			visited[next] = true
		}
		return nil
	}

	for _, imp := range rootFile.GoxImports {
		if imp.IsCSS {
			continue
		}
		next := strings.SplitN(imp.From, "/", 2)[0]
		if next == startNode {
			return []string{startNode, next}
		}
		inStack[next] = true
		path = append(path, next)
		if cyc := dfs(next); len(cyc) > 0 {
			return cyc
		}
		path = path[:len(path)-1]
		delete(inStack, next)
		visited[next] = true
	}
	return nil
}

// scanGoxModules scans a directory (or single .gox file) and returns map[modName]*scannedGoxModule.
func (opts Options) scanGoxModules(targetPath string) map[string]*scannedGoxModule {
	if opts.Scans == nil {
		return opts.scanGoxModulesUncached(targetPath)
	}
	// A __route__ file can have different effective names under different aliases.
	key := struct {
		path string
		mf   *modfile.ModFile
	}{targetPath, opts.ModFile}
	scan, _ := opts.Scans.modules.LoadOrStore(key, sync.OnceValue(func() map[string]*scannedGoxModule {
		return opts.scanGoxModulesUncached(targetPath)
	}))
	return scan.(func() map[string]*scannedGoxModule)()
}

func (opts Options) scanGoxModulesUncached(targetPath string) map[string]*scannedGoxModule {
	result := make(map[string]*scannedGoxModule)
	addFile := func(filePath string) {
		f, err := opts.parseFile(filePath)
		if err != nil || f.Module == "" {
			return
		}
		effName := EffectiveModuleName(filePath, f.Module, opts.ModFile)
		mod := result[effName]
		if mod == nil {
			mod = &scannedGoxModule{
				Name:       f.Module,
				Effective:  effName,
				Components: make(map[string]scannedComp),
				Routes:     make(map[string]scannedRoute),
			}
			result[effName] = mod
		}
		for _, comp := range f.Components {
			mod.Components[comp.Name] = scannedComp{
				Exported: comp.Exported,
				Params:   comp.Params,
				File:     filePath,
				Line:     comp.Line,
			}
		}
		for _, rb := range f.Routes {
			if rb.Name == "" {
				continue
			}
			mod.Routes[rb.Name] = scannedRoute{
				Exported: rb.Exported,
				File:     filePath,
				Line:     rb.Line,
			}
		}
	}

	info, err := os.Stat(targetPath)
	if err != nil {
		return result
	}
	if !info.IsDir() {
		if strings.HasSuffix(targetPath, ".gox") && !modfile.IsModFile(filepath.Base(targetPath)) {
			addFile(targetPath)
		}
		return result
	}

	entries, err := os.ReadDir(targetPath)
	if err != nil {
		return result
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".gox") || modfile.IsModFile(e.Name()) {
			continue
		}
		addFile(filepath.Join(targetPath, e.Name()))
	}
	return result
}
