package parser

import (
	"fmt"
	"strings"
)

// Parse parses a .gox source string into an AST File.
func Parse(src string) (*File, error) {
	p := &parser{
		src:  src,
		line: 1,
	}
	return p.parseFile()
}

type parser struct {
	src         string
	pos         int
	line        int
	nextJSID    int
	nextEarlyID int
	activeComp  *Component
}

func (p *parser) parseFile() (*File, error) {
	file := &File{}
	seenDecl := false

	for {
		p.skipWhitespaceAndComments()
		if p.eof() {
			break
		}

		if p.peek() == '@' && strings.HasPrefix(p.src[p.pos:], "@style") {
			sb, err := p.parseStyleBlock()
			if err != nil {
				return nil, err
			}
			file.Styles = append(file.Styles, sb)
			continue
		}

		start := p.pos
		kw := p.peekIdent()
		switch kw {
		case "mod":
			p.readIdent()
			p.skipWhitespaceAndComments()
			name := p.readIdent()
			if name == "" {
				return nil, p.errf("expected module name after 'mod'")
			}
			if file.Module != "" {
				return nil, p.errf("duplicate 'mod' declaration")
			}
			file.Module = name

		case "from":
			if seenDecl {
				return nil, p.errf("imports ('from' / 'import') must appear before top-level Go declarations and components")
			}
			imp, err := p.parseGoxImport()
			if err != nil {
				return nil, err
			}
			file.GoxImports = append(file.GoxImports, imp)

		case "import":
			if seenDecl {
				return nil, p.errf("imports ('from' / 'import') must appear before top-level Go declarations and components")
			}
			imps, err := p.parseGoImports()
			if err != nil {
				return nil, err
			}
			file.GoImports = append(file.GoImports, imps...)

		case "type", "const", "var", "func":
			if file.Module == "" {
				return nil, p.errf("missing 'mod <name>' before top-level %q declaration", kw)
			}
			seenDecl = true
			decl, err := p.parseGoDecl(kw)
			if err != nil {
				return nil, err
			}
			file.GoDecls = append(file.GoDecls, decl)

		case "server":
			if file.Module == "" {
				return nil, p.errf("missing 'mod <name>' before top-level %q declaration", kw)
			}
			seenDecl = true
			p.readIdent() // consume "server"
			p.skipWhitespaceAndComments()
			if p.peekIdent() != "func" {
				return nil, p.errf("expected 'func' after 'server', got %q", p.peekIdent())
			}
			decl, err := p.parseGoDecl("func")
			if err != nil {
				return nil, err
			}
			file.ServerFuncs = append(file.ServerFuncs, decl)

		case "app":
			if file.App != nil {
				return nil, p.errf("duplicate 'app' configuration block")
			}
			seenDecl = true
			appCfg, err := p.parseAppBlock()
			if err != nil {
				return nil, err
			}
			appCfg.Start, appCfg.End = start, p.pos
			file.App = appCfg

		case "routes":
			seenDecl = true
			rb, err := p.parseRouteBlock(false)
			if err != nil {
				return nil, err
			}
			rb.Start, rb.End = start, p.pos
			file.Routes = append(file.Routes, rb)

		case "export":
			seenDecl = true
			p.readIdent()
			p.skipWhitespaceAndComments()
			switch p.peekIdent() {
			case "component":
				comp, err := p.parseComponent(true)
				if err != nil {
					return nil, err
				}
				file.Components = append(file.Components, comp)
			case "routes":
				rb, err := p.parseRouteBlock(true)
				if err != nil {
					return nil, err
				}
				rb.Start, rb.End = start, p.pos
				file.Routes = append(file.Routes, rb)
			default:
				return nil, p.errf("expected 'component' or 'routes' after 'export', got %q", p.peekIdent())
			}

		case "component":
			seenDecl = true
			comp, err := p.parseComponent(false)
			if err != nil {
				return nil, err
			}
			file.Components = append(file.Components, comp)

		default:
			return nil, p.errf("unexpected top-level token %q", kw)
		}
	}

	if file.Module == "" {
		return nil, fmt.Errorf("missing required 'mod <name>' declaration")
	}

	return file, nil
}

func (p *parser) parseGoDecl(kw string) (GoDecl, error) {
	startLine := p.line
	startPos := p.pos

	braceDepth := 0
	parenDepth := 0
	bracketDepth := 0
	sawBodyBrace := false
	var lastNonSpace byte

	isContChar := func(b byte) bool {
		switch b {
		case '=', ',', '+', '-', '*', '/', '%', '&', '|', '^', '!', ':', '.', '<', '>':
			return true
		default:
			return false
		}
	}

	for !p.eof() {
		ch := p.peek()
		if ch == '"' || ch == '\'' || ch == '`' {
			if _, err := p.readRawGoLiteral(); err != nil {
				return GoDecl{}, err
			}
			lastNonSpace = '"'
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
			closed := false
			for !p.eof() {
				if strings.HasPrefix(p.src[p.pos:], "*/") {
					p.advance()
					p.advance()
					closed = true
					break
				}
				p.advance()
			}
			if !closed {
				return GoDecl{}, p.errf("unterminated block comment in top-level %s declaration", kw)
			}
			continue
		}

		if braceDepth == 0 && parenDepth == 0 && bracketDepth == 0 {
			if kw == "func" {
				if sawBodyBrace {
					// Peek past horizontal spaces to see if `{` follows (e.g. `func() struct{...} {`)
					i := p.pos
					for i < len(p.src) && (p.src[i] == ' ' || p.src[i] == '\t' || p.src[i] == '\r') {
						i++
					}
					if i >= len(p.src) || p.src[i] != '{' {
						break
					}
				}
			} else {
				if ch == ';' {
					p.advance()
					break
				}
				if ch == '\n' && lastNonSpace != 0 && !isContChar(lastNonSpace) {
					break
				}
			}
		}

		p.advance()
		switch ch {
		case '{':
			braceDepth++
			if parenDepth == 0 && bracketDepth == 0 {
				sawBodyBrace = true
			}
		case '}':
			if braceDepth > 0 {
				braceDepth--
			}
		case '(':
			parenDepth++
		case ')':
			if parenDepth > 0 {
				parenDepth--
			}
		case '[':
			bracketDepth++
		case ']':
			if bracketDepth > 0 {
				bracketDepth--
			}
		}
		if ch != ' ' && ch != '\t' && ch != '\r' && ch != '\n' {
			lastNonSpace = ch
		}
	}

	if kw == "func" && !sawBodyBrace {
		return GoDecl{}, p.errf("unterminated top-level func declaration")
	}
	if braceDepth > 0 || parenDepth > 0 || bracketDepth > 0 {
		return GoDecl{}, p.errf("unterminated top-level %s declaration", kw)
	}

	return GoDecl{
		Code: strings.TrimSpace(p.src[startPos:p.pos]),
		Line: startLine,
	}, nil
}
