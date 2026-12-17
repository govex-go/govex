package modfile

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/newoxanamerym/GoVex/internal/diag"
)

// Parse parses the contents of a _mod.gox file and validates alias keys (E010-E013).
func Parse(src string) (*ModFile, error) {
	return ParseWithName(FileName, src)
}

// ParseWithName parses a _mod.gox file using fileName for diagnostic locations.
func ParseWithName(fileName, src string) (*ModFile, error) {
	p := &modParser{file: fileName, src: src, line: 1, col: 1}
	mf := &ModFile{
		FileName: fileName,
		Aliases:  make(map[string]string),
	}

	var errs diag.List
	var seenMap, seenPkg bool

	for {
		if err := p.skipWhitespaceAndComments(); err != nil {
			return nil, err
		}
		if p.eof() {
			break
		}

		blockLine := p.line
		kw := p.readIdent()
		if kw != "map" && kw != "pkg" {
			return nil, p.errf("expected 'map' or 'pkg' block, got %q", kw)
		}
		if kw == "map" {
			if seenMap {
				return nil, p.errf("duplicate 'map' block")
			}
			seenMap = true
		} else {
			if seenPkg {
				return nil, p.errf("duplicate 'pkg' block")
			}
			seenPkg = true
		}

		if err := p.skipWhitespaceAndComments(); err != nil {
			return nil, err
		}
		if !p.consume('{') {
			return nil, p.errf("expected '{' after %q", kw)
		}

		if kw == "map" {
			if err := p.parseMapBlock(mf, &errs); err != nil {
				return nil, err
			}
		} else {
			if err := p.parsePkgBlock(mf, blockLine, &errs); err != nil {
				return nil, err
			}
		}
	}

	if errs.HasErrors() {
		return nil, errs
	}
	return mf, nil
}

func (p *modParser) parseBlockEntry(blockName string) (key string, line, col int, val string, valCol int, done bool, err error) {
	if err := p.skipWhitespaceAndComments(); err != nil {
		return "", 0, 0, "", 0, false, err
	}
	if p.eof() {
		return "", 0, 0, "", 0, false, p.errf("unterminated %q block: missing '}'", blockName)
	}
	if p.consume('}') {
		return "", 0, 0, "", 0, true, nil
	}

	line, col = p.line, p.col
	key = p.readIdent()
	if key == "" {
		return "", 0, 0, "", 0, false, p.errf("expected identifier in %s block", blockName)
	}
	if err := p.skipWhitespaceAndComments(); err != nil {
		return "", 0, 0, "", 0, false, err
	}
	if !p.consumeString("->") {
		return "", 0, 0, "", 0, false, p.errf("expected '->' after %q", key)
	}
	if err := p.skipWhitespaceAndComments(); err != nil {
		return "", 0, 0, "", 0, false, err
	}
	valCol = p.col
	val, err = p.readQuotedString()
	if err != nil {
		return "", 0, 0, "", 0, false, err
	}
	if err := p.skipWhitespaceAndComments(); err != nil {
		return "", 0, 0, "", 0, false, err
	}
	p.consume(',')
	p.consume(';')
	return key, line, col, val, valCol, false, nil
}

func (p *modParser) parseMapBlock(mf *ModFile, errs *diag.List) error {
	definedLine := make(map[string]int)
	for {
		alias, aliasLine, aliasCol, target, targetCol, done, err := p.parseBlockEntry("map")
		if err != nil {
			return err
		}
		if done {
			return nil
		}
		if d := validateAliasKey(mf.FileName, alias, aliasLine, aliasCol, definedLine); d != nil {
			*errs = append(*errs, *d)
		} else {
			definedLine[alias] = aliasLine
			mf.Aliases[alias] = target
		}
		mf.Entries = append(mf.Entries, Entry{
			Alias:     alias,
			Target:    target,
			Line:      aliasLine,
			Col:       aliasCol,
			TargetCol: targetCol,
		})
	}
}

func (p *modParser) parsePkgBlock(mf *ModFile, blockLine int, errs *diag.List) error {
	meta := &PkgMeta{Line: blockLine}
	seenKeys := make(map[string]int)

	for {
		key, keyLine, keyCol, val, valCol, done, err := p.parseBlockEntry("pkg")
		if err != nil {
			return err
		}
		if done {
			break
		}
		if prev, dup := seenKeys[key]; dup {
			*errs = append(*errs, diag.Diagnostic{
				File:     mf.FileName,
				Line:     keyLine,
				Col:      keyCol,
				Code:     "E014",
				Severity: diag.Error,
				Message:  fmt.Sprintf("duplicate pkg field %q (already defined at line %d)", key, prev),
			})
			continue
		}
		seenKeys[key] = keyLine
		switch key {
		case "name":
			meta.Name = val
		case "version":
			meta.Version = val
		case "entry":
			meta.Entry = val
			meta.EntryCol = valCol
		default:
			*errs = append(*errs, diag.Diagnostic{
				File:     mf.FileName,
				Line:     keyLine,
				Col:      keyCol,
				Code:     "E015",
				Severity: diag.Error,
				Message:  fmt.Sprintf("unknown pkg field %q (allowed: name, version, entry)", key),
			})
		}
	}

	if strings.TrimSpace(meta.Entry) == "" {
		*errs = append(*errs, diag.Diagnostic{
			File:     mf.FileName,
			Line:     blockLine,
			Col:      1,
			Code:     "E016",
			Severity: diag.Error,
			Message:  "pkg block requires an 'entry' field (e.g. entry -> \"./index.gox\")",
		})
	}
	mf.Pkg = meta
	return nil
}

type modParser struct {
	file string
	src  string
	pos  int
	line int
	col  int
}

func (p *modParser) eof() bool {
	return p.pos >= len(p.src)
}

func (p *modParser) peek() byte {
	if p.eof() {
		return 0
	}
	return p.src[p.pos]
}

func (p *modParser) advance() byte {
	ch := p.src[p.pos]
	p.pos++
	if ch == '\n' {
		p.line++
		p.col = 1
	} else {
		p.col++
	}
	return ch
}

func (p *modParser) consume(ch byte) bool {
	if !p.eof() && p.src[p.pos] == ch {
		p.advance()
		return true
	}
	return false
}

func (p *modParser) consumeString(s string) bool {
	if strings.HasPrefix(p.src[p.pos:], s) {
		for i := 0; i < len(s); i++ {
			p.advance()
		}
		return true
	}
	return false
}

func (p *modParser) skipWhitespaceAndComments() error {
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
			line, col := p.line, p.col
			p.advance()
			p.advance()
			for !p.eof() && !strings.HasPrefix(p.src[p.pos:], "*/") {
				p.advance()
			}
			if p.eof() {
				return fmt.Errorf("%s:%d:%d: unterminated block comment", p.file, line, col)
			}
			p.advance()
			p.advance()
			continue
		}
		break
	}
	return nil
}

func (p *modParser) readIdent() string {
	start := p.pos
	for !p.eof() {
		r := rune(p.peek())
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' {
			p.advance()
		} else {
			break
		}
	}
	return p.src[start:p.pos]
}

func (p *modParser) readQuotedString() (string, error) {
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
			b.WriteByte(next)
			continue
		}
		if ch == '\n' {
			return "", p.errf("unterminated string literal")
		}
		b.WriteByte(ch)
	}
	return "", p.errf("unterminated string literal")
}

func (p *modParser) errf(format string, args ...any) error {
	return fmt.Errorf("%s:%d:%d: %s", p.file, p.line, p.col, fmt.Sprintf(format, args...))
}
