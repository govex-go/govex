package parser

import (
	"fmt"
	"strings"
	"unicode"
)

func (p *parser) parseComponent(exported bool) (*Component, error) {
	line := p.line
	p.readIdent() // consume "component"
	p.skipWhitespaceAndComments()

	name := p.readIdent()
	if name == "" {
		return nil, p.errf("expected component name")
	}
	p.skipWhitespaceAndComments()

	params, err := p.parseParams()
	if err != nil {
		return nil, err
	}
	p.skipWhitespaceAndComments()

	if !p.consume('{') {
		return nil, p.errf("expected '{' to start component %q body", name)
	}

	comp := &Component{
		Exported: exported,
		Name:     name,
		Params:   params,
		Line:     line,
	}
	prevComp := p.activeComp
	p.activeComp = comp
	defer func() { p.activeComp = prevComp }()

	if err := p.parseComponentBody(comp); err != nil {
		return nil, err
	}

	if comp.View == nil {
		return nil, p.errf("component %q is missing a required 'return (...)' HTML view", name)
	}

	return comp, nil
}

func (p *parser) parseParams() ([]Param, error) {
	if !p.consume('(') {
		return nil, p.errf("expected '(' for component parameters")
	}
	raw, err := p.readDelimited('(', ')', componentParams)
	if err != nil {
		return nil, err
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}

	parts := splitTopLevel(raw, ',')
	var params []Param
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		lhs, rhs, hasDefault := splitTopLevelFirst(part, '=')
		if hasDefault && strings.TrimSpace(rhs) == "" {
			return nil, p.errf("expected default value after '=' for parameter %q", strings.TrimSpace(lhs))
		}
		fields := strings.Fields(strings.TrimSpace(lhs))
		if len(fields) == 0 {
			return nil, p.errf("expected parameter name in component signature")
		}
		if len(fields) < 2 {
			// Handles grouped params like `a, b int` by deferring type resolution
			params = append(params, Param{
				Name:    fields[0],
				Default: strings.TrimSpace(rhs),
			})
		} else {
			params = append(params, Param{
				Name:    fields[0],
				Type:    strings.Join(fields[1:], " "),
				Default: strings.TrimSpace(rhs),
			})
		}
	}
	if last := len(params) - 1; last >= 0 && params[last].Type == "" {
		return nil, p.errf("expected type for component parameter %q", params[last].Name)
	}

	// Back-propagate types for grouped params like `(a, b int)`
	for i := len(params) - 2; i >= 0; i-- {
		if params[i].Type == "" {
			params[i].Type = params[i+1].Type
		}
	}
	return params, nil
}

func splitTopLevelFirst(s string, sep byte) (lhs, rhs string, found bool) {
	depth := 0
	var quote byte
	escaped := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if quote != 0 {
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' && quote != '`' {
				escaped = true
				continue
			}
			if ch == quote {
				quote = 0
			}
			continue
		}
		switch ch {
		case '"', '\'', '`':
			quote = ch
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth > 0 {
				depth--
			}
		default:
			if depth == 0 && ch == sep {
				return s[:i], s[i+1:], true
			}
		}
	}
	return s, "", false
}

func (p *parser) parseComponentBody(comp *Component) error {
	var goBuf strings.Builder
	bodyStartLine := p.line
	depth := 0
	comp.PlainGoStart = p.pos
	lastTopLevelLineEnd := p.pos
	finishPlainGo := func(end int) {
		if comp.PlainGoEnd == 0 {
			comp.PlainGoEnd = end
		}
	}
	recordReactiveDecl := func(start int) {
		if comp.PlainGoEnd == 0 {
			comp.ReactiveDecls = append(comp.ReactiveDecls, SourceRange{Start: start, End: p.pos})
			lastTopLevelLineEnd = p.pos
		}
	}

	for !p.eof() {
		ch := p.peek()
		// The loop consumes literals, directives and JSX atomically. Only
		// indentation seen here is safe to change in mixed Go/GoX blocks.
		if ch == '\t' && p.src[p.pos-1] == '\n' {
			comp.BodyTabs = append(comp.BodyTabs, p.pos)
		}
		if comp.PlainGoEnd == 0 && ch == '\n' && depth == 0 {
			lastTopLevelLineEnd = p.pos + 1
		}

		// Handle comments (preserve in GoLogic)
		if strings.HasPrefix(p.src[p.pos:], "//") {
			start := p.pos
			for !p.eof() && p.peek() != '\n' {
				p.advance()
			}
			goBuf.WriteString(p.src[start:p.pos])
			continue
		}
		if strings.HasPrefix(p.src[p.pos:], "/*") {
			start := p.pos
			p.advance()
			p.advance()
			for !p.eof() && !strings.HasPrefix(p.src[p.pos:], "*/") {
				p.advance()
			}
			if !p.eof() {
				p.advance()
				p.advance()
			}
			goBuf.WriteString(p.src[start:p.pos])
			continue
		}

		// Handle string/rune literals so braces/keywords inside them are ignored
		if ch == '"' || ch == '\'' || ch == '`' {
			lit, err := p.readRawGoLiteral()
			if err != nil {
				return err
			}
			goBuf.WriteString(lit)
			continue
		}

		// End of component body
		if ch == '}' {
			if depth == 0 {
				finishPlainGo(p.pos)
				p.advance()
				raw := goBuf.String()
				trimmedLeft := strings.TrimLeftFunc(raw, unicode.IsSpace)
				leadingNewlines := strings.Count(raw[:len(raw)-len(trimmedLeft)], "\n")
				comp.GoLogic = strings.TrimSpace(raw)
				if comp.GoLogic != "" {
					comp.GoLogicLine = bodyStartLine + leadingNewlines
				}
				return nil
			}
			depth--
			goBuf.WriteByte(p.advance())
			continue
		}

		if ch == '{' {
			depth++
			goBuf.WriteByte(p.advance())
			continue
		}

		// Detect @style(...) inside component body
		if ch == '@' && strings.HasPrefix(p.src[p.pos:], "@style") {
			finishPlainGo(lastTopLevelLineEnd)
			startLine := p.line
			sb, err := p.parseStyleBlock()
			if err != nil {
				return err
			}
			comp.Styles = append(comp.Styles, sb)
			for i := startLine; i < p.line; i++ {
				goBuf.WriteByte('\n')
			}
			continue
		}

		// Detect @js(...) or @js[Type](...)
		if ch == '@' && strings.HasPrefix(p.src[p.pos:], "@js") {
			finishPlainGo(lastTopLevelLineEnd)
			hasReturn := looksLikeAssignmentBefore(goBuf.String())
			jsCall, err := p.parseJSCall(hasReturn, false)
			if err != nil {
				return err
			}
			comp.JSCalls = append(comp.JSCalls, jsCall)
			fmt.Fprintf(&goBuf, "__gox_js_%d__", jsCall.ID)
			continue
		}

		// Detect keywords at identifier boundary
		if isIdentStart(ch) {
			wordStart := p.pos
			word := p.readIdent()

			// Top-level `state name [type] = expr`
			if depth == 0 && word == "state" && p.peekIsHorizontalSpace() {
				startLine := p.line
				st, err := p.parseStateDecl()
				if err != nil {
					return err
				}
				comp.States = append(comp.States, st)
				recordReactiveDecl(wordStart)
				for i := startLine; i < p.line; i++ {
					goBuf.WriteByte('\n')
				}
				continue
			}

			// Top-level `derived flow name = expr` or `derived name [type] = expr`
			// Only treat `derived` as a keyword when followed by an identifier (so `derived := 1` still works as plain Go).
			if depth == 0 && word == "derived" && p.peekIsHorizontalSpace() && isIdentStart(p.peekAfterHorizontalSpace()) {
				startLine := p.line
				if p.looksLikeDerivedFlowDecl() {
					p.skipHorizontalSpace()
					p.readIdent() // consume "flow"
					fl, err := p.parseFlowDecl(true, startLine)
					if err != nil {
						return err
					}
					comp.Flows = append(comp.Flows, fl)
				} else {
					d, err := p.parseDerivedDecl()
					if err != nil {
						return err
					}
					comp.Derived = append(comp.Derived, d)
				}
				recordReactiveDecl(wordStart)
				for i := startLine; i < p.line; i++ {
					goBuf.WriteByte('\n')
				}
				continue
			}

			// Top-level `flow name = expr`
			// Only treat `flow` as a keyword when followed by `<ident> = ...` (so `flow := 1` or `flow.Batch(...)` stay valid Go).
			if depth == 0 && word == "flow" && p.looksLikeFlowDecl() {
				startLine := p.line
				fl, err := p.parseFlowDecl(false, startLine)
				if err != nil {
					return err
				}
				comp.Flows = append(comp.Flows, fl)
				recordReactiveDecl(wordStart)
				for i := startLine; i < p.line; i++ {
					goBuf.WriteByte('\n')
				}
				continue
			}

			// `return (<jsx>)` or `return <jsx>`
			if word == "return" {
				savedPos, savedLine := p.pos, p.line
				p.skipWhitespaceAndComments()

				if p.peek() == '<' {
					node, err := p.parseElement()
					if err != nil {
						return err
					}
					if depth == 0 {
						finishPlainGo(wordStart)
						comp.View = node
						comp.Return = ReturnSite{Start: wordStart, End: p.pos}
					} else {
						finishPlainGo(lastTopLevelLineEnd)
						p.nextEarlyID++
						er := EarlyReturn{ID: p.nextEarlyID, View: node, Line: savedLine}
						er.Return = ReturnSite{Start: wordStart, End: p.pos, Depth: depth}
						comp.EarlyReturns = append(comp.EarlyReturns, er)
						fmt.Fprintf(&goBuf, "return __gox_early_%d__", er.ID)
					}
					continue
				}

				if p.peek() == '(' {
					parenPos, parenLine := p.pos, p.line
					p.advance() // consume '('
					p.skipWhitespaceAndComments()
					if p.peek() == '<' {
						node, err := p.parseElement()
						if err != nil {
							return err
						}
						p.skipWhitespaceAndComments()
						if !p.consume(')') {
							return p.errf("expected ')' to close return view")
						}
						if depth == 0 {
							finishPlainGo(wordStart)
							comp.View = node
							comp.Return = ReturnSite{Start: wordStart, End: p.pos}
						} else {
							finishPlainGo(lastTopLevelLineEnd)
							p.nextEarlyID++
							er := EarlyReturn{ID: p.nextEarlyID, View: node, Line: parenLine}
							er.Return = ReturnSite{Start: wordStart, End: p.pos, Depth: depth}
							comp.EarlyReturns = append(comp.EarlyReturns, er)
							fmt.Fprintf(&goBuf, "return __gox_early_%d__", er.ID)
						}
						continue
					}
					// Not a JSX return, restore
					p.pos, p.line = parenPos, parenLine
				}

				// Plain Go `return`
				p.pos, p.line = savedPos, savedLine
				goBuf.WriteString(p.src[wordStart:p.pos])
				continue
			}

			goBuf.WriteString(word)
			continue
		}

		goBuf.WriteByte(p.advance())
	}

	return p.errf("unterminated component %q body: missing '}'", comp.Name)
}

func (p *parser) parseStateDecl() (StateDecl, error) {
	line := p.line
	p.skipHorizontalSpace()
	name := p.readIdent()
	if name == "" {
		return StateDecl{}, p.errf("expected variable name after 'state'")
	}
	p.skipHorizontalSpace()

	// Optional type before '='
	var typ strings.Builder
	for !p.eof() && p.peek() != '=' && p.peek() != '\n' {
		typ.WriteByte(p.advance())
	}
	if !p.consume('=') {
		return StateDecl{}, p.errf("expected '=' in state declaration %q", name)
	}
	p.skipHorizontalSpace()

	initExpr, err := p.readLineExpr()
	if err != nil {
		return StateDecl{}, err
	}
	return StateDecl{
		Name: name,
		Type: strings.TrimSpace(typ.String()),
		Init: strings.TrimSpace(initExpr),
		Line: line,
	}, nil
}

func (p *parser) parseDerivedDecl() (DerivedDecl, error) {
	line := p.line
	p.skipHorizontalSpace()

	var names []string
	for {
		name := p.readIdent()
		if name == "" {
			return DerivedDecl{}, p.errf("expected variable name after 'derived'")
		}
		names = append(names, name)
		p.skipHorizontalSpace()
		if !p.consume(',') {
			break
		}
		p.skipHorizontalSpace()
	}

	// Optional type before '='
	var typ strings.Builder
	for !p.eof() && p.peek() != '=' && p.peek() != '\n' {
		typ.WriteByte(p.advance())
	}
	if !p.consume('=') {
		return DerivedDecl{}, p.errf("expected '=' in derived declaration %q", names[0])
	}
	p.skipHorizontalSpace()

	expr, err := p.readLineExpr()
	if err != nil {
		return DerivedDecl{}, err
	}
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return DerivedDecl{}, p.errf("expected expression after '=' in derived declaration %q", names[0])
	}
	return DerivedDecl{
		Name:  names[0],
		Names: names,
		Type:  strings.TrimSpace(typ.String()),
		Expr:  expr,
		Line:  line,
	}, nil
}

func (p *parser) looksLikeFlowDeclAt(idx int) bool {
	if idx >= len(p.src) || (p.src[idx] != ' ' && p.src[idx] != '\t') {
		return false
	}
	for idx < len(p.src) && (p.src[idx] == ' ' || p.src[idx] == '\t') {
		idx++
	}
	if idx >= len(p.src) || !isIdentStart(p.src[idx]) {
		return false
	}
	for idx < len(p.src) && isIdentPart(p.src[idx]) {
		idx++
	}
	for idx < len(p.src) && (p.src[idx] == ' ' || p.src[idx] == '\t') {
		idx++
	}
	return idx < len(p.src) && p.src[idx] == '=' && (idx+1 >= len(p.src) || p.src[idx+1] != '=')
}

func (p *parser) looksLikeFlowDecl() bool {
	return p.looksLikeFlowDeclAt(p.pos)
}

func (p *parser) looksLikeDerivedFlowDecl() bool {
	idx := p.pos
	if idx >= len(p.src) || (p.src[idx] != ' ' && p.src[idx] != '\t') {
		return false
	}
	for idx < len(p.src) && (p.src[idx] == ' ' || p.src[idx] == '\t') {
		idx++
	}
	if !strings.HasPrefix(p.src[idx:], "flow") {
		return false
	}
	afterFlow := idx + len("flow")
	if afterFlow < len(p.src) && isIdentPart(p.src[afterFlow]) {
		return false
	}
	return p.looksLikeFlowDeclAt(afterFlow)
}

func (p *parser) parseFlowDecl(derived bool, line int) (FlowDecl, error) {
	p.skipHorizontalSpace()
	name := p.readIdent()
	if name == "" {
		return FlowDecl{}, p.errf("expected variable name after 'flow'")
	}
	p.skipHorizontalSpace()
	if !p.consume('=') {
		return FlowDecl{}, p.errf("expected '=' in flow declaration %q", name)
	}
	p.skipHorizontalSpace()
	expr, err := p.readLineExpr()
	if err != nil {
		return FlowDecl{}, err
	}
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return FlowDecl{}, p.errf("expected expression after '=' in flow declaration %q", name)
	}
	return FlowDecl{
		Name:    name,
		Expr:    expr,
		Derived: derived,
		Line:    line,
	}, nil
}

// parseStyleBlock parses `@style(...)`.
func (p *parser) parseStyleBlock() (StyleBlock, error) {
	line := p.line
	if !p.consumeString("@style") {
		return StyleBlock{}, p.errf("expected '@style'")
	}
	p.skipHorizontalSpace()
	if !p.consume('(') {
		return StyleBlock{}, p.errf("expected '(' after '@style'")
	}
	css, err := p.readUntilMatching('(', ')')
	if err != nil {
		return StyleBlock{}, err
	}
	css = strings.TrimSpace(css)
	return StyleBlock{
		CSS:  css,
		Line: line,
	}, nil
}

// parseJSCall parses `@js(...)` or `@js[ReturnType](...)`.
func (p *parser) parseJSCall(hasReturn bool, inlineClient bool) (JSCall, error) {
	line := p.line
	if !p.consumeString("@js") {
		return JSCall{}, p.errf("expected '@js'")
	}

	returnType := ""
	if p.consume('[') {
		raw, err := p.readUntilMatching('[', ']')
		if err != nil {
			return JSCall{}, err
		}
		returnType = strings.TrimSpace(raw)
		if returnType != "" {
			hasReturn = true
		}
	}

	if !p.consume('(') {
		return JSCall{}, p.errf("expected '(' after '@js'")
	}
	code, err := p.readUntilMatching('(', ')')
	if err != nil {
		return JSCall{}, err
	}
	code = strings.TrimSpace(code)
	vars := extractDollarVars(code)

	p.nextJSID++
	return JSCall{
		ID:           p.nextJSID,
		ReturnType:   returnType,
		Code:         code,
		InjectedVars: vars,
		HasReturn:    hasReturn,
		InlineClient: inlineClient,
		Line:         line,
	}, nil
}

// extractDollarVars finds Go variable/expression injections like `$title`, `$err.Error()` inside JS code,
// ignoring `$` inside JS string literals.
func extractDollarVars(js string) []string {
	var vars []string
	seen := make(map[string]bool)

	for i := 0; i < len(js); i++ {
		ch := js[i]
		// Skip JS string literals
		if ch == '"' || ch == '\'' || ch == '`' {
			quote := ch
			i++
			for i < len(js) {
				if js[i] == '\\' {
					i += 2
					continue
				}
				if js[i] == quote {
					break
				}
				i++
			}
			continue
		}

		if ch == '$' && i+1 < len(js) && isIdentStart(js[i+1]) {
			start := i + 1
			j := start
			for j < len(js) {
				if isIdentPart(js[j]) || js[j] == '.' {
					j++
					continue
				}
				// Support simple zero-arg method calls like $err.Error()
				if js[j] == '(' && j+1 < len(js) && js[j+1] == ')' {
					j += 2
					continue
				}
				break
			}
			expr := js[start:j]
			if expr != "" && !seen[expr] {
				seen[expr] = true
				vars = append(vars, expr)
			}
			i = j - 1
		}
	}
	return vars
}

// looksLikeAssignmentBefore checks if the trimmed Go buffer ends with `:=`, `=`, or `return`.
func looksLikeAssignmentBefore(buf string) bool {
	trimmed := strings.TrimSpace(buf)
	return strings.HasSuffix(trimmed, ":=") ||
		strings.HasSuffix(trimmed, "=") ||
		strings.HasSuffix(trimmed, "return")
}

func splitTopLevel(s string, sep byte) []string {
	var out []string
	depth := 0
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '"' || s[i] == '\'' || s[i] == '`' {
			// Skip string and rune literals so "http://x" or "/*" are not comments.
			quote := s[i]
			j := i + 1
			for j < len(s) && s[j] != quote {
				if quote != '`' && s[j] == '\\' {
					j++
				}
				j++
			}
			i = j
			continue
		}
		if s[i] == '/' && i+1 < len(s) {
			if s[i+1] == '/' {
				nl := strings.IndexByte(s[i:], '\n')
				if nl < 0 {
					i = len(s)
					continue
				}
				i += nl
				continue
			}
			if s[i+1] == '*' {
				end := strings.Index(s[i+2:], "*/")
				if end < 0 {
					i = len(s)
					continue
				}
				i += end + 3
				continue
			}
		}
		switch s[i] {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth > 0 {
				depth--
			}
		case sep:
			if depth == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	out = append(out, s[start:])
	return out
}
