package lsp

import (
	"fmt"
	"regexp"
	"strings"
)

// shadowDoc is a line-preserving Go translation of a .gox file so `gopls` can provide
// live completion, hover, and go-to-definition even while the user is mid-typing incomplete Go code.
type shadowDoc struct {
	Module    string
	Code      string
	ColDeltas map[int]int // 0-based line -> column shift (shadowCol = goxCol + delta)
}

var (
	reModDecl         = regexp.MustCompile(`^(\s*)mod(\s+)([a-zA-Z_][a-zA-Z0-9_]*)`)
	reExportComp      = regexp.MustCompile(`^(\s*)export\s+component(\s+)([a-zA-Z_][a-zA-Z0-9_]*)\s*\((.*)$`)
	reLocalComp       = regexp.MustCompile(`^(\s*)component(\s+)([a-zA-Z_][a-zA-Z0-9_]*)\s*\((.*)$`)
	reServerFunc      = regexp.MustCompile(`^(\s*)server\s+(func\s.*)$`)
	reAppBlockStart   = regexp.MustCompile(`^\s*app\s*\{`)
	reRoutesStart     = regexp.MustCompile(`^\s*(?:export\s+)?routes(?:\s+([a-zA-Z_][a-zA-Z0-9_]*))?\s*\{`)
	reGuardStmt       = regexp.MustCompile(`^(\s*)guard(\s+)(.*)$`)
	reStateTyped      = regexp.MustCompile(`^(\s*)state(\s+)([a-zA-Z_][a-zA-Z0-9_]*)\s+([^=]+)=\s*(.*)$`)
	reStateInferred   = regexp.MustCompile(`^(\s*)state(\s+)([a-zA-Z_][a-zA-Z0-9_]*)\s*=\s*(.*)$`)
	reDerivedTyped    = regexp.MustCompile(`^(\s*)derived(\s+)([a-zA-Z_][a-zA-Z0-9_]*)\s+([^=]+)=\s*(.*)$`)
	reDerivedInferred = regexp.MustCompile(`^(\s*)derived(\s+)([a-zA-Z_][a-zA-Z0-9_]*)\s*=\s*(.*)$`)
	reDerivedFlow     = regexp.MustCompile(`^(\s*)derived\s+flow(\s+)([a-zA-Z_][a-zA-Z0-9_]*)\s*=\s*(.*)$`)
	reFlowDecl        = regexp.MustCompile(`^(\s*)flow(\s+)([a-zA-Z_][a-zA-Z0-9_]*)\s*=\s*(.*)$`)
	reFromImport      = regexp.MustCompile(`^\s*from\s+"`)
	reGoxStyleImp     = regexp.MustCompile(`"((?:govex|gox)/(?:pkg/)?(styles|runtime|server|router|flow))"`)
	reJSTyped         = regexp.MustCompile(`@js\[([^\]]+)\]\(`)
	reJSUntyped       = regexp.MustCompile(`@js\(`)
)

// buildShadowGo transforms a .gox file into a line-for-line Go file for `gopls`.
// Every Go line preserves its exact line number (and tracks column delta if a prefix changed length).
func buildShadowGo(goxText string) shadowDoc {
	lines := strings.Split(goxText, "\n")
	out := make([]string, len(lines))
	deltas := make(map[int]int)
	modName := "main"

	inStyleBlock := false
	styleParenDepth := 0

	inJSBlock := false
	jsParenDepth := 0

	inHTMLReturn := false
	htmlParenDepth := 0
	inGoBlock := false
	goBlockParenDepth := 0
	inComponent := false
	compBraceDepth := 0
	inAppBlock := false
	appBraceDepth := 0
	inRoutesBlock := false
	routesBraceDepth := 0

	for i, raw := range lines {
		line := raw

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
		if idx := strings.Index(line, "@style("); idx != -1 {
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
					out[i] = stripClosingGoBlockParen(line, prevDepth)
					continue
				}
				// Strip any inline JSX tags inside @go(...) while keeping Go statements & {expr}
				if strings.HasPrefix(trimmed, "<") {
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

			htmlParenDepth += countParenDelta(line)
			if htmlParenDepth <= 0 {
				inHTMLReturn = false
				out[i] = "}"
				continue
			}

			// Extract Go expressions `{expr}` on HTML lines so variables aren't marked unused
			out[i] = extractGoExprStatements(line)
			continue
		}

		// 3. `mod <name>` -> `package <name>`
		if m := reModDecl.FindStringSubmatch(line); m != nil {
			modName = m[3]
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

		// 4. `from "..." use ...` -> comment (resolved by Vex)
		if reFromImport.MatchString(line) {
			out[i] = "// " + line
			continue
		}

		// 5. Rewrite shorthand `govex/styles` / `gox/styles` -> full module path
		if reGoxStyleImp.MatchString(line) {
			line = reGoxStyleImp.ReplaceAllStringFunc(line, func(match string) string {
				sub := reGoxStyleImp.FindStringSubmatch(match)
				if len(sub) >= 3 {
					return fmt.Sprintf(`"github.com/newoxanamerym/GoVex/pkg/%s"`, sub[2])
				}
				return match
			})
			out[i] = line
			continue
		}

		// 6b. `server func Name(...)` -> `func Name(...)` (drop the `server ` prefix, keep columns tracked)
		if m := reServerFunc.FindStringSubmatch(line); m != nil {
			newLine := m[1] + m[2]
			deltas[i] = len(newLine) - len(line)
			out[i] = newLine
			continue
		}

		// 7. Track component scope (`export component Name(...) {` / `component Name(...) {`) -> `func Name(...) {`
		if m := reExportComp.FindStringSubmatch(line); m != nil {
			inComponent = true
			compBraceDepth = countBraceDelta(line)
			newLine := m[1] + "func" + m[2] + m[3] + "(" + m[4]
			deltas[i] = len(newLine) - len(line)
			out[i] = newLine
			continue
		}
		if m := reLocalComp.FindStringSubmatch(line); m != nil {
			inComponent = true
			compBraceDepth = countBraceDelta(line)
			newLine := m[1] + "func" + m[2] + m[3] + "(" + m[4]
			deltas[i] = len(newLine) - len(line)
			out[i] = newLine
			continue
		}

		// 8. `state name = expr` -> `name := expr`
		if m := reStateInferred.FindStringSubmatch(line); m != nil {
			prefixBeforeInit := m[1] + m[3] + " := "
			origBeforeInit := line[:len(line)-len(m[4])]
			deltas[i] = len(prefixBeforeInit) - len(origBeforeInit)
			out[i] = prefixBeforeInit + m[4]
			continue
		}
		if m := reStateTyped.FindStringSubmatch(line); m != nil {
			prefixBeforeInit := m[1] + "var " + m[3] + " " + strings.TrimSpace(m[4]) + " = "
			origBeforeInit := line[:len(line)-len(m[5])]
			deltas[i] = len(prefixBeforeInit) - len(origBeforeInit)
			out[i] = prefixBeforeInit + m[5]
			continue
		}

		// 8b. `derived flow name = expr` / `flow name = expr` and `derived name = expr`
		if m := reDerivedFlow.FindStringSubmatch(line); m != nil {
			prefixBeforeInit := m[1] + m[3] + " := ("
			origBeforeInit := line[:len(line)-len(m[4])]
			deltas[i] = len(prefixBeforeInit) - len(origBeforeInit)
			out[i] = prefixBeforeInit + m[4] + ").Use(nil).Data"
			continue
		}
		if m := reFlowDecl.FindStringSubmatch(line); m != nil {
			prefixBeforeInit := m[1] + m[3] + " := ("
			origBeforeInit := line[:len(line)-len(m[4])]
			deltas[i] = len(prefixBeforeInit) - len(origBeforeInit)
			out[i] = prefixBeforeInit + m[4] + ").Use(nil)"
			continue
		}
		if m := reDerivedInferred.FindStringSubmatch(line); m != nil {
			prefixBeforeInit := m[1] + m[3] + " := "
			origBeforeInit := line[:len(line)-len(m[4])]
			deltas[i] = len(prefixBeforeInit) - len(origBeforeInit)
			out[i] = prefixBeforeInit + m[4]
			continue
		}
		if m := reDerivedTyped.FindStringSubmatch(line); m != nil {
			prefixBeforeInit := m[1] + "var " + m[3] + " " + strings.TrimSpace(m[4]) + " = "
			origBeforeInit := line[:len(line)-len(m[5])]
			deltas[i] = len(prefixBeforeInit) - len(origBeforeInit)
			out[i] = prefixBeforeInit + m[5]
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
			compBraceDepth += countBraceDelta(line)
			if compBraceDepth <= 0 {
				inComponent = false
				compBraceDepth = 0
			}
		}

		// 11. Replace `@js[T](...)` and `@js(...)` on Go lines so `gopls` parses valid Go
		if idx := strings.Index(line, "@js"); idx != -1 {
			if delta := countParenDelta(line[idx:]); delta > 0 {
				inJSBlock = true
				jsParenDepth = delta
			}
			out[i] = sanitizeJSOnGoLine(line)
			continue
		}

		out[i] = line
	}

	return shadowDoc{
		Module:    modName,
		Code:      strings.Join(out, "\n"),
		ColDeltas: deltas,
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

		if strings.Contains(rawExpr, "@js") {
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
