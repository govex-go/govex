package parser

import (
	"fmt"
	"strings"
	"unicode"
)

// --- Low-level lexer helpers ---

func (p *parser) eof() bool {
	return p.pos >= len(p.src)
}

func (p *parser) peek() byte {
	if p.eof() {
		return 0
	}
	return p.src[p.pos]
}

func (p *parser) peekIsHorizontalSpace() bool {
	if p.eof() {
		return false
	}
	ch := p.src[p.pos]
	return ch == ' ' || ch == '\t'
}

func (p *parser) advance() byte {
	ch := p.src[p.pos]
	p.pos++
	if ch == '\n' {
		p.line++
	}
	return ch
}

func (p *parser) consume(ch byte) bool {
	if !p.eof() && p.src[p.pos] == ch {
		p.advance()
		return true
	}
	return false
}

func (p *parser) consumeString(s string) bool {
	if strings.HasPrefix(p.src[p.pos:], s) {
		for i := 0; i < len(s); i++ {
			p.advance()
		}
		return true
	}
	return false
}

func (p *parser) skipHorizontalSpace() {
	for !p.eof() && (p.peek() == ' ' || p.peek() == '\t') {
		p.advance()
	}
}

func (p *parser) peekAfterHorizontalSpace() byte {
	i := p.pos
	for i < len(p.src) && (p.src[i] == ' ' || p.src[i] == '\t') {
		i++
	}
	if i >= len(p.src) {
		return 0
	}
	return p.src[i]
}

func (p *parser) skipWhitespaceAndComments() {
	for !p.eof() {
		ch := p.peek()
		if unicode.IsSpace(rune(ch)) {
			p.advance()
			continue
		}
		if strings.HasPrefix(p.src[p.pos:], "//") {
			for !p.eof() && p.peek() != '\n' {
				p.advance()
			}
			continue
		}
		if strings.HasPrefix(p.src[p.pos:], "/*") {
			p.advance()
			p.advance()
			for !p.eof() && !strings.HasPrefix(p.src[p.pos:], "*/") {
				p.advance()
			}
			if !p.eof() {
				p.advance()
				p.advance()
			}
			continue
		}
		break
	}
}

func isIdentStart(ch byte) bool {
	r := rune(ch)
	return unicode.IsLetter(r) || r == '_'
}

func isIdentPart(ch byte) bool {
	r := rune(ch)
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}

func (p *parser) peekIdent() string {
	start := p.pos
	i := start
	if i < len(p.src) && isIdentStart(p.src[i]) {
		i++
		for i < len(p.src) && isIdentPart(p.src[i]) {
			i++
		}
	}
	return p.src[start:i]
}

func (p *parser) readIdent() string {
	start := p.pos
	if !p.eof() && isIdentStart(p.peek()) {
		p.advance()
		for !p.eof() && isIdentPart(p.peek()) {
			p.advance()
		}
	}
	return p.src[start:p.pos]
}

func (p *parser) readTagName() string {
	start := p.pos
	for !p.eof() {
		ch := p.peek()
		if isIdentPart(ch) || ch == '-' || ch == '.' {
			p.advance()
		} else {
			break
		}
	}
	return p.src[start:p.pos]
}

func (p *parser) readAttrName() string {
	start := p.pos
	for !p.eof() {
		ch := p.peek()
		if isIdentPart(ch) || ch == '-' || ch == ':' {
			p.advance()
		} else {
			break
		}
	}
	return p.src[start:p.pos]
}

func (p *parser) readQuotedString() (string, error) {
	if !p.consume('"') {
		return "", p.errf("expected quoted string")
	}
	var b strings.Builder
	for !p.eof() {
		ch := p.advance()
		if ch == '"' {
			return b.String(), nil
		}
		if ch == '\\' && !p.eof() {
			next := p.advance()
			switch next {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case 'r':
				b.WriteByte('\r')
			default:
				// \\, \", and unknown escapes keep the escaped byte.
				b.WriteByte(next)
			}
			continue
		}
		if ch == '\n' {
			return "", p.errf("unterminated string literal")
		}
		b.WriteByte(ch)
	}
	return "", p.errf("unterminated string literal")
}

func (p *parser) readRawGoLiteral() (string, error) {
	quote := p.advance()
	var b strings.Builder
	b.WriteByte(quote)
	for !p.eof() {
		ch := p.advance()
		b.WriteByte(ch)
		if ch == quote {
			return b.String(), nil
		}
		if quote != '`' && ch == '\\' && !p.eof() {
			b.WriteByte(p.advance())
		}
	}
	return "", p.errf("unterminated literal starting with %c", quote)
}

func (p *parser) readLineExpr() (string, error) {
	var b strings.Builder
	depth := 0
	for !p.eof() {
		ch := p.peek()
		if ch == '\n' && depth == 0 {
			break
		}
		if ch == '"' || ch == '\'' || ch == '`' {
			lit, err := p.readRawGoLiteral()
			if err != nil {
				return "", err
			}
			b.WriteString(lit)
			continue
		}
		if strings.HasPrefix(p.src[p.pos:], "//") && depth == 0 {
			break
		}
		if ch == '(' || ch == '[' || ch == '{' {
			depth++
		} else if (ch == ')' || ch == ']' || ch == '}') && depth > 0 {
			depth--
		}
		b.WriteByte(p.advance())
	}
	return b.String(), nil
}

// readComment consumes a `//` or `/* */` comment at the current position and
// returns its text. ok is false when no comment starts here.
func (p *parser) readComment() (text string, ok bool) {
	rest := p.src[p.pos:]
	var n int
	switch {
	case strings.HasPrefix(rest, "//"):
		n = strings.IndexByte(rest, '\n')
		if n < 0 {
			n = len(rest)
		}
	case strings.HasPrefix(rest, "/*"):
		end := strings.Index(rest[2:], "*/")
		if end < 0 {
			n = len(rest)
		} else {
			n = end + 4
		}
	default:
		return "", false
	}
	for i := 0; i < n; i++ {
		p.advance()
	}
	return rest[:n], true
}

func (p *parser) readUntilMatching(open, closeCh byte) (string, error) {
	return p.readDelimited(open, closeCh, true)
}

func (p *parser) readDelimited(open, closeCh byte, keepComments bool) (string, error) {
	var b strings.Builder
	depth := 1
	for !p.eof() {
		ch := p.peek()
		if ch == '/' {
			if text, ok := p.readComment(); ok {
				if keepComments {
					b.WriteString(text)
				} else {
					b.WriteByte(' ')
					b.WriteString(strings.Repeat("\n", strings.Count(text, "\n")))
				}
				continue
			}
		}
		if ch == '"' || ch == '\'' || ch == '`' {
			lit, err := p.readRawGoLiteral()
			if err != nil {
				return "", err
			}
			b.WriteString(lit)
			continue
		}
		if ch == open {
			depth++
			b.WriteByte(p.advance())
			continue
		}
		if ch == closeCh {
			depth--
			p.advance()
			if depth == 0 {
				return b.String(), nil
			}
			b.WriteByte(closeCh)
			continue
		}
		b.WriteByte(p.advance())
	}
	column := p.pos - strings.LastIndexByte(p.src[:p.pos], '\n')
	return "", p.errf("column %d: unexpected EOF, expected %q", column, closeCh)
}

func (p *parser) errf(format string, args ...any) error {
	return fmt.Errorf("line %d: %s", p.line, fmt.Sprintf(format, args...))
}
