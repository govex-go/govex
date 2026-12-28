package lsp

import (
	"fmt"
	"go/parser"
	"go/scanner"
	"go/token"
	"path"
	"regexp"
	"strings"

	"github.com/govex-go/govex/internal/modfile"
)

// shadowDoc is a line-preserving Go translation of a .gox file so `gopls` can provide
// live completion, hover, and go-to-definition even while the user is mid-typing incomplete Go code.
type shadowDoc struct {
	Module        string
	Code          string
	ColDeltas     map[int]int // 0-based line -> column shift after any inserted parameter
	contextParams map[int]contextParam
}

type contextParam struct {
	column int // original column just after the opening parenthesis
	width  int
}

// Inserting ctx shifts the props but not the component name on the same line.
func (d shadowDoc) shadowColumn(line, char int) int {
	delta := d.ColDeltas[line]
	if param, ok := d.contextParams[line]; ok && char < param.column {
		delta -= param.width
	}
	return max(0, char+delta)
}

var (
	reModDecl            = regexp.MustCompile(`^(\s*)mod(\s+)([a-zA-Z_][a-zA-Z0-9_]*)`)
	reComponent          = regexp.MustCompile(`^(\s*)(?:export\s+)?component(\s+)([a-zA-Z_][a-zA-Z0-9_]*)\s*\((.*)$`)
	reServerFunc         = regexp.MustCompile(`^(\s*)server\s+(func\s.*)$`)
	reAppBlockStart      = regexp.MustCompile(`^\s*app\s*\{`)
	reRoutesStart        = regexp.MustCompile(`^\s*(?:export\s+)?routes(?:\s+([a-zA-Z_][a-zA-Z0-9_]*))?\s*\{`)
	reGuardStmt          = regexp.MustCompile(`^(\s*)guard(\s+)(.*)$`)
	reStateTyped         = regexp.MustCompile(`^(\s*)state(\s+)([a-zA-Z_][a-zA-Z0-9_]*)\s+([^=]+)=\s*(.*)$`)
	reStateInferred      = regexp.MustCompile(`^(\s*)state(\s+)([a-zA-Z_][a-zA-Z0-9_]*)\s*=\s*(.*)$`)
	reDerivedTyped       = regexp.MustCompile(`^(\s*)derived(\s+)([a-zA-Z_][a-zA-Z0-9_]*)\s+([^=]+)=\s*(.*)$`)
	reDerivedInferred    = regexp.MustCompile(`^(\s*)derived(\s+)([a-zA-Z_][a-zA-Z0-9_]*)\s*=\s*(.*)$`)
	reDerivedFlow        = regexp.MustCompile(`^(\s*)derived\s+flow(\s+)([a-zA-Z_][a-zA-Z0-9_]*)\s*=\s*(.*)$`)
	reFlowDecl           = regexp.MustCompile(`^(\s*)flow(\s+)([a-zA-Z_][a-zA-Z0-9_]*)\s*=\s*(.*)$`)
	reFromImport         = regexp.MustCompile(`^\s*from\s+"`)
	reSingleGoImport     = regexp.MustCompile(`^(\s*import\s+(?:(?:[a-zA-Z_][a-zA-Z0-9_]*|\.|_)\s+)?)"([^"]+)"`)
	reGoImportBlockStart = regexp.MustCompile(`^\s*import\s*\(`)
	reGoImportBlockLine  = regexp.MustCompile(`^(\s*(?:(?:[a-zA-Z_][a-zA-Z0-9_]*|\.|_)\s+)?)"([^"]+)"`)
	reGoxStyleImp        = regexp.MustCompile(`"((?:govex|gox)/(?:pkg/)?(styles|runtime|server|router|flow))"`)
	reJSTyped            = regexp.MustCompile(`@js\[([^\]]+)\]\(`)
	reJSUntyped          = regexp.MustCompile(`@js\(`)
)

// buildShadowGo transforms a .gox file into a line-for-line Go file for `gopls`.
// Every Go line preserves its exact line number (and tracks column delta if a prefix changed length).
func buildShadowGo(goxText string) shadowDoc {
	return buildShadowGoWithMod(goxText, nil)
}

func rewriteGoImportLine(line string, re *regexp.Regexp, mf *modfile.ModFile) string {
	loc := re.FindStringSubmatchIndex(line)
	if len(loc) < 6 {
		return line
	}
	raw := line[loc[4]:loc[5]]
	resolved, ok := mf.ResolveGoModuleAlias(raw)
	if !ok {
		return line
	}
	// loc[4]-1 .. loc[5]+1 includes the surrounding double quotes.
	return line[:loc[4]-1] + fmt.Sprintf("%q", resolved) + line[loc[5]+1:]
}

func buildShadowGoWithMod(goxText string, mf *modfile.ModFile) shadowDoc {
	lines := strings.Split(goxText, "\n")
	out := make([]string, len(lines))
	deltas := make(map[int]int)
	contextParams := make(map[int]contextParam)
	modName := "main"
	modLine := -1
	contextType := ""

	inStyleBlock := false
	styleParenDepth := 0

	inJSBlock := false
	jsParenDepth := 0

	inHTMLReturn := false
	htmlParenDepth := 0
	htmlExprBraceDepth := 0
	htmlExprInRaw := false
	inGoBlock := false
	goBlockParenDepth := 0
	goJSXTagKind := 0
	goJSXElemDepth := 0
	goJSXBraceDepth := 0
	importDepth := 0
	inGoImportBlock := false
	inComponent := false
	compBraceDepth := 0
	updateCompBrace := func(s string) {
		if !inComponent {
			return
		}
		compBraceDepth += countBraceDelta(s)
		if compBraceDepth <= 0 {
			inComponent = false
			compBraceDepth = 0
		}
	}
	inAppBlock := false
	appBraceDepth := 0
	inRoutesBlock := false
	routesBraceDepth := 0

	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if importDepth > 0 {
			importDepth += countBraceDelta(line)
			out[i] = "// " + line
			continue
		}

		// 0a. Inside `app { ... }` manifest block -> keep line count identical as comments
		if inAppBlock {
			appBraceDepth += countBraceDelta(line)
			out[i] = "// " + line
			if appBraceDepth <= 0 {
				inAppBlock = false
				appBraceDepth = 0
			}
			continue
		}

		// 0b. Inside `routes { ... }` or `export routes Name { ... }`
		if inRoutesBlock {
			routesBraceDepth += countBraceDelta(line)
			if routesBraceDepth <= 0 {
				inRoutesBlock = false
				routesBraceDepth = 0
				out[i] = "}"
				continue
			}
			if m := reGuardStmt.FindStringSubmatch(line); m != nil {
				newLine := m[1] + "_ = " + m[3]
				deltas[i] = len(newLine) - len(line)
				out[i] = newLine
			} else {
				out[i] = "// " + line
			}
			continue
		}

		// 1. Track multi-line @style(...) blocks -> replace with comments to preserve line numbers
		if inStyleBlock {
			styleParenDepth += countParenDelta(line)
			out[i] = "// @style"
			if styleParenDepth <= 0 {
				inStyleBlock = false
			}
			continue
		}
		if idx := indexCodeDirective(line, "@style("); idx != -1 {
			styleParenDepth = countParenDelta(line[idx:])
			out[i] = "// @style"
			if styleParenDepth > 0 {
				inStyleBlock = true
			}
			continue
		}

		// 1b. Track multi-line @js(...) blocks on Go lines -> replace body lines with comments
		if inJSBlock {
			jsParenDepth += countParenDelta(line)
			out[i] = "// @js"
			if jsParenDepth <= 0 {
				inJSBlock = false
			}
			continue
		}

		// 2. Inside HTML `return (...)` block
		if inHTMLReturn {
			trimmed := strings.TrimSpace(line)

			// Check if we're inside `@go(...)` within HTML
			if inGoBlock {
				prevDepth := goBlockParenDepth
				goBlockParenDepth += countParenDelta(line)
				if goBlockParenDepth <= 0 {
					inGoBlock = false
					goJSXTagKind = 0
					goJSXElemDepth = 0
					goJSXBraceDepth = 0
					out[i] = stripClosingGoBlockParen(line, prevDepth)
					continue
				}
				// Strip any inline JSX tags (including multiline attributes/children)
				// inside @go(...) while keeping Go statements & {expr}.
				inJSX := goJSXTagKind != 0 || goJSXElemDepth > 0 || strings.HasPrefix(trimmed, "<")
				updateGoJSXState(line, &goJSXTagKind, &goJSXElemDepth, &goJSXBraceDepth)
				if inJSX {
					out[i] = extractGoExprStatements(line)
				} else {
					out[i] = line
				}
				continue
			}

			if idx := strings.Index(line, "@go("); idx != -1 {
				out[i], goBlockParenDepth = sanitizeAtGoLine(line, idx)
				if goBlockParenDepth > 0 {
					inGoBlock = true
				}
				continue
			}

			if htmlExprBraceDepth > 0 {
				wasInRaw := htmlExprInRaw
				delta := countBraceDeltaRaw(line, &htmlExprInRaw)
				if wasInRaw {
					htmlExprBraceDepth += delta
					if htmlExprBraceDepth <= 0 {
						htmlExprBraceDepth = 0
					}
					out[i] = ""
					continue
				}
				htmlExprBraceDepth += delta
				if htmlExprBraceDepth <= 0 {
					htmlExprBraceDepth = 0
					out[i] = stripLastOuterJSXBrace(line)
				} else {
					out[i] = line
				}
				continue
			}

			htmlParenDepth += countParenDelta(line)
			if htmlParenDepth <= 0 {
				inHTMLReturn = false
				htmlExprBraceDepth = 0
				htmlExprInRaw = false
				out[i] = "}"
				continue
			}

			rawState := false
			if delta := countBraceDeltaRaw(line, &rawState); delta > 0 {
				htmlExprBraceDepth = delta
				htmlExprInRaw = rawState
				if htmlExprInRaw {
					out[i] = extractGoExprStatements(line)
					continue
				}
				if arrowLine, ok := rewriteMultilineArrowStart(line); ok {
					out[i] = arrowLine
					continue
				}
			}

			// Extract Go expressions `{expr}` on HTML lines so variables aren't marked unused
			out[i] = extractGoExprStatements(line)
			continue
		}

		// 3. `mod <name>` -> `package <name>`
		if m := reModDecl.FindStringSubmatch(line); m != nil {
			modName = m[3]
			modLine = i
			pkgOut := m[3]
			if pkgOut == "__app__" {
				pkgOut = "main"
			} else if pkgOut == "__route__" {
				pkgOut = "routes"
			}
			newLine := m[1] + "package" + m[2] + pkgOut
			deltas[i] = len(newLine) - len(line)
			out[i] = newLine
			continue
		}

		// 3b. `app { ... }` and `routes { ... }` / `export routes Name { ... }`
		if reAppBlockStart.MatchString(line) {
			appBraceDepth = countBraceDelta(line)
			if appBraceDepth > 0 {
				inAppBlock = true
			}
			out[i] = "// " + line
			continue
		}
		if m := reRoutesStart.FindStringSubmatch(line); m != nil {
			routesBraceDepth = countBraceDelta(line)
			rName := m[1]
			if rName == "" {
				rName = fmt.Sprintf("_%d", i)
			}
			if routesBraceDepth > 0 {
				inRoutesBlock = true
				out[i] = fmt.Sprintf("func __gox_routes_%s() {", rName)
			} else {
				out[i] = fmt.Sprintf("func __gox_routes_%s() {}", rName)
			}
			continue
		}

		// 4. Vex resolves from-imports, including grouped use and export lists.
		if reFromImport.MatchString(line) {
			importDepth = countBraceDelta(line)
			out[i] = "// " + line
			continue
		}

		// 5. Rewrite shorthand `govex/styles` / `gox/styles` and extension Go import aliases
		if !inComponent {
			origLine := line
			if inGoImportBlock {
				trimmed := strings.TrimSpace(line)
				if strings.HasPrefix(trimmed, ")") {
					inGoImportBlock = false
				} else if mf != nil {
					line = rewriteGoImportLine(line, reGoImportBlockLine, mf)
				}
			} else if reGoImportBlockStart.MatchString(line) {
				if !strings.Contains(line, ")") {
					inGoImportBlock = true
				} else if mf != nil {
					if openIdx := strings.IndexByte(line, '('); openIdx >= 0 {
						line = line[:openIdx+1] + rewriteGoImportLine(line[openIdx+1:], reGoImportBlockLine, mf)
					}
				}
			} else if mf != nil {
				line = rewriteGoImportLine(line, reSingleGoImport, mf)
			}
			if reGoxStyleImp.MatchString(line) {
				line = reGoxStyleImp.ReplaceAllStringFunc(line, func(match string) string {
					sub := reGoxStyleImp.FindStringSubmatch(match)
					if len(sub) >= 3 {
						return fmt.Sprintf(`"github.com/govex-go/govex/pkg/%s"`, sub[2])
					}
					return match
				})
			}
			if line != origLine {
				out[i] = line
				continue
			}
		}

		// 6b. `server func Name(...)` -> `func Name(...)` (drop the `server ` prefix, keep columns tracked)
		if m := reServerFunc.FindStringSubmatch(line); m != nil {
			newLine := m[1] + m[2]
			deltas[i] = len(newLine) - len(line)
			out[i] = newLine
			continue
		}

		// 7. Track component scope (`export component Name(...) {` / `component Name(...) {`) -> `func Name(...) {`
		if m := reComponent.FindStringSubmatch(line); m != nil {
			start := i
			prefix := m[1] + "func" + m[2] + m[3] + "("
			for depth := countParenDelta(line); depth > 0 && i+1 < len(lines); {
				i++
				depth += countParenDelta(lines[i])
			}
			sig := strings.Join(lines[start:i+1], "\n")
			column := len(line) - len(m[4])
			params, hasCtx := shadowParams(sig[column:])
			if !hasCtx && modLine >= 0 {
				if contextType == "" {
					contextType = shadowContextType(out[:start], modLine)
				}
				before := len(prefix)
				prefix += "ctx *" + contextType
				if !strings.HasPrefix(strings.TrimLeft(params, " \t"), ")") {
					prefix += ", "
				}
				contextParams[start] = contextParam{column: column, width: len(prefix) - before}
			}
			deltas[start] = len(prefix) - column
			copy(out[start:i+1], strings.Split(prefix+params, "\n"))
			compBraceDepth = countBraceDelta(out[i])
			inComponent = compBraceDepth > 0
			continue
		}

		// 8. `state name = expr` -> `name := expr`
		if m := reStateInferred.FindStringSubmatch(line); m != nil {
			prefixBeforeInit := m[1] + m[3] + " := "
			origBeforeInit := line[:len(line)-len(m[4])]
			deltas[i] = len(prefixBeforeInit) - len(origBeforeInit)
			out[i] = prefixBeforeInit + m[4]
			updateCompBrace(line)
			continue
		}
		if m := reStateTyped.FindStringSubmatch(line); m != nil {
			prefixBeforeInit := m[1] + "var " + m[3] + " " + strings.TrimSpace(m[4]) + " = "
			origBeforeInit := line[:len(line)-len(m[5])]
			deltas[i] = len(prefixBeforeInit) - len(origBeforeInit)
			out[i] = prefixBeforeInit + m[5]
			updateCompBrace(line)
			continue
		}

		// 8b. `derived flow name = expr` / `flow name = expr` and `derived name = expr`
		if m := reDerivedFlow.FindStringSubmatch(line); m != nil {
			prefixBeforeInit := m[1] + m[3] + " := ("
			origBeforeInit := line[:len(line)-len(m[4])]
			deltas[i] = len(prefixBeforeInit) - len(origBeforeInit)
			out[i] = prefixBeforeInit + m[4] + ").Use(nil).Data"
			updateCompBrace(line)
			continue
		}
		if m := reFlowDecl.FindStringSubmatch(line); m != nil {
			prefixBeforeInit := m[1] + m[3] + " := ("
			origBeforeInit := line[:len(line)-len(m[4])]
			deltas[i] = len(prefixBeforeInit) - len(origBeforeInit)
			out[i] = prefixBeforeInit + m[4] + ").Use(nil)"
			updateCompBrace(line)
			continue
		}
		if m := reDerivedInferred.FindStringSubmatch(line); m != nil {
			prefixBeforeInit := m[1] + m[3] + " := "
			origBeforeInit := line[:len(line)-len(m[4])]
			deltas[i] = len(prefixBeforeInit) - len(origBeforeInit)
			out[i] = prefixBeforeInit + m[4]
			updateCompBrace(line)
			continue
		}
		if m := reDerivedTyped.FindStringSubmatch(line); m != nil {
			prefixBeforeInit := m[1] + "var " + m[3] + " " + strings.TrimSpace(m[4]) + " = "
			origBeforeInit := line[:len(line)-len(m[5])]
			deltas[i] = len(prefixBeforeInit) - len(origBeforeInit)
			out[i] = prefixBeforeInit + m[5]
			updateCompBrace(line)
			continue
		}

		// 9. Inside component: `return (` starting HTML block -> `_ = func() {`, and single-line `return <...>` -> `return`
		trimmed := strings.TrimSpace(line)
		if inComponent {
			if strings.HasPrefix(trimmed, "return (") || trimmed == "return(" {
				inHTMLReturn = true
				htmlParenDepth = countParenDelta(line)
				out[i] = "_ = func() {"
				continue
			}
			if strings.HasPrefix(trimmed, "return <") {
				out[i] = "return"
				continue
			}
			updateCompBrace(line)
		}

		// 11. Replace `@js[T](...)` and `@js(...)` on Go lines so `gopls` parses valid Go
		if idx := indexCodeDirective(line, "@js(", "@js["); idx != -1 {
			if delta := countParenDelta(line[idx:]); delta > 0 {
				inJSBlock = true
				jsParenDepth = delta
			}
			out[i] = line[:idx] + sanitizeJSOnGoLine(line[idx:])
			continue
		}

		out[i] = line
	}

	return shadowDoc{
		Module:        modName,
		Code:          strings.Join(out, "\n"),
		ColDeltas:     deltas,
		contextParams: contextParams,
	}
}

// Reuse the source's runtime import when present. Otherwise keep the synthetic
// import on the package line so gopls positions still refer to the same lines.
func shadowContextType(header []string, modLine int) string {
	const runtimePath = "github.com/govex-go/govex/pkg/runtime"
	file, _ := parser.ParseFile(token.NewFileSet(), "", strings.Join(header, "\n"), parser.ImportsOnly)
	alias := "goxrt"
	if file != nil {
		names := make(map[string]bool)
		for _, imp := range file.Imports {
			pkg := strings.Trim(imp.Path.Value, "\"`")
			name := path.Base(pkg)
			if imp.Name != nil {
				name = imp.Name.Name
			}
			if pkg == runtimePath && name != "_" {
				if name == "." {
					return "Context"
				}
				return name + ".Context"
			}
			names[name] = true
		}
		for names[alias] {
			alias += "_"
		}
	}
	header[modLine] += fmt.Sprintf("; import %s %q", alias, runtimePath)
	return alias + ".Context"
}

// shadowParams checks for an explicit ctx at the component level. Blank default
// expressions in place so a later parameter still maps to its original LSP column.
func shadowParams(src string) (params string, hasCtx bool) {
	if !strings.Contains(src, "=") && !strings.Contains(src, "ctx") {
		return src, false
	}
	var scan scanner.Scanner
	file := token.NewFileSet().AddFile("", -1, len(src))
	scan.Init(file, []byte(src), func(token.Position, string) {}, 0)
	var out strings.Builder
	depth, start, last := 0, -1, 0
	atName := true
	for {
		pos, tok, lit := scan.Scan()
		if depth == 0 {
			if atName && tok == token.IDENT && lit == "ctx" {
				hasCtx = true
			}
			atName = tok == token.COMMA
		}
		if depth == 0 && start >= 0 && (tok == token.COMMA || tok == token.RPAREN || tok == token.EOF) {
			end := file.Offset(pos)
			out.WriteString(src[last:start])
			// A multiline default needs a comma before the first newline
			// to prevent Go from inserting a semicolon after the type.
			if strings.Contains(src[start:end], "\n") {
				out.WriteByte(',')
				start++
				if tok == token.COMMA {
					end++
				}
			}
			for _, r := range src[start:end] {
				switch {
				case r == '\n':
					out.WriteByte('\n')
				case r > 0xffff:
					out.WriteString("  ") // two UTF-16 code units
				default:
					out.WriteByte(' ')
				}
			}
			last, start = end, -1
		}
		switch tok {
		case token.EOF:
			return out.String() + src[last:], hasCtx
		case token.ASSIGN:
			if depth == 0 && start < 0 {
				start = file.Offset(pos)
			}
		case token.LPAREN, token.LBRACE, token.LBRACK:
			depth++
		case token.RPAREN, token.RBRACE, token.RBRACK:
			if depth == 0 {
				return out.String() + src[last:], hasCtx
			}
			depth--
		}
	}
}

func countBraceDelta(s string) int {
	delta := 0
	inStr := byte(0)
	for i := 0; i < len(s); i++ {
		ch := s[i]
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
		if ch == '/' && i+1 < len(s) && s[i+1] == '/' {
			break
		}
		if ch == '"' || ch == '\'' || ch == '`' {
			inStr = ch
			continue
		}
		if ch == '{' {
			delta++
		} else if ch == '}' {
			delta--
		}
	}
	return delta
}

// countBraceDeltaRaw counts { and } outside comments and string literals,
// carrying raw backtick string state across lines.
func countBraceDeltaRaw(s string, inRaw *bool) int {
	delta := 0
	inStr := byte(0)
	if inRaw != nil && *inRaw {
		inStr = '`'
	}
	for i := 0; i < len(s); i++ {
		ch := s[i]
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
		if ch == '/' && i+1 < len(s) && s[i+1] == '/' {
			break
		}
		if ch == '"' || ch == '\'' || ch == '`' {
			inStr = ch
			continue
		}
		if ch == '{' {
			delta++
		} else if ch == '}' {
			delta--
		}
	}
	if inRaw != nil {
		*inRaw = inStr == '`'
	}
	return delta
}

func countParenDelta(s string) int {
	delta := 0
	inStr := byte(0)
	for i := 0; i < len(s); i++ {
		ch := s[i]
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
		if ch == '/' && i+1 < len(s) && s[i+1] == '/' {
			break
		}
		if ch == '"' || ch == '\'' || ch == '`' {
			inStr = ch
			continue
		}
		if ch == '(' {
			delta++
		} else if ch == ')' {
			delta--
		}
	}
	return delta
}

// sanitizeJSOnGoLine replaces `@js[T](...)` with `(*new(T))` and `@js(...)` with `_ = 0`.
func sanitizeJSOnGoLine(line string) string {
	if m := reJSTyped.FindStringSubmatchIndex(line); m != nil {
		retType := line[m[2]:m[3]]
		openIdx := m[1] - 1
		closeIdx := findMatchingParenIdx(line, openIdx)
		return line[:m[0]] + "(*new(" + retType + "))" + line[closeIdx+1:]
	}
	if m := reJSUntyped.FindStringIndex(line); m != nil {
		openIdx := m[1] - 1
		closeIdx := findMatchingParenIdx(line, openIdx)
		return line[:m[0]] + "_ = 0" + line[closeIdx+1:]
	}
	return line
}

func findMatchingParenIdx(s string, openIdx int) int {
	depth := 1
	inStr := byte(0)
	for i := openIdx + 1; i < len(s); i++ {
		ch := s[i]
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
		if ch == '(' {
			depth++
		} else if ch == ')' {
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return len(s) - 1
}

// skipStringLiteral returns the index just past the Go string, raw string, or rune
// literal that starts at s[i]. If the literal is unterminated, it returns i+1 so the
// quote is treated as an ordinary character and brace counting continues as before.
func skipStringLiteral(s string, i int) int {
	q := s[i]
	for j := i + 1; j < len(s); j++ {
		if s[j] == '\\' && q != '`' {
			j++
			continue
		}
		if s[j] == q {
			return j + 1
		}
	}
	return i + 1
}

// indexCodeDirective finds the first directive outside same-line Go literals and comments.
func indexCodeDirective(line string, markers ...string) int {
	if !strings.ContainsRune(line, '@') {
		return -1
	}
	for i := 0; i < len(line); {
		switch line[i] {
		case '"', '\'', '`':
			next := skipStringLiteral(line, i)
			if next == i+1 {
				return -1
			}
			i = next
		case '/':
			switch {
			case strings.HasPrefix(line[i:], "//"):
				return -1
			case strings.HasPrefix(line[i:], "/*"):
				end := strings.Index(line[i+2:], "*/")
				if end == -1 {
					return -1
				}
				i += end + 4
			default:
				i++
			}
		case '@':
			for _, marker := range markers {
				if strings.HasPrefix(line[i:], marker) {
					return i
				}
			}
			i++
		default:
			i++
		}
	}
	return -1
}

// extractGoExprStatements pulls Go expressions inside `{...}` on an HTML line
// (skipping `@js(...)`, arrow functions `=>`, and ternary `? :`), padding with spaces
// so each expression begins at its exact original column index for `gopls` hover & go-to-def.
func extractGoExprStatements(line string) string {
	var b strings.Builder
	for i := 0; i < len(line); i++ {
		if line[i] != '{' {
			continue
		}
		depth := 1
		start := i + 1
		j := start
		for j < len(line) && depth > 0 {
			if line[j] == '"' || line[j] == '\'' || line[j] == '`' {
				j = skipStringLiteral(line, j)
				continue
			}
			if line[j] == '{' {
				depth++
			} else if line[j] == '}' {
				depth--
			}
			j++
		}
		var rawExpr string
		if depth != 0 {
			rawExpr = line[start:]
			i = len(line)
		} else {
			rawExpr = line[start : j-1]
			i = j - 1
		}

		if indexCodeDirective(rawExpr, "@js(", "@js[") != -1 {
			continue
		}
		if arrowIdx := strings.Index(rawExpr, "=>"); arrowIdx != -1 {
			rawExpr = rawExpr[arrowIdx+2:]
			start += arrowIdx + 2
		}
		trimmedLeft := strings.TrimLeft(rawExpr, " \t")
		expr := strings.TrimRight(trimmedLeft, " \t")
		if expr == "" || strings.Contains(expr, "?") {
			continue
		}

		exprStart := start + (len(rawExpr) - len(trimmedLeft))
		prefix := "_ = "
		if b.Len() > 0 {
			prefix = "; _ = "
		}
		targetStart := exprStart - len(prefix)
		if targetStart > b.Len() {
			b.WriteString(strings.Repeat(" ", targetStart-b.Len()))
		}
		b.WriteString(prefix)
		b.WriteString(expr)
	}
	return b.String()
}

func rewriteMultilineArrowStart(line string) (string, bool) {
	idx := strings.Index(line, "=>")
	if idx == -1 {
		return "", false
	}
	after := strings.TrimSpace(line[idx+2:])
	if !strings.HasPrefix(after, "{") {
		return "", false
	}
	return "_ = func() {", true
}

func stripLastOuterJSXBrace(line string) string {
	last := strings.LastIndexByte(line, '}')
	if last == -1 {
		return line
	}
	return line[:last] + line[last+1:]
}

// sanitizeAtGoLine strips `@go(` (and its closing `)` when single-line) into
// spaces of identical length so Go statements and expressions keep their exact
// columns and brace balance for `gopls`.
func sanitizeAtGoLine(line string, idx int) (string, int) {
	delta := countParenDelta(line[idx:])
	prefix := line[:idx]
	if strings.TrimSpace(prefix) != "" {
		prefix = strings.Repeat(" ", idx)
	}
	if delta > 0 {
		body := line[idx+4:]
		if strings.HasPrefix(strings.TrimSpace(body), "<") {
			return strings.Repeat(" ", idx+4) + strings.TrimLeft(extractGoExprStatements(body), " "), delta
		}
		return prefix + "    " + body, delta
	}
	closeIdx := findMatchingParenIdx(line, idx+3)
	inner := line[idx+4 : closeIdx]
	if strings.Contains(inner, "<") {
		return "// @go", 0
	}
	return prefix + "    " + inner + " " + line[closeIdx+1:], 0
}

// stripClosingGoBlockParen removes the `)` that closes a multi-line `@go(...)`
// block while preserving any preceding Go tokens (such as `}` in `})`).
func stripClosingGoBlockParen(line string, prevDepth int) string {
	depth := prevDepth
	closeIdx := -1
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if ch == '"' || ch == '\'' || ch == '`' {
			i = skipStringLiteral(line, i) - 1
			continue
		}
		if ch == '/' && i+1 < len(line) && line[i+1] == '/' {
			break
		}
		if ch == '(' {
			depth++
		} else if ch == ')' {
			depth--
			if depth <= 0 {
				closeIdx = i
				break
			}
		}
	}
	if closeIdx == -1 {
		return "// end @go"
	}
	before := line[:closeIdx]
	trimmedBefore := strings.TrimSpace(before)
	if trimmedBefore == "" {
		return "// end @go"
	}
	if strings.HasPrefix(trimmedBefore, "<") {
		return extractGoExprStatements(before)
	}
	return before + " " + line[closeIdx+1:]
}

// updateGoJSXState updates multiline JSX tag and element nesting state across
// lines inside `@go(...)` so multiline JSX attributes and children are
// sanitized rather than emitted as raw Go.
func updateGoJSXState(line string, tagKind, elemDepth, braceDepth *int) {
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if ch == '"' || ch == '\'' || ch == '`' {
			i = skipStringLiteral(line, i) - 1
			continue
		}
		if *tagKind == 0 {
			if ch == '<' && i+1 < len(line) {
				next := line[i+1]
				if next == '/' {
					*tagKind = 2
					i++
				} else if next == '>' || (next >= 'a' && next <= 'z') || (next >= 'A' && next <= 'Z') {
					*tagKind = 1
				}
			}
			continue
		}
		if ch == '{' {
			*braceDepth++
			continue
		}
		if ch == '}' {
			if *braceDepth > 0 {
				*braceDepth--
			}
			continue
		}
		if *braceDepth == 0 && ch == '>' {
			if *tagKind == 1 {
				if i == 0 || line[i-1] != '/' {
					*elemDepth++
				}
			} else if *tagKind == 2 {
				if *elemDepth > 0 {
					*elemDepth--
				}
			}
			*tagKind = 0
		}
	}
}
