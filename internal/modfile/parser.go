package modfile

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/govex-go/govex/internal/diag"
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

func (p *modParser) parseBlockEntry(blockName string) (Entry, bool, error) {
	if err := p.skipWhitespaceAndComments(); err != nil {
		return Entry{}, false, err
	}
	if p.eof() {
		return Entry{}, false, p.errf("unterminated %q block: missing '}'", blockName)
	}
	if p.consume('}') {
		return Entry{}, true, nil
	}

	entry := Entry{Line: p.line, Col: p.col, start: p.pos}
	entry.Alias = p.readIdent()
	if entry.Alias == "" {
		return Entry{}, false, p.errf("expected identifier in %s block", blockName)
	}
	if err := p.skipWhitespaceAndComments(); err != nil {
		return Entry{}, false, err
	}
	if !p.consumeString("->") {
		return Entry{}, false, p.errf("expected '->' after %q", entry.Alias)
	}
	if err := p.skipWhitespaceAndComments(); err != nil {
		return Entry{}, false, err
	}
	if blockName == "map" && p.consumeKeyword("local") {
		entry.Local = true
		if err := p.skipWhitespaceAndComments(); err != nil {
			return Entry{}, false, err
		}
	}
	entry.TargetCol = p.col
	value, err := p.readQuotedString()
	if err != nil {
		return Entry{}, false, err
	}
	entry.Target = value
	entry.valueEnd = p.pos
	if err := p.skipWhitespaceAndComments(); err != nil {
		return Entry{}, false, err
	}
	entry.separator = p.pos
	p.consume(',')
	p.consume(';')
	entry.end = p.pos
	return entry, false, nil
}

func (p *modParser) parseMapBlock(mf *ModFile, errs *diag.List) error {
	definedLine := make(map[string]int)
	for {
		entry, done, err := p.parseBlockEntry("map")
		if err != nil {
			return err
		}
		if done {
			return nil
		}
		if d := validateAliasKey(mf.FileName, entry.Alias, entry.Line, entry.Col, definedLine); d != nil {
			*errs = append(*errs, *d)
		} else {
			definedLine[entry.Alias] = entry.Line
			mf.Aliases[entry.Alias] = entry.Target
		}
		mf.Entries = append(mf.Entries, entry)
	}
}

func (p *modParser) parsePkgBlock(mf *ModFile, blockLine int, errs *diag.List) error {
	meta := &PkgMeta{Line: blockLine}
	seenKeys := make(map[string]int)

	for {
		entry, done, err := p.parseBlockEntry("pkg")
		if err != nil {
			return err
		}
		if done {
			break
		}
		key := entry.Alias
		if prev, dup := seenKeys[key]; dup {
			*errs = append(*errs, diag.Diagnostic{
				File:     mf.FileName,
				Line:     entry.Line,
				Col:      entry.Col,
				Code:     "E014",
				Severity: diag.Error,
				Message:  fmt.Sprintf("duplicate pkg field %q (already defined at line %d)", key, prev),
			})
			continue
		}
		seenKeys[key] = entry.Line
		switch key {
		case "name":
			meta.Name = entry.Target
		case "entry":
			meta.Entry = entry.Target
			meta.EntryCol = entry.TargetCol
		case "go_import":
			val := strings.TrimSpace(entry.Target)
			if val == "" || val == "." || val == ".." || strings.ContainsAny(val, "/ \t\r\n") {
				*errs = append(*errs, diag.Diagnostic{
					File:     mf.FileName,
					Line:     entry.Line,
					Col:      entry.TargetCol,
					Code:     "E012",
					Severity: diag.Error,
					Message:  fmt.Sprintf("invalid pkg go_import %q: expected a single lowercase alias without slashes or spaces", entry.Target),
				})
				continue
			}
			if d := validateAliasKey(mf.FileName, val, entry.Line, entry.TargetCol, nil); d != nil {
				*errs = append(*errs, *d)
				continue
			}
			meta.GoImport = val
			meta.GoImportCol = entry.TargetCol
		default:
			*errs = append(*errs, diag.Diagnostic{
				File:     mf.FileName,
				Line:     entry.Line,
				Col:      entry.Col,
				Code:     "E015",
				Severity: diag.Error,
				Message:  fmt.Sprintf("unknown pkg field %q (allowed: name, entry, go_import)", key),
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

func (p *modParser) consumeKeyword(kw string) bool {
	if !strings.HasPrefix(p.src[p.pos:], kw) {
		return false
	}
	nextPos := p.pos + len(kw)
	if nextPos < len(p.src) {
		ch := p.src[nextPos]
		if ch == '_' || ch == '-' || (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') {
			return false
		}
	}
	for i := 0; i < len(kw); i++ {
		p.advance()
	}
	return true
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
