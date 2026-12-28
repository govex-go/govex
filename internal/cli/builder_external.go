package cli

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/govex-go/govex/internal/modfile"
	"github.com/govex-go/govex/internal/parser"
)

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

	type fileSymbolInfo struct {
		exports []string
		all     []string
	}
	visitedFiles := make(map[string]bool)
	visitedFullTargets := make(map[string]bool)
	dirEntriesCache := make(map[string][]string)
	fileSymbolsCache := make(map[string]fileSymbolInfo) // file -> exported & all component/route names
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

	getFileSymbols := func(filePath string) (fileSymbolInfo, *parser.File) {
		if info, ok := fileSymbolsCache[filePath]; ok {
			return info, nil
		}
		raw, err := os.ReadFile(filePath)
		if err != nil {
			fileSymbolsCache[filePath] = fileSymbolInfo{}
			return fileSymbolInfo{}, nil
		}
		astFile, err := parser.Parse(string(raw))
		if err != nil {
			fileSymbolsCache[filePath] = fileSymbolInfo{}
			return fileSymbolInfo{}, nil
		}
		var info fileSymbolInfo
		for _, comp := range astFile.Components {
			info.all = append(info.all, comp.Name)
			if comp.Exported {
				info.exports = append(info.exports, comp.Name)
			}
		}
		for _, rb := range astFile.Routes {
			info.all = append(info.all, rb.Name)
			if rb.Exported {
				info.exports = append(info.exports, rb.Name)
			}
		}
		fileSymbolsCache[filePath] = info
		return info, astFile
	}

	readDirGoxFiles := func(cleanTarget string) []string {
		if files, cached := dirEntriesCache[cleanTarget]; cached {
			return files
		}
		var files []string
		info, err := os.Stat(cleanTarget)
		if err != nil {
			dirEntriesCache[cleanTarget] = nil
			return nil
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
		return files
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

		files := readDirGoxFiles(cleanTarget)
		for _, f := range files {
			if visitedFiles[f] {
				continue
			}
			if len(wantedSymbols) == 0 {
				enqueueFile(f, mf, nil)
				continue
			}
			info, parsed := getFileSymbols(f)
			// Always keep helper files that declare no exported components/routes;
			// otherwise enqueue only if at least one exported symbol is requested.
			if len(info.exports) == 0 {
				enqueueFile(f, mf, parsed)
				continue
			}
			for _, sym := range info.exports {
				if wantedSymbols[sym] {
					enqueueFile(f, mf, parsed)
					break
				}
			}
		}
	}

	enqueueSameDirSiblings := func(dir string, mf *modfile.ModFile, wanted map[string]bool) {
		files := readDirGoxFiles(filepath.Clean(dir))
		for _, f := range files {
			if visitedFiles[f] {
				continue
			}
			info, parsed := getFileSymbols(f)
			if len(info.all) == 0 {
				enqueueFile(f, mf, parsed)
				continue
			}
			for _, sym := range info.all {
				if wanted[sym] {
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

		if !cur.isApp {
			if needed := collectUnresolvedComponentTags(astFile); len(needed) > 0 {
				enqueueSameDirSiblings(filepath.Dir(cur.path), cur.modFile, needed)
			}
		}
	}

	sort.Slice(out, func(i, j int) bool {
		return out[i].path < out[j].path
	})
	return out
}

func collectUnresolvedComponentTags(f *parser.File) map[string]bool {
	if f == nil {
		return nil
	}
	known := make(map[string]bool)
	for _, comp := range f.Components {
		known[comp.Name] = true
	}
	for _, rb := range f.Routes {
		known[rb.Name] = true
	}
	for _, imp := range f.GoxImports {
		if imp.IsCSS || imp.IsExport || !imp.IsNamed {
			continue
		}
		for _, it := range imp.Items {
			if it.Alias != "" {
				known[it.Alias] = true
			} else {
				known[it.Name] = true
			}
		}
	}

	var needed map[string]bool
	addNeeded := func(name string) {
		if name == "" || strings.Contains(name, ".") || known[name] {
			return
		}
		if c := name[0]; c < 'A' || c > 'Z' {
			return
		}
		if needed == nil {
			needed = make(map[string]bool)
		}
		needed[name] = true
	}

	var walkNode func(n parser.Node)
	walkNode = func(n parser.Node) {
		switch x := n.(type) {
		case *parser.ElementNode:
			if x == nil {
				return
			}
			if x.IsComponent {
				addNeeded(x.Tag)
			}
			for _, ch := range x.Children {
				walkNode(ch)
			}
		case *parser.GoBlockNode:
			if x == nil {
				return
			}
			for _, seg := range x.Segments {
				if seg.Element != nil {
					walkNode(seg.Element)
				}
			}
		}
	}

	for _, comp := range f.Components {
		walkNode(comp.View)
		for _, er := range comp.EarlyReturns {
			walkNode(er.View)
		}
	}

	var walkRoutes func(entries []parser.RouteEntry)
	walkRoutes = func(entries []parser.RouteEntry) {
		for _, e := range entries {
			if e.Kind != parser.RouteRedirect && e.Kind != parser.RouteGroup {
				addNeeded(e.Target)
			}
			for _, lay := range e.Layouts {
				addNeeded(lay)
			}
			walkRoutes(e.Children)
		}
	}
	for _, rb := range f.Routes {
		walkRoutes(rb.Entries)
	}
	return needed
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
