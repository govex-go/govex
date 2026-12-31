package lsp

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/govex-go/govex/internal/modfile"
	"github.com/govex-go/govex/internal/parser"
	"github.com/govex-go/govex/internal/vex"
)

func (s *Server) complete(uri string, line, char int) []completionItem {
	text := s.docs[uri]
	filePath := uriToPath(uri)
	mf := findModFileUp(filepath.Dir(filePath))

	lines := strings.Split(text, "\n")
	curLine := ""
	if line >= 0 && line < len(lines) {
		curLine = lines[line]
		if char >= 0 && char <= len(curLine) {
			curLine = curLine[:char]
		}
	}
	trimmed := strings.TrimSpace(curLine)

	// 1-2. Strictly scope `from ... use/export ...` lines to `_mod.gox` (never fall through to Go/GoX snippets)
	if strings.HasPrefix(trimmed, "from ") || trimmed == "from" {
		if mf == nil {
			return nil
		}
		// Inside `from "<cursor>` -> suggest _mod.gox aliases
		if strings.HasPrefix(trimmed, `from "`) && strings.Count(trimmed, `"`) == 1 {
			var items []completionItem
			for _, alias := range mf.AliasNames() {
				items = append(items, completionItem{
					Label:  alias,
					Kind:   9,
					Detail: "GoX alias -> " + mf.Aliases[alias],
				})
			}
			return items
		}
		// Inside `from "<alias>" use/export ...` -> resolve targetDir from _mod.gox
		if strings.HasPrefix(trimmed, `from "`) && strings.Count(trimmed, `"`) >= 2 {
			parts := strings.SplitN(trimmed, `"`, 3)
			if len(parts) < 3 {
				return nil
			}
			targetDir, err := mf.Resolve(parts[1])
			if err != nil {
				return nil
			}
			afterAlias := strings.TrimSpace(parts[2])
			action := ""
			afterAction := ""
			for _, candidate := range []string{"use", "export"} {
				if !strings.HasPrefix(afterAlias, candidate) {
					continue
				}
				remainder := afterAlias[len(candidate):]
				if len(remainder) > 0 && isIdentChar(remainder[0]) {
					continue
				}
				action = candidate
				afterAction = strings.TrimSpace(remainder)
				break
			}
			if action != "" {
				if strings.Contains(afterAction, "{") {
					if block, ok := findEnclosingFromBlock(text, lines, line, char); ok {
						return fromBlockItems(text, lines, block, mf)
					}
					if comps := exportedComponentsInDir(targetDir); len(comps) > 0 {
						return comps
					}
					var cssItems []completionItem
					for _, f := range cssFilesInDir(targetDir) {
						cssItems = append(cssItems, completionItem{
							Label:  fmt.Sprintf("%q", f),
							Kind:   17,
							Detail: "CSS stylesheet",
						})
					}
					return cssItems
				}
				if strings.Count(afterAction, `"`)%2 == 1 {
					var cssItems []completionItem
					for _, f := range cssFilesInDir(targetDir) {
						cssItems = append(cssItems, completionItem{
							Label:  f,
							Kind:   17,
							Detail: "CSS stylesheet",
						})
					}
					return cssItems
				}
				if action == "use" {
					items, hasExports := moduleChoicesInDir(targetDir)
					if hasExports {
						items = append(items, completionItem{
							Label:            "{ ... }",
							Kind:             15,
							Detail:           "Import specific exported components",
							InsertText:       "{ $0 }",
							InsertTextFormat: 2,
						})
					}
					for _, f := range cssFilesInDir(targetDir) {
						items = append(items, completionItem{
							Label:  fmt.Sprintf("%q", f),
							Kind:   17,
							Detail: "Import CSS stylesheet",
						})
					}
					return items
				}
				return []completionItem{
					{Label: "*", Kind: 15, Detail: "Re-export all exported components", InsertText: "*"},
					{Label: "{ ... }", Kind: 15, Detail: "Re-export specific exported components", InsertText: "{ $0 }", InsertTextFormat: 2},
				}
			}
			// After `from "ui" ` before `use`/`export`
			if !strings.Contains(afterAlias, "use") && !strings.Contains(afterAlias, "export") {
				return []completionItem{
					{Label: "use", Kind: 14, Detail: "Import components or module from GoX alias"},
				}
			}
			return nil
		}
		return nil
	}

	// 2b. Interior lines of multiline `from "<alias>" use/export { ... }` blocks.
	if block, ok := findEnclosingFromBlock(text, lines, line, char); ok {
		if mf == nil {
			return nil
		}
		return fromBlockItems(text, lines, block, mf)
	}

	// 3. Directives `@...`
	if !insideOpenGoDirective(curLine) && (strings.HasSuffix(trimmed, "@") || (strings.Contains(trimmed, "@") && !strings.Contains(trimmed, "@js") && !strings.Contains(trimmed, "@style"))) {
		return []completionItem{
			{Label: "@go(...)", Kind: 15, Detail: "Embed native Go block in HTML", InsertText: "go(\n\t$0\n)", InsertTextFormat: 2},
			{Label: "@js(...)", Kind: 15, Detail: "Run browser JS (fire-and-forget)", InsertText: "js($0)", InsertTextFormat: 2},
			{Label: "@js[string](...)", Kind: 15, Detail: "Run browser JS with typed return value", InsertText: "js[${1:string}]($0)", InsertTextFormat: 2},
			{Label: "@style(...)", Kind: 15, Detail: "Embedded CSS block", InsertText: "style(\n\t$0\n)", InsertTextFormat: 2},
		}
	}

	// 3b. Inside `app { ... }` manifest block
	if inApp, inHead := appBlockContext(lines, line, curLine); inApp && !inHead {
		return []completionItem{
			{Label: "lang", Kind: 10, Detail: "HTML document lang attribute", InsertText: `lang = "${1:en}"`, InsertTextFormat: 2},
			{Label: "title", Kind: 10, Detail: "Default document <title>", InsertText: `title = "${1:GoVex App}"`, InsertTextFormat: 2},
			{Label: "titleTemplate", Kind: 10, Detail: "Title format template (e.g. \"%s | Studio\")", InsertText: `titleTemplate = "%s | ${1:Studio}"`, InsertTextFormat: 2},
			{Label: "src", Kind: 10, Detail: "Source folder for .gox files", InsertText: `src = "${1:./core}"`, InsertTextFormat: 2},
			{Label: "static", Kind: 10, Detail: "Static assets directory (embedded on build)", InsertText: `static = "${1:./public}"`, InsertTextFormat: 2},
			{Label: "transitions", Kind: 10, Detail: `Page transition mode ("none", "fade", "slide", or "custom")`, InsertText: `transitions = "${1|none,fade,slide,custom|}"`, InsertTextFormat: 2},
			{Label: "head (...)", Kind: 15, Detail: "Custom HTML <head> elements", InsertText: "head (\n\t$0\n)", InsertTextFormat: 2},
		}
	}

	// 3c. Inside `routes { ... }` / `export routes ... { ... }` block
	if isInsideRoutesBlock(lines, line) {
		if !isMemberAccessPrefix(curLine) {
			if isRouteTargetPosition(trimmed) {
				if targets := importedSymbolsCompletion(text); len(targets) > 0 {
					return targets
				}
			}
			// If user typed `guard pkg.`, fall through to gopls so Go package functions complete cleanly
			if !strings.HasPrefix(trimmed, "guard ") || !strings.Contains(trimmed, ".") {
				return []completionItem{
					{Label: "layout", Kind: 14, Detail: "Wrap routes in a persistent layout component", InsertText: "layout ${1:Main}", InsertTextFormat: 2},
					{Label: "guard", Kind: 14, Detail: "Attach a Go route guard function", InsertText: "guard ${1:auth.Require}", InsertTextFormat: 2},
					{Label: "route mapping", Kind: 15, Detail: "Map path pattern to component or sub-router", InsertText: "\"${1:/path}\" -> ${0:Target}", InsertTextFormat: 2},
					{Label: "route group", Kind: 15, Detail: "Nested radix-tree prefix group", InsertText: "\"${1:/prefix}\" {\n\t\"/\" -> ${0:Index}\n}", InsertTextFormat: 2},
					{Label: "redirect", Kind: 15, Detail: "Redirect one route to another path", InsertText: "\"${1:/old}\" => \"${0:/}\"", InsertTextFormat: 2},
					{Label: "fallback (_)", Kind: 15, Detail: "404 fallback component", InsertText: "_ -> ${0:NotFound}", InsertTextFormat: 2},
				}
			}
		}
	}

	// 3d. JSX component tags & govex/router attributes (`<router.Outlet />`, `<router.Link ...>`, `<Navbar />`)
	if items, handled := completeJSXTag(filePath, text, lines, line, char, mf); handled {
		return items
	}

	// 4. Query `gopls` on the line-preserving shadow `.go` file
	var items []completionItem
	if client, shadowURI, doc := s.syncShadow(uri, text); client != nil {
		shadowCol := doc.shadowColumn(line, char)
		if goItems, err := client.Complete(shadowURI, line, shadowCol); err == nil {
			items = append(items, goItems...)
		}
	}

	// After a dot (e.g. `fmt.`, `styles.`, `styles.Colors.`), return ONLY Go completions without GoX snippet noise
	if isMemberAccessPrefix(curLine) {
		return items
	}

	// 5. Merge GoX-specific snippets & shortcuts
	items = append(items,
		completionItem{Label: "export component", Kind: 15, Detail: "Define an exported GoX component", InsertText: "export component ${1:Name}($2) {\n\treturn (\n\t\t<div>$0</div>\n\t)\n}", InsertTextFormat: 2},
		completionItem{Label: "server func", Kind: 15, Detail: "Define a server-only Go function callable from the browser", InsertText: "server func ${1:Name}($2) (${3:string}, error) {\n\t$0\n}", InsertTextFormat: 2},
		completionItem{Label: "export routes", Kind: 15, Detail: "Define an exported modular sub-router", InsertText: "export routes ${1:Routes} {\n\t\"/\" -> $0\n}", InsertTextFormat: 2},
		completionItem{Label: "state", Kind: 15, Detail: "Declare reactive Go state", InsertText: "state ${1:name} = ${0:value}", InsertTextFormat: 2},
		completionItem{Label: "derived", Kind: 15, Detail: "Declare render-recomputed derived value", InsertText: "derived ${1:name} = ${0:expr}", InsertTextFormat: 2},
		completionItem{Label: "flow", Kind: 15, Detail: "Subscribe component to a decentralized Flow (Data / Ctrl / Actions)", InsertText: "flow ${1:name} = ${0:store.Flow}", InsertTextFormat: 2},
		completionItem{Label: "derived flow", Kind: 15, Detail: "Bind a read-only DerivedFlow value (syncs automatically on render)", InsertText: "derived flow ${1:name} = ${0:store.DerivedFlow}", InsertTextFormat: 2},
		completionItem{Label: "@go(...)", Kind: 15, Detail: "Embed native Go block in HTML", InsertText: "@go(\n\t$0\n)", InsertTextFormat: 2},
		completionItem{Label: "@js(...)", Kind: 15, Detail: "Run browser JS", InsertText: "@js($0)", InsertTextFormat: 2},
		completionItem{Label: "@style(...)", Kind: 15, Detail: "Embedded CSS block", InsertText: "@style(\n\t$0\n)", InsertTextFormat: 2},
	)
	if mf != nil {
		items = append(items, completionItem{
			Label:            "from ... use { ... }",
			Kind:             15,
			Detail:           "Import GoX components via _mod.gox",
			InsertText:       "from \"${1:ui}\" use { $0 }",
			InsertTextFormat: 2,
		})
	}
	if isInsideGoImportBlock(lines, line, curLine) {
		items = append(items,
			completionItem{
				Label:      "govex/styles",
				Kind:       9,
				Detail:     "Flutter-inspired typed Go styling package",
				InsertText: `"govex/styles"`,
			},
			completionItem{
				Label:      "govex/router",
				Kind:       9,
				Detail:     "GoVex stdlib radix-tree router, Nav, Link & Outlet",
				InsertText: `"govex/router"`,
			},
			completionItem{
				Label:      "govex/flow",
				Kind:       9,
				Detail:     "Decentralized session & shared reactive state manager (Data / Ctrl / Actions)",
				InsertText: `"govex/flow"`,
			},
		)
	}
	return items
}

func appBlockContext(lines []string, targetLine int, curLine string) (inApp bool, inHead bool) {
	braceDepth := 0
	headParenDepth := 0
	for i := 0; i <= targetLine && i < len(lines); i++ {
		l := lines[i]
		if i == targetLine {
			l = curLine
		}
		trimmed := strings.TrimSpace(l)
		if !inApp {
			if reAppBlockStart.MatchString(trimmed) {
				inApp = true
				braceDepth = countBraceDelta(l)
				if braceDepth <= 0 {
					inApp = false
				}
			}
			continue
		}
		if inHead {
			headParenDepth += countParenDelta(l)
			if headParenDepth <= 0 {
				inHead = false
				headParenDepth = 0
			}
		} else if strings.HasPrefix(trimmed, "head") && strings.Contains(trimmed, "(") {
			headParenDepth = countParenDelta(l)
			if headParenDepth > 0 {
				inHead = true
			}
		}
		if i < targetLine {
			braceDepth += countBraceDelta(l)
			if braceDepth <= 0 {
				inApp = false
				inHead = false
				braceDepth = 0
				headParenDepth = 0
			}
		}
	}
	return inApp, inHead
}

func isInsideRoutesBlock(lines []string, targetLine int) bool {
	inRoutes := false
	depth := 0
	for i := 0; i <= targetLine && i < len(lines); i++ {
		l := lines[i]
		if !inRoutes {
			if reRoutesStart.MatchString(strings.TrimSpace(l)) {
				inRoutes = true
				depth = countBraceDelta(l)
				if depth <= 0 && i < targetLine {
					inRoutes = false
				}
			}
			continue
		}
		if i < targetLine {
			depth += countBraceDelta(l)
			if depth <= 0 {
				inRoutes = false
				depth = 0
			}
		}
	}
	return inRoutes
}

func isRouteTargetPosition(trimmed string) bool {
	if strings.HasPrefix(trimmed, "layout ") || trimmed == "layout" {
		return true
	}
	if idx := strings.LastIndex(trimmed, "->"); idx != -1 {
		return !strings.Contains(trimmed[idx+2:], `"`)
	}
	return false
}

func buildAutoImportEdits(lines []string, alias, compName string) []textEdit {
	prefix := `from "` + alias + `"`
	modLine := -1
	lastFromLine := -1
	for i, l := range lines {
		trimmed := strings.TrimSpace(l)
		if modLine == -1 && strings.HasPrefix(trimmed, "mod ") {
			modLine = i
		}
		if strings.HasPrefix(trimmed, "from ") {
			lastFromLine = i
		}
	}
	text := strings.Join(lines, "\n")
	code := stripCommentsAndStrings(text)
	codeLines := strings.Split(code, "\n")
	starts := lineStartOffsets(lines)
	for i, l := range lines {
		trimmed := strings.TrimSpace(l)
		if !strings.HasPrefix(trimmed, "from ") || !strings.HasPrefix(trimmed, prefix) {
			continue
		}
		rest := strings.TrimSpace(trimmed[len(prefix):])
		if !strings.HasPrefix(rest, "use") {
			continue
		}
		afterUse := rest[len("use"):]
		if len(afterUse) > 0 && isIdentChar(afterUse[0]) {
			continue
		}
		afterUse = strings.TrimSpace(afterUse)
		if !strings.HasPrefix(afterUse, "{") {
			continue
		}
		if i >= len(codeLines) || i >= len(starts) {
			continue
		}
		openCol := strings.IndexByte(codeLines[i], '{')
		if openCol < 0 {
			continue
		}
		openOff := starts[i] + openCol
		depth := 0
		closeOff := -1
		for j := openOff; j < len(code); j++ {
			if code[j] == '{' {
				depth++
			} else if code[j] == '}' {
				depth--
				if depth == 0 {
					closeOff = j
					break
				}
			}
		}
		if closeOff < 0 {
			continue
		}
		closeLine, closeCol := offsetToLineCol(starts, closeOff)
		if closeLine < 0 || closeLine >= len(lines) {
			continue
		}
		if closeLine == i {
			beforeBrace := strings.TrimRight(l[:closeCol], " \t")
			insertText := ", " + compName
			if len(beforeBrace) > 0 {
				switch beforeBrace[len(beforeBrace)-1] {
				case '{':
					insertText = " " + compName + " "
				case ',':
					insertText = " " + compName
				}
			}
			return []textEdit{{
				Range: lspRange{
					Start: lspPosition{Line: closeLine, Character: closeCol},
					End:   lspPosition{Line: closeLine, Character: closeCol},
				},
				NewText: insertText,
			}}
		}
		closePrefix := ""
		if closeCol <= len(lines[closeLine]) {
			closePrefix = lines[closeLine][:closeCol]
		}
		lastSig := byte(0)
		lastSigOff := -1
		for j := closeOff - 1; j > openOff; j-- {
			c := code[j]
			if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
				continue
			}
			lastSig = c
			lastSigOff = j
			break
		}
		if strings.TrimSpace(closePrefix) == "" {
			if lastSig == 0 || lastSig == '{' || lastSig == ',' {
				return []textEdit{{
					Range: lspRange{
						Start: lspPosition{Line: closeLine, Character: 0},
						End:   lspPosition{Line: closeLine, Character: 0},
					},
					NewText: "    " + compName + ",\n",
				}}
			}
			lastLine, lastCol := offsetToLineCol(starts, lastSigOff)
			if lastLine >= 0 && lastLine < len(lines) {
				return []textEdit{{
					Range: lspRange{
						Start: lspPosition{Line: lastLine, Character: lastCol + 1},
						End:   lspPosition{Line: lastLine, Character: lastCol + 1},
					},
					NewText: ",\n    " + compName + ",",
				}}
			}
		}
		insertText := ", " + compName
		switch lastSig {
		case '{':
			insertText = " " + compName + " "
		case ',':
			insertText = " " + compName
		}
		return []textEdit{{
			Range: lspRange{
				Start: lspPosition{Line: closeLine, Character: closeCol},
				End:   lspPosition{Line: closeLine, Character: closeCol},
			},
			NewText: insertText,
		}}
	}
	insertLine := 0
	if lastFromLine >= 0 {
		insertLine = lastFromLine + 1
	} else if modLine >= 0 {
		insertLine = modLine + 1
	}
	return []textEdit{{
		Range: lspRange{
			Start: lspPosition{Line: insertLine, Character: 0},
			End:   lspPosition{Line: insertLine, Character: 0},
		},
		NewText: fmt.Sprintf("from %q use { %s }\n", alias, compName),
	}}
}

func importedSymbolsCompletion(text string) []completionItem {
	f, err := parser.Parse(text)
	if err != nil {
		// Fall back to line scan if user is mid-typing inside routes { ... }
		return scanFromUseSymbols(text)
	}
	var items []completionItem
	seen := make(map[string]bool)
	for _, imp := range f.GoxImports {
		if imp.IsCSS {
			continue
		}
		for _, it := range imp.Items {
			name := it.Name
			if it.Alias != "" {
				name = it.Alias
			}
			if !seen[name] {
				seen[name] = true
				items = append(items, completionItem{
					Label:  name,
					Kind:   7,
					Detail: fmt.Sprintf("imported from %q", imp.From),
				})
			}
		}
	}
	for _, c := range f.Components {
		if !seen[c.Name] {
			seen[c.Name] = true
			items = append(items, completionItem{Label: c.Name, Kind: 7, Detail: "local component"})
		}
	}
	for _, r := range f.Routes {
		if r.Name != "" && !seen[r.Name] {
			seen[r.Name] = true
			items = append(items, completionItem{Label: r.Name, Kind: 9, Detail: "local routes"})
		}
	}
	return items
}

func scanFromUseSymbols(text string) []completionItem {
	var items []completionItem
	seen := make(map[string]bool)
	lines := strings.Split(text, "\n")
	code := stripCommentsAndStrings(text)
	codeLines := strings.Split(code, "\n")
	starts := lineStartOffsets(lines)
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, `from "`) || i >= len(codeLines) || i >= len(starts) {
			continue
		}
		if !strings.Contains(codeLines[i], "{") {
			continue
		}
		parts := strings.SplitN(trimmed, `"`, 3)
		if len(parts) < 3 {
			continue
		}
		after := strings.TrimSpace(parts[2])
		actionOK := false
		for _, action := range []string{"use", "export"} {
			if !strings.HasPrefix(after, action) {
				continue
			}
			remainder := after[len(action):]
			if len(remainder) > 0 && isIdentChar(remainder[0]) {
				continue
			}
			if strings.HasPrefix(strings.TrimSpace(remainder), "{") {
				actionOK = true
			}
		}
		if !actionOK {
			continue
		}
		openCol := strings.IndexByte(codeLines[i], '{')
		if openCol < 0 {
			continue
		}
		openOff := starts[i] + openCol + 1
		if openOff < 0 {
			openOff = 0
		}
		if openOff > len(text) {
			openOff = len(text)
		}
		closeOff := len(text)
		depth := 1
		for j := openOff; j < len(code); j++ {
			if code[j] == '{' {
				depth++
			} else if code[j] == '}' {
				depth--
				if depth == 0 {
					closeOff = j
					break
				}
			}
		}
		if closeOff > len(text) {
			closeOff = len(text)
		}
		for _, span := range scanImportList(text, openOff, closeOff) {
			name := span.local
			if name != "" && !seen[name] {
				seen[name] = true
				items = append(items, completionItem{Label: name, Kind: 7, Detail: "imported GoX symbol"})
			}
		}
	}
	return items
}

func detectRouterImportAlias(text string) string {
	if f, err := parser.Parse(text); err == nil {
		for _, imp := range f.GoImports {
			if resolved, ok := vex.ResolveBuiltinImport(imp.Path); ok && resolved == vex.RouterImportPath {
				if imp.Alias != "" {
					return imp.Alias
				}
				return "router"
			}
			if imp.Path == vex.RouterImportPath {
				if imp.Alias != "" {
					return imp.Alias
				}
				return "router"
			}
		}
		return ""
	}
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		for _, target := range []string{`"govex/router"`, `"govex/pkg/router"`, `"gox/router"`, `"gox/pkg/router"`, `"` + vex.RouterImportPath + `"`} {
			if strings.Contains(trimmed, target) {
				before, _, _ := strings.Cut(trimmed, target)
				fields := strings.Fields(before)
				if len(fields) == 2 && fields[0] == "import" {
					return fields[1]
				}
				if len(fields) == 1 && fields[0] != "import" {
					return fields[0]
				}
				return "router"
			}
		}
	}
	return ""
}

func completeJSXTag(filePath, text string, lines []string, line, char int, mf *modfile.ModFile) ([]completionItem, bool) {
	if line < 0 || line >= len(lines) {
		return nil, false
	}
	fullLine := lines[line]
	if char < 0 || char > len(fullLine) {
		char = len(fullLine)
	}
	curLine := fullLine[:char]
	restLine := fullLine[char:]

	lastLt := strings.LastIndexByte(curLine, '<')
	lastGt := strings.LastIndexByte(curLine, '>')
	if lastLt == -1 || lastLt < lastGt {
		return nil, false
	}
	tagSlice := curLine[lastLt+1:]
	if strings.HasPrefix(tagSlice, "/") {
		return nil, false
	}

	routerAlias := detectRouterImportAlias(text)

	// 1. Inside tag name (`<router.`, `<router.Out`, `<Navbar`, `<ui.`)
	if !strings.ContainsAny(tagSlice, " \t") {
		if dotIdx := strings.IndexByte(tagSlice, '.'); dotIdx != -1 {
			ns := tagSlice[:dotIdx]
			if routerAlias != "" && ns == routerAlias {
				hasClose := strings.Contains(restLine, "/>") || strings.Contains(restLine, ">")
				linkInsert := `Link to="${1:/}">$0</` + ns + `.Link>`
				outletInsert := `Outlet />`
				fmtKind := 2
				if hasClose {
					linkInsert = "Link"
					outletInsert = "Outlet"
					fmtKind = 1
				}
				return []completionItem{
					{
						Label:            "Link",
						Kind:             7,
						Detail:           "pkg/router.NewLink — SPA navigation link",
						Documentation:    "Props: `to`, `class`, `activeClass`, `style`, `activeStyle`, `replace`, `target`, `noFocus`, `exact`",
						InsertText:       linkInsert,
						InsertTextFormat: fmtKind,
					},
					{
						Label:            "Outlet",
						Kind:             7,
						Detail:           "pkg/router.NewOutlet — Render matched child route or sub-layout",
						Documentation:    "Renders the next nested sub-layout or active route component.",
						InsertText:       outletInsert,
						InsertTextFormat: fmtKind,
					},
				}, true
			}
			if mf != nil {
				for _, imp := range scanNamespaceImports(text) {
					if imp.localAlias == ns {
						if targetDir, err := mf.Resolve(imp.from); err == nil {
							return exportedComponentsInDir(targetDir), true
						}
					}
				}
			}
			return nil, false
		}

		// Right after `<` -> suggest imported GoX components + `<router.Link>` / `<router.Outlet />`
		var items []completionItem
		seen := make(map[string]bool)
		for _, it := range importedSymbolsCompletion(text) {
			if it.Kind == 7 {
				seen[it.Label] = true
				items = append(items, it)
			}
		}
		if routerAlias != "" {
			hasClose := strings.Contains(restLine, "/>") || strings.Contains(restLine, ">")
			linkInsert := routerAlias + `.Link to="${1:/}">$0</` + routerAlias + `.Link>`
			outletInsert := routerAlias + `.Outlet />`
			fmtKind := 2
			if hasClose {
				linkInsert = routerAlias + `.Link`
				outletInsert = routerAlias + `.Outlet`
				fmtKind = 1
			}
			items = append(items,
				completionItem{
					Label:            routerAlias + ".Link",
					Kind:             7,
					Detail:           "pkg/router.NewLink — SPA navigation link",
					InsertText:       linkInsert,
					InsertTextFormat: fmtKind,
				},
				completionItem{
					Label:            routerAlias + ".Outlet",
					Kind:             7,
					Detail:           "pkg/router.NewOutlet — Render nested layout/page outlet",
					InsertText:       outletInsert,
					InsertTextFormat: fmtKind,
				},
			)
		}
		if mf != nil {
			curDir := ""
			if filePath != "" {
				curDir = filepath.Clean(filepath.Dir(filePath))
			}
			for _, alias := range mf.AliasNames() {
				targetDir, err := mf.Resolve(alias)
				if err != nil {
					continue
				}
				sameModule := curDir != "" && filepath.Clean(targetDir) == curDir
				for _, comp := range exportedComponentsInDir(targetDir) {
					if seen[comp.Label] {
						continue
					}
					seen[comp.Label] = true
					if sameModule {
						items = append(items, completionItem{
							Label:         comp.Label,
							Kind:          7,
							Detail:        "Component in current module",
							Documentation: comp.Documentation,
						})
						continue
					}
					edits := buildAutoImportEdits(lines, alias, comp.Label)
					items = append(items, completionItem{
						Label:               comp.Label,
						Kind:                7,
						Detail:              fmt.Sprintf("Auto-import from %q", alias),
						Documentation:       comp.Documentation,
						AdditionalTextEdits: edits,
					})
				}
			}
		}
		if len(items) > 0 {
			return items, true
		}
		return nil, false
	}

	// 2. Attribute completions inside `<router.Link ...>` (skip when cursor is inside `{...}` Go expression)
	fields := strings.Fields(tagSlice)
	if len(fields) > 0 && routerAlias != "" && fields[0] == routerAlias+".Link" && !insideJSXExpr(tagSlice) {
		return []completionItem{
			{Label: "to", Kind: 10, Detail: "Target route path (e.g. \"/projects\")", InsertText: `to="${1:/}"`, InsertTextFormat: 2},
			{Label: "activeStyle", Kind: 10, Detail: "styles.Style applied when route is active", InsertText: `activeStyle={$0}`, InsertTextFormat: 2},
			{Label: "style", Kind: 10, Detail: "Default styles.Style or inline CSS", InsertText: `style={$0}`, InsertTextFormat: 2},
			{Label: "activeClass", Kind: 10, Detail: "CSS class appended when route is active", InsertText: `activeClass="$0"`, InsertTextFormat: 2},
			{Label: "class", Kind: 10, Detail: "Base CSS class", InsertText: `class="$0"`, InsertTextFormat: 2},
			{Label: "replace", Kind: 10, Detail: "Use history.replaceState instead of pushState", InsertText: `replace`, InsertTextFormat: 1},
			{Label: "target", Kind: 10, Detail: "Anchor target (e.g. \"_blank\")", InsertText: `target="${1:_blank}"`, InsertTextFormat: 2},
			{Label: "noFocus", Kind: 10, Detail: "Keep focus put on SPA navigation instead of moving it to <main>/<h1> (title still announced)", InsertText: `noFocus`, InsertTextFormat: 1},
			{Label: "exact", Kind: 10, Detail: "Mark the link active only on its own path, not on subpaths", InsertText: `exact`, InsertTextFormat: 1},
		}, true
	}

	return nil, false
}

type nsImportInfo struct {
	from       string
	localAlias string
}

func scanNamespaceImports(text string) []nsImportInfo {
	var out []nsImportInfo
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, `from "`) || strings.Contains(trimmed, "{") {
			continue
		}
		parts := strings.SplitN(trimmed, `"`, 3)
		if len(parts) < 3 {
			continue
		}
		after := strings.TrimSpace(parts[2])
		if !strings.HasPrefix(after, "use ") {
			continue
		}
		rest := strings.Fields(strings.TrimPrefix(after, "use "))
		if len(rest) == 0 {
			continue
		}
		alias := rest[0]
		if len(rest) >= 3 && rest[1] == "as" {
			alias = rest[2]
		}
		out = append(out, nsImportInfo{from: parts[1], localAlias: alias})
	}
	return out
}

func isInsideGoImportBlock(lines []string, line int, curLine string) bool {
	if strings.HasPrefix(strings.TrimSpace(curLine), "import") {
		return true
	}
	inBlock := false
	for i := 0; i <= line && i < len(lines); i++ {
		t := strings.TrimSpace(lines[i])
		if strings.HasPrefix(t, "import") && strings.Contains(t, "(") {
			inBlock = true
			continue
		}
		if inBlock && t == ")" {
			inBlock = false
		}
	}
	return inBlock
}

// insideOpenGoDirective reports whether the cursor sits inside an unclosed
// `@go(` block on the line, where Go completions (not directive snippets) apply.
func insideOpenGoDirective(curLine string) bool {
	idx := strings.Index(curLine, "@go(")
	return idx != -1 && countParenDelta(curLine[idx:]) > 0
}

func isMemberAccessPrefix(curLine string) bool {
	trimmed := strings.TrimRight(curLine, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_")
	return strings.HasSuffix(trimmed, ".")
}

func insideJSXExpr(tagSlice string) bool {
	depth := 0
	inStr := byte(0)
	for i := 0; i < len(tagSlice); i++ {
		ch := tagSlice[i]
		if inStr != 0 {
			if ch == '\\' && inStr != '`' {
				i++
				continue
			}
			if ch == inStr {
				inStr = 0
			}
			continue
		}
		if ch == '"' || ch == '\'' || ch == '`' {
			inStr = ch
			continue
		}
		if ch == '{' {
			depth++
		} else if ch == '}' && depth > 0 {
			depth--
		}
	}
	return depth > 0
}
