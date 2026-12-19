package lsp

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/newoxanamerym/GoVex/internal/modfile"
	"github.com/newoxanamerym/GoVex/internal/parser"
)

func (s *Server) hover(uri string, line, char int) any {
	text, ok := s.docs[uri]
	if !ok {
		return nil
	}
	if h := s.goxSymbolHover(uri, text, line, char); h != nil {
		return h
	}
	client, shadowURI, doc := s.syncShadow(uri, text)
	if client == nil {
		return nil
	}
	shadowCol := doc.shadowColumn(line, char)
	res, err := client.Hover(shadowURI, line, shadowCol)
	if err != nil {
		return nil
	}
	return res
}

func (s *Server) definition(uri string, line, char int) any {
	text, ok := s.docs[uri]
	if !ok {
		return nil
	}
	if loc := s.goxRouterDefinition(uri, text, line, char); loc != nil {
		return loc
	}
	if loc := s.goxComponentDefinition(uri, text, line, char); loc != nil {
		return loc
	}
	client, shadowURI, doc := s.syncShadow(uri, text)
	if client == nil {
		return nil
	}
	shadowCol := doc.shadowColumn(line, char)
	res, err := client.Definition(shadowURI, line, shadowCol)
	if err != nil {
		return nil
	}
	return res
}

func (s *Server) goxSymbolHover(uri, text string, line, char int) any {
	filePath := uriToPath(uri)
	mf := findModFileUp(filepath.Dir(filePath))
	lines := strings.Split(text, "\n")
	if line < 0 || line >= len(lines) {
		return nil
	}
	rawLine := lines[line]
	curLine := strings.TrimSpace(rawLine)
	if routerAlias := detectRouterImportAlias(text); routerAlias != "" {
		word := wordAt(rawLine, char)
		if word == "Outlet" && strings.Contains(rawLine, routerAlias+".Outlet") {
			return map[string]any{
				"contents": map[string]any{
					"kind":  "markdown",
					"value": "```go\nfunc router.NewOutlet(ctx *runtime.Context) runtime.Component\n```\nRenders the next nested sub-layout or active leaf page component in the layout chain (`pkg/router/components.go`).",
				},
			}
		}
		if word == "Link" && strings.Contains(rawLine, routerAlias+".Link") {
			return map[string]any{
				"contents": map[string]any{
					"kind":  "markdown",
					"value": "```go\nfunc router.NewLink(ctx *runtime.Context, props router.LinkProps, children func(io.Writer) error) runtime.Component\n```\nSPA navigation `<a>` element using History API + WebSocket (`pkg/router/components.go`).\n\nProps: `to`, `class`, `activeClass`, `style`, `activeStyle`, `replace`, `target`, `noFocus`, `exact`.",
				},
			}
		}
	}
	if mf != nil {
		if h := importedComponentHover(mf, text, lines, line, char); h != nil {
			return h
		}
	}
	if !strings.HasPrefix(curLine, `from "`) {
		if h := goxBindingHover(text, line, char); h != nil {
			return h
		}
		return nil
	}
	parts := strings.SplitN(curLine, `"`, 3)
	if len(parts) < 2 {
		return nil
	}
	alias := parts[1]
	if mf == nil {
		return map[string]any{
			"contents": map[string]any{
				"kind":  "markdown",
				"value": fmt.Sprintf("**GoX Import** `%s`\n\n⚠ No `_mod.gox` found in project.", alias),
			},
		}
	}
	resolved, err := mf.Resolve(alias)
	if err != nil {
		return map[string]any{
			"contents": map[string]any{
				"kind":  "markdown",
				"value": fmt.Sprintf("**GoX Import** `%s`\n\n❌ Unknown alias (available: `%s`)", alias, strings.Join(mf.AliasNames(), "`, `")),
			},
		}
	}
	items := exportedComponentsInDir(resolved)
	var names []string
	const maxExports = 12
	for _, it := range items[:min(len(items), maxExports)] {
		names = append(names, "`"+it.Label+"`")
	}
	if len(items) > maxExports {
		names = append(names, fmt.Sprintf("… and %d more", len(items)-maxExports))
	}
	cssFiles := cssFilesInDir(resolved)
	var cssNames []string
	for _, f := range cssFiles {
		cssNames = append(cssNames, "`"+f+"`")
	}
	var details []string
	if len(names) > 0 {
		details = append(details, "Exports: "+strings.Join(names, ", "))
	}
	if len(cssNames) > 0 {
		details = append(details, "Stylesheets: "+strings.Join(cssNames, ", "))
	}
	body := fmt.Sprintf("**GoX Module** `%s` → `%s`", alias, resolved)
	if len(details) > 0 {
		body += "\n\n" + strings.Join(details, "\n\n")
	}
	return map[string]any{
		"contents": map[string]any{
			"kind":  "markdown",
			"value": body,
		},
	}
}

func (s *Server) goxComponentDefinition(uri, text string, line, char int) any {
	filePath := uriToPath(uri)
	mf := findModFileUp(filepath.Dir(filePath))
	if mf == nil {
		return nil
	}
	lines := strings.Split(text, "\n")
	if line < 0 || line >= len(lines) {
		return nil
	}
	rawLine := lines[line]
	word := wordAt(rawLine, char)
	qualifier, _ := qualifiedWordAt(rawLine, char)
	if word == "" {
		return nil
	}

	quoted := quotedStringAt(rawLine, char)
	for _, imp := range navigationImports(text) {
		targetDir, err := mf.Resolve(imp.From)
		if err != nil {
			continue
		}
		if imp.IsCSS && imp.Line-1 == line {
			for _, f := range imp.Files {
				if f == quoted || (len(imp.Files) == 1 && quoted != imp.From) {
					if fullPath, ok := resolveCSSPathInTarget(targetDir, f); ok {
						return map[string]any{
							"uri": pathToFileURI(fullPath),
							"range": lspRange{
								Start: lspPosition{Line: 0, Character: 0},
								End:   lspPosition{Line: 0, Character: 0},
							},
						}
					}
				}
			}
			continue
		}

		// Clicking the module part of `from "module" use { ... }` jumps to the
		// first imported symbol (or the module's first exported declaration).
		if !imp.IsCSS && quoted == imp.From && imp.Line-1 == line {
			for _, item := range imp.Items {
				if loc := findComponentDeclInPath(targetDir, item.Name); loc != nil {
					return loc
				}
			}
			if loc := findFirstDeclInPath(targetDir); loc != nil {
				return loc
			}
			continue
		}

		for _, item := range imp.Items {
			localName := item.Name
			if item.Alias != "" {
				localName = item.Alias
			}
			if word == localName || word == item.Name || (word == imp.From && !imp.IsNamed) {
				if loc := findComponentDeclInPath(targetDir, item.Name); loc != nil {
					return loc
				}
			}
		}

		// Namespace imports (`from "ui" use ui`) expose `ui.Symbol` references.
		if !imp.IsNamed && !imp.IsCSS && len(imp.Items) > 0 {
			ns := imp.Items[0].Name
			if qualifier == ns || word == ns {
				if qualifier != "" {
					if loc := findComponentDeclInPath(targetDir, word); loc != nil {
						return loc
					}
				}
				if loc := findFirstDeclInPath(targetDir); loc != nil {
					return loc
				}
			}
		}
	}
	return nil
}

func (s *Server) goxRouterDefinition(uri, text string, line, char int) any {
	lines := strings.Split(text, "\n")
	if line < 0 || line >= len(lines) {
		return nil
	}
	rawLine := lines[line]
	word := wordAt(rawLine, char)
	if word == "" && quotedStringAt(rawLine, char) == "" {
		return nil
	}

	routerAlias := detectRouterImportAlias(text)
	if routerAlias == "" {
		return nil
	}

	var relFile, declMatch string
	switch word {
	case "Outlet", "NewOutlet":
		if strings.Contains(rawLine, routerAlias+".") {
			relFile, declMatch = "pkg/router/components.go", "func NewOutlet("
		}
	case "Link", "NewLink":
		if strings.Contains(rawLine, routerAlias+".") {
			relFile, declMatch = "pkg/router/components.go", "func NewLink("
		}
	case "LinkProps":
		relFile, declMatch = "pkg/router/components.go", "type LinkProps struct"
	case "Nav":
		relFile, declMatch = "pkg/router/nav.go", "type Nav struct"
	case "Tree", "NewTree":
		relFile, declMatch = "pkg/router/radix.go", "type Tree struct"
	case routerAlias:
		switch {
		case strings.Contains(rawLine, routerAlias+".Outlet"):
			relFile, declMatch = "pkg/router/components.go", "func NewOutlet("
		case strings.Contains(rawLine, routerAlias+".Link"):
			relFile, declMatch = "pkg/router/components.go", "func NewLink("
		case strings.Contains(rawLine, routerAlias+".Nav"):
			relFile, declMatch = "pkg/router/nav.go", "type Nav struct"
		case strings.Contains(rawLine, routerAlias+".Tree"), strings.Contains(rawLine, routerAlias+".NewTree"):
			relFile, declMatch = "pkg/router/radix.go", "type Tree struct"
		default:
			relFile, declMatch = "pkg/router/components.go", "package router"
		}
	default:
		if q := quotedStringAt(rawLine, char); q == "govex/router" || q == "govex/pkg/router" || q == "gox/router" {
			relFile, declMatch = "pkg/router/components.go", "package router"
		}
	}
	if relFile == "" {
		return nil
	}

	fullPath := resolveSDKSourceFile(uriToPath(uri), relFile)
	if fullPath == "" {
		return nil
	}
	declLine := findLinePrefixInFile(fullPath, declMatch)
	return map[string]any{
		"uri": pathToFileURI(fullPath),
		"range": lspRange{
			Start: lspPosition{Line: declLine, Character: 0},
			End:   lspPosition{Line: declLine, Character: len(declMatch)},
		},
	}
}

func resolveSDKSourceFile(docPath, relFile string) string {
	dir := filepath.Dir(docPath)
	for dir != "" {
		cand := filepath.Join(dir, filepath.FromSlash(relFile))
		if _, err := os.Stat(cand); err == nil {
			return cand
		}
		sdkCand := filepath.Join(dir, ".gox", "_sdk", filepath.FromSlash(relFile))
		if _, err := os.Stat(sdkCand); err == nil {
			return sdkCand
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	if _, file, _, ok := runtime.Caller(0); ok {
		cand := filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", filepath.FromSlash(relFile)))
		if _, err := os.Stat(cand); err == nil {
			return cand
		}
	}
	return ""
}

func findLinePrefixInFile(path, needle string) int {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	for i, line := range strings.Split(string(data), "\n") {
		if strings.Contains(line, needle) {
			return i
		}
	}
	return 0
}

func importedComponentHover(mf *modfile.ModFile, text string, lines []string, line, char int) any {
	raw := lines[line]
	qualifier, word := qualifiedWordAt(raw, char)
	if word == "" || quotedStringAt(raw, char) != "" {
		return nil
	}

	// Look up the name of a JSX tag, not its attributes or an unrelated Go identifier.
	start := char
	for start > 0 && isWordByte(raw[start-1]) {
		start--
	}
	if qualifier != "" {
		start -= len(qualifier) + 1
	}
	prefix := strings.TrimSuffix(raw[:start], "/")
	tag := strings.HasSuffix(prefix, "<")
	// For a multi-line use list, match only the import that opened the group.
	header := line
	if !tag && !strings.HasPrefix(strings.TrimSpace(raw), `from "`) {
		for header > 0 {
			header--
			if strings.ContainsAny(lines[header], "{}") {
				break
			}
		}
		if !strings.HasPrefix(strings.TrimSpace(lines[header]), `from "`) ||
			!strings.Contains(lines[header], "{") || strings.Contains(lines[header], "}") {
			return nil
		}
	}
	for _, imp := range navigationImports(text) {
		if imp.IsCSS || (!tag && imp.Line != header+1) {
			continue
		}
		for _, item := range imp.Items {
			local := item.Name
			if item.Alias != "" {
				local = item.Alias
			}
			name := item.Name
			if tag && qualifier != "" {
				if imp.IsNamed || qualifier != local {
					continue
				}
				name = word
			} else if word != local && (tag || word != item.Name) {
				continue
			}
			dir, err := mf.Resolve(imp.From)
			if err != nil {
				return nil
			}
			decl := lookupComponentDecl(dir, name)
			if decl == nil || decl.component == nil {
				return nil
			}
			return hoverMarkdown(decl.markdown())
		}
	}
	return nil
}

func (d *componentDecl) markdown() string {
	c := d.component
	var params []string
	for _, p := range c.Params {
		param := p.Name + " " + p.Type
		if p.Default != "" {
			param += " = " + p.Default
		}
		params = append(params, param)
	}
	body := fmt.Sprintf("```gox\ncomponent %s(%s)\n```", c.Name, strings.Join(params, ", "))
	lines := strings.Split(d.source, "\n")
	end := c.Line - 1
	start := end
	for start > 0 && strings.HasPrefix(strings.TrimSpace(lines[start-1]), "//") {
		start--
	}
	if start < end {
		for i := start; i < end; i++ {
			lines[i] = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(lines[i]), "//"))
		}
		body += "\n\n" + strings.Join(lines[start:end], "\n")
	}
	return body
}

func navigationImports(text string) []parser.GoxImport {
	if f, err := parser.Parse(text); err == nil {
		return f.GoxImports
	}
	return scanGoxImportsFallback(text)
}

func scanGoxImportsFallback(text string) []parser.GoxImport {
	var imps []parser.GoxImport
	for i, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, `from "`) {
			continue
		}
		parts := strings.SplitN(trimmed, `"`, 3)
		if len(parts) < 3 {
			continue
		}
		from := parts[1]
		after := parts[2]
		open := strings.IndexByte(after, '{')
		closeIdx := strings.IndexByte(after, '}')
		if open != -1 && closeIdx > open {
			var items []parser.ImportItem
			for _, seg := range strings.Split(after[open+1:closeIdx], ",") {
				fields := strings.Fields(seg)
				if len(fields) == 0 {
					continue
				}
				it := parser.ImportItem{Name: fields[0]}
				if len(fields) >= 3 && fields[1] == "as" {
					it.Alias = fields[2]
				}
				items = append(items, it)
			}
			imps = append(imps, parser.GoxImport{From: from, IsNamed: true, Items: items, Line: i + 1})
		}
	}
	return imps
}

func quotedStringAt(line string, col int) string {
	for i := 0; i < len(line); i++ {
		if line[i] != '"' {
			continue
		}
		end := strings.IndexByte(line[i+1:], '"')
		if end == -1 {
			break
		}
		closeIdx := i + 1 + end
		if col >= i && col <= closeIdx {
			return line[i+1 : closeIdx]
		}
		i = closeIdx
	}
	return ""
}

func resolveCSSPathInTarget(targetPath, fileName string) (string, bool) {
	if strings.Contains(fileName, "..") || !strings.HasSuffix(strings.ToLower(fileName), ".css") {
		return "", false
	}
	info, err := os.Stat(targetPath)
	if err != nil {
		return "", false
	}
	if !info.IsDir() {
		if filepath.Base(targetPath) == fileName {
			return targetPath, true
		}
		return "", false
	}
	full := filepath.Join(targetPath, filepath.FromSlash(fileName))
	if fi, err := os.Stat(full); err == nil && !fi.IsDir() {
		return full, true
	}
	return "", false
}

// Keep the parsed component and its source alongside the definition so a
// hover can follow the same package re-exports without parsing the file twice.
type componentDecl struct {
	location  map[string]any
	component *parser.Component
	source    string
}

func findComponentDeclInPath(target, compName string) map[string]any {
	if decl := lookupComponentDecl(target, compName); decl != nil {
		return decl.location
	}
	return nil
}

func lookupComponentDecl(target, compName string) *componentDecl {
	if pkgMF, ok := loadPackageMod(target); ok {
		return findComponentDeclInPackage(pkgMF, compName)
	}
	info, err := os.Stat(target)
	if err != nil {
		return nil
	}
	if !info.IsDir() {
		if !strings.HasSuffix(strings.ToLower(target), ".gox") || modfile.IsModFile(filepath.Base(target)) {
			return nil
		}
		return findComponentDeclInFile(target, compName)
	}
	entries, err := os.ReadDir(target)
	if err != nil {
		return nil
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".gox") || modfile.IsModFile(e.Name()) {
			continue
		}
		if loc := findComponentDeclInFile(filepath.Join(target, e.Name()), compName); loc != nil {
			return loc
		}
	}
	return nil
}

func findComponentDeclInPackage(pkgMF *modfile.ModFile, compName string) *componentDecl {
	entryPath := pkgMF.EntryPath()
	if loc := findComponentDeclInFile(entryPath, compName); loc != nil {
		return loc
	}
	data, err := os.ReadFile(entryPath)
	if err != nil {
		return nil
	}
	entryAST, err := parser.Parse(string(data))
	if err != nil {
		return nil
	}
	for _, imp := range entryAST.GoxImports {
		if !imp.IsExport || imp.IsCSS {
			continue
		}
		targetDir, rErr := pkgMF.Resolve(imp.From)
		if rErr != nil {
			continue
		}
		if imp.IsWildcard {
			if loc := lookupComponentDecl(targetDir, compName); loc != nil {
				return loc
			}
			continue
		}
		for _, item := range imp.Items {
			exposed := item.Name
			if item.Alias != "" {
				exposed = item.Alias
			}
			if exposed == compName {
				if loc := lookupComponentDecl(targetDir, item.Name); loc != nil {
					return loc
				}
			}
		}
	}
	return nil
}

func findComponentDeclInFile(fp, compName string) *componentDecl {
	data, err := os.ReadFile(fp)
	if err != nil {
		return nil
	}
	source := string(data)
	f, err := parser.Parse(source)
	if err != nil {
		return nil
	}
	for _, c := range f.Components {
		if c.Name == compName {
			return &componentDecl{location: declLocation(fp, c.Line, c.Name), component: c, source: source}
		}
	}
	for _, rb := range f.Routes {
		if rb.Name == compName {
			return &componentDecl{location: declLocation(fp, rb.Line, rb.Name)}
		}
	}
	return nil
}

func findFirstDeclInPath(target string) map[string]any {
	info, err := os.Stat(target)
	if err != nil {
		return nil
	}
	if !info.IsDir() {
		if !strings.HasSuffix(strings.ToLower(target), ".gox") || modfile.IsModFile(filepath.Base(target)) {
			return nil
		}
		return findFirstDeclInFile(target)
	}
	entries, err := os.ReadDir(target)
	if err != nil {
		return nil
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".gox") || modfile.IsModFile(e.Name()) {
			continue
		}
		if loc := findFirstDeclInFile(filepath.Join(target, e.Name())); loc != nil {
			return loc
		}
	}
	return nil
}

func findFirstDeclInFile(fp string) map[string]any {
	data, err := os.ReadFile(fp)
	if err != nil {
		return nil
	}
	f, err := parser.Parse(string(data))
	if err != nil {
		return nil
	}
	for _, c := range f.Components {
		if c.Exported {
			return declLocation(fp, c.Line, c.Name)
		}
	}
	for _, rb := range f.Routes {
		if rb.Exported && rb.Name != "" {
			return declLocation(fp, rb.Line, rb.Name)
		}
	}
	return nil
}

func declLocation(fp string, line int, name string) map[string]any {
	ln := line - 1
	if ln < 0 {
		ln = 0
	}
	return map[string]any{
		"uri": pathToFileURI(fp),
		"range": lspRange{
			Start: lspPosition{Line: ln, Character: 0},
			End:   lspPosition{Line: ln, Character: len(name)},
		},
	}
}

type bindingDecl struct {
	Name string
	Kind string
	Type string
	Line int
}

func goxBindingHover(text string, line, char int) any {
	lines := strings.Split(text, "\n")
	if line < 0 || line >= len(lines) {
		return nil
	}
	rawLine := lines[line]
	word := wordAt(rawLine, char)
	if word == "" {
		return nil
	}
	bindings := collectBindings(text)

	// Hovering `name.Data`, `name.Ctrl`, or `name.Actions` on a flow binding.
	qualifier, _ := qualifiedWordAt(rawLine, char)
	if qualifier != "" && (word == "Data" || word == "Ctrl" || word == "Actions") {
		if b := nearestBinding(bindings, qualifier, line); b != nil && strings.HasSuffix(b.Kind, "flow") {
			return hoverMarkdown(bindingMemberMarkdown(*b, word))
		}
	}

	if b := nearestBinding(bindings, word, line); b != nil {
		return hoverMarkdown(bindingMarkdown(*b))
	}

	// Hovering the `state`, `derived`, `flow`, or `derived flow` keyword itself.
	if word == "state" || word == "derived" || word == "flow" {
		for _, b := range bindings {
			if b.Line-1 == line {
				return hoverMarkdown(bindingMarkdown(b))
			}
		}
	}
	return nil
}

func collectBindings(text string) []bindingDecl {
	var bindings []bindingDecl
	if f, err := parser.Parse(text); err == nil {
		for _, c := range f.Components {
			for _, st := range c.States {
				bindings = append(bindings, bindingDecl{Name: st.Name, Kind: "state", Type: st.Type, Line: st.Line})
			}
			for _, d := range c.Derived {
				bindings = append(bindings, bindingDecl{Name: d.Name, Kind: "derived", Type: d.Type, Line: d.Line})
			}
			for _, fl := range c.Flows {
				kind := "flow"
				if fl.Derived {
					kind = "derived flow"
				}
				bindings = append(bindings, bindingDecl{Name: fl.Name, Kind: kind, Line: fl.Line})
			}
		}
		return bindings
	}
	for i, line := range strings.Split(text, "\n") {
		t := strings.TrimSpace(line)
		switch {
		case reDerivedFlow.MatchString(t):
			m := reDerivedFlow.FindStringSubmatch(t)
			bindings = append(bindings, bindingDecl{Name: m[3], Kind: "derived flow", Line: i + 1})
		case reFlowDecl.MatchString(t):
			m := reFlowDecl.FindStringSubmatch(t)
			bindings = append(bindings, bindingDecl{Name: m[3], Kind: "flow", Line: i + 1})
		case reStateTyped.MatchString(t):
			m := reStateTyped.FindStringSubmatch(t)
			bindings = append(bindings, bindingDecl{Name: m[3], Kind: "state", Type: strings.TrimSpace(m[4]), Line: i + 1})
		case reStateInferred.MatchString(t):
			m := reStateInferred.FindStringSubmatch(t)
			bindings = append(bindings, bindingDecl{Name: m[3], Kind: "state", Line: i + 1})
		case reDerivedTyped.MatchString(t):
			m := reDerivedTyped.FindStringSubmatch(t)
			bindings = append(bindings, bindingDecl{Name: m[3], Kind: "derived", Type: strings.TrimSpace(m[4]), Line: i + 1})
		case reDerivedInferred.MatchString(t):
			m := reDerivedInferred.FindStringSubmatch(t)
			bindings = append(bindings, bindingDecl{Name: m[3], Kind: "derived", Line: i + 1})
		}
	}
	return bindings
}

func nearestBinding(bindings []bindingDecl, name string, line int) *bindingDecl {
	var best *bindingDecl
	for i := range bindings {
		b := &bindings[i]
		if b.Name != name {
			continue
		}
		if best == nil {
			best = b
			continue
		}
		bestBefore := best.Line-1 <= line
		curBefore := b.Line-1 <= line
		if curBefore && !bestBefore {
			best = b
		} else if curBefore == bestBefore && b.Line > best.Line && curBefore {
			best = b
		} else if !curBefore && !bestBefore && b.Line < best.Line {
			best = b
		}
	}
	return best
}

func bindingMarkdown(b bindingDecl) string {
	switch b.Kind {
	case "flow":
		return fmt.Sprintf("**GoX flow** `%s`\n\nSubscribes the component to a `*flow.Flow` (or `*flow.ActionFlow`); `Sync()` runs automatically at the start of every render.\n\n- `%s.Data`: current state snapshot\n- `%s.Ctrl`: `flow.Controller[T]` (`Get`, `Set`, `Mutate`, `Reset`, `Batch`, `Undo`, `Redo`)\n- `%s.Actions`: custom actions when bound to an `ActionFlow`", b.Name, b.Name, b.Name, b.Name)
	case "derived flow":
		return fmt.Sprintf("**GoX derived flow** `%s`\n\nBinds a read-only `*flow.DerivedFlow[R]` that is recomputed automatically on every render.\n\n- `%s.Data`: current derived value\n- `Data` is read-only here; `Ctrl` and `Actions` are not available", b.Name, b.Name)
	case "derived":
		title := fmt.Sprintf("**GoX derived** `%s`", b.Name)
		if b.Type != "" {
			title += " `" + b.Type + "`"
		}
		return title + fmt.Sprintf("\n\nValue recomputed before each render. Use `%s` directly in Go and `{%s}` in views.\n\n`Data` / `Ctrl` / `Actions` namespaces are not used for `derived` bindings.", b.Name, b.Name)
	default:
		title := fmt.Sprintf("**GoX state** `%s`", b.Name)
		if b.Type != "" {
			title += " `" + b.Type + "`"
		}
		return title + fmt.Sprintf("\n\nReactive component-local state. Use `%s` directly in Go and `{%s}` in views.\n\n`Data` / `Ctrl` / `Actions` namespaces are not used for `state` bindings.", b.Name, b.Name)
	}
}

func bindingMemberMarkdown(b bindingDecl, member string) string {
	switch member {
	case "Data":
		return fmt.Sprintf("**GoX flow data** `%s.Data`\n\nCurrent value of the `%s` flow binding, refreshed by `Sync()` at the start of every render.", b.Name, b.Name)
	case "Ctrl":
		return fmt.Sprintf("**GoX flow controller** `%s.Ctrl`\n\n`flow.Controller[T]` with `Get`, `Set`, `Mutate`, `Reset`, `Batch`, `Undo`, and `Redo`.", b.Name)
	default:
		return fmt.Sprintf("**GoX flow actions** `%s.Actions`\n\nCustom business actions exposed by an `ActionFlow` binding. `Data` holds state and `Ctrl` holds built-in mutations.", b.Name)
	}
}

func hoverMarkdown(value string) any {
	return map[string]any{
		"contents": map[string]any{
			"kind":  "markdown",
			"value": value,
		},
	}
}

func isWordByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}

// qualifiedWordAt returns the identifier before a dot and the word under the
// cursor, e.g. ("ui", "Card") for `ui.Card`.
func qualifiedWordAt(line string, col int) (string, string) {
	word := wordAt(line, col)
	if word == "" {
		return "", ""
	}
	start := col
	if start >= len(line) || !isWordByte(line[start]) {
		if start > 0 && isWordByte(line[start-1]) {
			start--
		} else {
			return "", word
		}
	}
	for start > 0 && isWordByte(line[start-1]) {
		start--
	}
	if start < 2 || line[start-1] != '.' {
		return "", word
	}
	end := start - 1
	begin := end
	for begin > 0 && isWordByte(line[begin-1]) {
		begin--
	}
	if begin == end {
		return "", word
	}
	return line[begin:end], word
}

func wordAt(line string, col int) string {
	if col < 0 || col > len(line) || len(line) == 0 {
		return ""
	}
	isW := func(b byte) bool {
		return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
	}
	idx := col
	if idx == len(line) || !isW(line[idx]) {
		if idx > 0 && isW(line[idx-1]) {
			idx--
		} else {
			return ""
		}
	}
	start := idx
	for start > 0 && isW(line[start-1]) {
		start--
	}
	end := idx + 1
	for end < len(line) && isW(line[end]) {
		end++
	}
	return line[start:end]
}
