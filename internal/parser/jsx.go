package parser

import (
	"strings"
	"unicode"
)

// parseElement parses `<Tag attr=...>...</Tag>` or `<Tag ... />`.
func (p *parser) parseElement() (*ElementNode, error) {
	start := p.pos
	line := p.line
	if !p.consume('<') {
		return nil, p.errf("expected '<' to start HTML/JSX element")
	}

	if p.peek() == '>' {
		p.advance()
		el := &ElementNode{
			Start:     start,
			OpenClose: p.pos - 1,
			Line:      line,
		}
		children, err := p.parseChildren(el)
		if err != nil {
			return nil, err
		}
		el.Children, el.End, el.EndLine = children, p.pos, p.line
		return el, nil
	}

	tag := p.readTagName()
	if tag == "" {
		return nil, p.errf("expected tag name after '<'")
	}

	el := &ElementNode{
		Start:       start,
		Tag:         tag,
		IsComponent: isComponentTag(tag),
		Line:        line,
	}

	// Parse attributes
	for {
		p.skipWhitespaceAndComments()
		if p.eof() {
			return nil, p.errf("unterminated opening tag <%s>", tag)
		}
		if p.consumeString("/>") {
			el.OpenClose, el.End, el.EndLine = p.pos-2, p.pos, p.line
			el.SelfClosing = true
			return el, nil
		}
		if p.consume('>') {
			el.OpenClose = p.pos - 1
			break
		}
		attrStart := p.pos
		attr, err := p.parseAttr()
		if err != nil {
			return nil, err
		}
		attr.Start, attr.End = attrStart, p.pos
		if attr.Kind == AttrBool {
			attr.End = attrStart + len(attr.Name)
		}
		el.Attrs = append(el.Attrs, attr)
	}

	// Parse children until </Tag>
	children, err := p.parseChildren(el)
	if err != nil {
		return nil, err
	}
	el.Children, el.End, el.EndLine = children, p.pos, p.line
	return el, nil
}

func (p *parser) parseAttr() (Attr, error) {
	line := p.line
	name := p.readAttrName()
	if name == "" {
		return Attr{}, p.errf("expected attribute name")
	}
	p.skipWhitespaceAndComments()

	if !p.consume('=') {
		return Attr{Name: name, Kind: AttrBool, Line: line}, nil
	}
	p.skipWhitespaceAndComments()

	if p.peek() == '"' {
		val, err := p.readQuotedString()
		if err != nil {
			return Attr{}, err
		}
		return Attr{Name: name, Kind: AttrString, Value: val, Line: line}, nil
	}

	if p.consume('{') {
		p.skipWhitespaceAndComments()
		if strings.HasPrefix(p.src[p.pos:], "@js") {
			jsCall, err := p.parseJSCall(false, true)
			if err != nil {
				return Attr{}, err
			}
			p.skipWhitespaceAndComments()
			if !p.consume('}') {
				return Attr{}, p.errf("expected '}' after @js(...) attribute")
			}
			if p.activeComp != nil {
				p.activeComp.JSCalls = append(p.activeComp.JSCalls, jsCall)
			}
			return Attr{
				Name:   name,
				Kind:   AttrJS,
				Value:  jsCall.Code,
				JSCall: &jsCall,
				Line:   line,
			}, nil
		}

		expr, err := p.readUntilMatching('{', '}')
		if err != nil {
			return Attr{}, err
		}
		return Attr{Name: name, Kind: AttrExpr, Value: strings.TrimSpace(expr), Line: line}, nil
	}

	return Attr{}, p.errf("expected '\"' or '{' for attribute %q value", name)
}

func (p *parser) parseRawTextChildren(el *ElementNode, closingTag string) ([]Node, error) {
	textStart := p.pos
	textLine := p.line
	endPrefix := "</" + closingTag
	for !p.eof() {
		if strings.HasPrefix(p.src[p.pos:], endPrefix) {
			afterPrefix := p.pos + len(endPrefix)
			// Only treat as closing tag when followed by whitespace or '>'.
			if afterPrefix < len(p.src) && (p.src[afterPrefix] == '>' || unicode.IsSpace(rune(p.src[afterPrefix]))) {
				textEnd := p.pos
				el.Close = p.pos
				for p.pos < afterPrefix {
					p.advance()
				}
				p.skipWhitespaceAndComments()
				if !p.consume('>') {
					return nil, p.errf("expected '>' after '</%s'", closingTag)
				}
				raw := p.src[textStart:textEnd]
				if raw == "" {
					return nil, nil
				}
				return []Node{&TextNode{Text: raw, Line: textLine}}, nil
			}
		}
		p.advance()
	}
	return nil, p.errf("unterminated <%s> element, expected </%s>", closingTag, closingTag)
}

func (p *parser) parseChildren(el *ElementNode) ([]Node, error) {
	closingTag := el.Tag
	if closingTag == "style" || closingTag == "script" {
		return p.parseRawTextChildren(el, closingTag)
	}
	var children []Node

	for !p.eof() {
		// Check for closing tag </closingTag> (or </> for fragments where closingTag == "")
		if strings.HasPrefix(p.src[p.pos:], "</") {
			el.Close = p.pos
			p.advance()
			p.advance()
			endTag := p.readTagName()
			p.skipWhitespaceAndComments()
			if !p.consume('>') {
				return nil, p.errf("expected '>' after '</%s'", endTag)
			}
			if endTag != closingTag {
				if closingTag == "" {
					return nil, p.errf("mismatched closing tag </%s>, expected </>", endTag)
				}
				return nil, p.errf("mismatched closing tag </%s>, expected </%s>", endTag, closingTag)
			}
			return children, nil
		}

		// HTML comment <!-- ... -->
		if strings.HasPrefix(p.src[p.pos:], "<!--") {
			el.Comments = append(el.Comments, p.pos)
			p.advance()
			p.advance()
			p.advance()
			p.advance()
			for !p.eof() && !strings.HasPrefix(p.src[p.pos:], "-->") {
				p.advance()
			}
			if !p.eof() {
				p.advance()
				p.advance()
				p.advance()
			}
			continue
		}

		// Nested element
		if p.peek() == '<' {
			child, err := p.parseElement()
			if err != nil {
				return nil, err
			}
			children = append(children, child)
			continue
		}

		// Embedded Go block: @go(...)
		if strings.HasPrefix(p.src[p.pos:], "@go") {
			gb, err := p.parseGoBlock()
			if err != nil {
				return nil, err
			}
			children = append(children, gb)
			continue
		}

		// Expression interpolation {expr} or {@go(...)}
		if p.peek() == '{' {
			start := p.pos
			line := p.line
			p.advance()
			savedPos, savedLine := p.pos, p.line
			p.skipWhitespaceAndComments()
			// A comment-only child has no value to render. Keep its offset for govex fmt.
			if p.peek() == '}' && strings.TrimSpace(p.src[savedPos:p.pos]) != "" {
				el.Comments = append(el.Comments, start)
				p.advance()
				continue
			}
			if strings.HasPrefix(p.src[p.pos:], "@go") {
				gb, err := p.parseGoBlock()
				if err != nil {
					return nil, err
				}
				p.skipWhitespaceAndComments()
				if !p.consume('}') {
					return nil, p.errf("expected '}' after {@go(...)}")
				}
				gb.BracedStart, gb.BracedEnd = start, p.pos-1
				children = append(children, gb)
				continue
			}
			p.pos, p.line = savedPos, savedLine
			expr, err := p.readUntilMatching('{', '}')
			if err != nil {
				return nil, err
			}
			children = append(children, &ExprNode{Start: start, Expr: strings.TrimSpace(expr), Line: line})
			continue
		}

		// Literal text until '<', '{', '@go', or '}' (when inside a block)
		line := p.line
		text := p.readJSXText(closingTag == "")
		if normalized := normalizeJSXText(text); normalized != "" {
			children = append(children, &TextNode{Text: normalized, Line: line})
		}
	}

	if closingTag != "" {
		return nil, p.errf("unclosed tag <%s>", closingTag)
	}
	return nil, p.errf("unclosed control flow block: missing '}'")
}

// parseGoBlock parses `@go(...)` inside HTML/JSX.
// Inside `@go(...)`, arbitrary Go code is preserved verbatim and any embedded `<Tag>...</Tag>`
// is parsed as an ElementNode segment.
func (p *parser) parseGoBlock() (*GoBlockNode, error) {
	start := p.pos
	line := p.line
	if !p.consumeString("@go") {
		return nil, p.errf("expected '@go'")
	}
	p.skipHorizontalSpace()
	if !p.consume('(') {
		return nil, p.errf("expected '(' after '@go'")
	}

	gb := &GoBlockNode{Line: line, Start: start}
	var codeBuf strings.Builder
	parenDepth := 1

	flushCode := func() {
		if codeBuf.Len() > 0 {
			gb.Segments = append(gb.Segments, GoSegment{Code: codeBuf.String()})
			codeBuf.Reset()
		}
	}

	for !p.eof() {
		ch := p.peek()

		// Preserve Go comments
		if strings.HasPrefix(p.src[p.pos:], "//") {
			start := p.pos
			for !p.eof() && p.peek() != '\n' {
				p.advance()
			}
			codeBuf.WriteString(p.src[start:p.pos])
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
			codeBuf.WriteString(p.src[start:p.pos])
			continue
		}

		// Preserve Go string/rune literals
		if ch == '"' || ch == '\'' || ch == '`' {
			lit, err := p.readRawGoLiteral()
			if err != nil {
				return nil, err
			}
			codeBuf.WriteString(lit)
			continue
		}

		if ch == '(' {
			parenDepth++
			codeBuf.WriteByte(p.advance())
			continue
		}
		if ch == ')' {
			parenDepth--
			p.advance()
			if parenDepth == 0 {
				flushCode()
				gb.End = p.pos
				return gb, nil
			}
			codeBuf.WriteByte(')')
			continue
		}

		// Support nested `@go(...)` inside `@go(...)` by flattening its segments.
		if strings.HasPrefix(p.src[p.pos:], "@go") {
			flushCode()
			nested, err := p.parseGoBlock()
			if err != nil {
				return nil, err
			}
			gb.Segments = append(gb.Segments, nested.Segments...)
			continue
		}

		// Detect embedded JSX element `<Tag...>` or fragment `<>` vs Go `<` comparison operator:
		// A JSX element starts with `<` followed immediately by an ASCII letter or `>`,
		// and is preceded by whitespace/start/`{`/`(`/`:`/`;` (not an identifier, number, `)`, `]`).
		if ch == '<' && p.looksLikeJSXStart(codeBuf.String()) {
			flushCode()
			el, err := p.parseElement()
			if err != nil {
				return nil, err
			}
			gb.Segments = append(gb.Segments, GoSegment{Element: el})
			continue
		}

		codeBuf.WriteByte(p.advance())
	}

	return nil, p.errf("unterminated @go(...) block: missing ')'")
}

// looksLikeJSXStart distinguishes `<li ...>` from Go comparisons like `i < n` or channel `<-`.
func (p *parser) looksLikeJSXStart(precedingCode string) bool {
	if p.pos+1 >= len(p.src) {
		return false
	}
	next := p.src[p.pos+1]
	if next != '>' && !((next >= 'a' && next <= 'z') || (next >= 'A' && next <= 'Z')) {
		return false
	}
	// If preceded by a newline (new statement line), `<Tag` is a JSX element (not a Go `<` comparison).
	trailingWS := precedingCode[len(strings.TrimRight(precedingCode, " \t\r\n")):]
	if strings.Contains(trailingWS, "\n") {
		return true
	}
	trimmed := strings.TrimRight(precedingCode, " \t\r\n")
	if trimmed == "" {
		return true
	}
	last := trimmed[len(trimmed)-1]
	switch last {
	case '{', '}', ';', ':', '(', ',':
		return true
	}
	return false
}

func (p *parser) readJSXText(stopAtRightBrace bool) string {
	start := p.pos
	for !p.eof() {
		ch := p.peek()
		if ch == '<' || ch == '{' {
			break
		}
		if ch == '@' && strings.HasPrefix(p.src[p.pos:], "@go") {
			break
		}
		if stopAtRightBrace && ch == '}' {
			break
		}
		p.advance()
	}
	return p.src[start:p.pos]
}

// normalizeJSXText collapses runs of whitespace to single spaces while preserving
// inline leading/trailing spaces (e.g. `{a} / {b} terminées`) and trimming pure-indentation newlines.
func normalizeJSXText(s string) string {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return ""
	}

	// Preserve a single leading space only if leading whitespace has no newline (inline text after `{expr}` or `<tag>`)
	leadWS := s[:len(s)-len(strings.TrimLeftFunc(s, unicode.IsSpace))]
	trailWS := s[len(strings.TrimRightFunc(s, unicode.IsSpace)):]

	var b strings.Builder
	if leadWS != "" && !strings.Contains(leadWS, "\n") {
		b.WriteByte(' ')
	}

	inSpace := false
	for _, r := range trimmed {
		if unicode.IsSpace(r) {
			if !inSpace {
				b.WriteByte(' ')
				inSpace = true
			}
		} else {
			b.WriteRune(r)
			inSpace = false
		}
	}

	if trailWS != "" && !strings.Contains(trailWS, "\n") {
		b.WriteByte(' ')
	}
	return b.String()
}

// isComponentTag returns true for `<Card>` or qualified `<ui.Card>`.
func isComponentTag(tag string) bool {
	if tag == "" {
		return false
	}
	if idx := strings.LastIndexByte(tag, '.'); idx != -1 && idx+1 < len(tag) {
		return unicode.IsUpper(rune(tag[idx+1]))
	}
	return unicode.IsUpper(rune(tag[0]))
}
