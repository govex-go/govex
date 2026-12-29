package cli

import (
	"fmt"
	"go/format"
	"path/filepath"
	"sort"
	"strings"
	"text/scanner"

	"github.com/govex-go/govex/internal/modfile"
	"github.com/govex-go/govex/internal/parser"
)

// FormatGoX formats path's GoX source in memory and returns the result.
func FormatGoX(path, src string) (string, error) {
	f := formatter{src: src}
	if modfile.IsModFile(filepath.Base(path)) {
		if _, err := modfile.ParseWithName(path, src); err != nil {
			return "", err
		}
		f.config(0, len(src), 0)
		return f.result(), nil
	}

	file, err := parser.Parse(src)
	if err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	for _, imp := range file.GoxImports {
		f.goxImport(imp)
	}
	if app := file.App; app != nil {
		start := app.Start
		depth := 0
		for _, el := range app.Head {
			depth = f.config(start, el.Start, depth)
			f.element(el, depth)
			start = el.End
		}
		f.config(start, app.End, depth)
	}
	for _, routes := range file.Routes {
		f.config(routes.Start, routes.End, 0)
	}
	for _, comp := range file.Components {
		start, end := comp.PlainGoStart, comp.PlainGoEnd
		// Leave indentation before the return token to the view formatter.
		block := strings.TrimRight(src[start:end], " \t")
		if strings.TrimSpace(block) != "" {
			goCode, err := format.Source([]byte(block))
			if err != nil {
				return "", fmt.Errorf("%s: format Go in component %s: %w", path, comp.Name, err)
			}
			if string(goCode) != block {
				f.edits = append(f.edits, formatEdit{start, start + len(block), string(goCode)})
			}
		}
		for _, early := range comp.EarlyReturns {
			f.view(early.Return, early.View)
		}
		f.view(comp.Return, comp.View)
	}
	return f.result(), nil
}

func (f *formatter) goxImport(imp parser.GoxImport) {
	if !imp.IsNamed || imp.IsCSS || len(imp.Items) < 2 {
		return
	}
	inner := f.src[imp.Start:imp.End]
	if strings.Contains(inner, "//") || strings.Contains(inner, "/*") {
		return
	}

	items := append([]parser.ImportItem(nil), imp.Items...)
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Name == items[j].Name {
			return items[i].Alias < items[j].Alias
		}
		return items[i].Name < items[j].Name
	})
	names := make([]string, len(items))
	changed := false
	for i, item := range items {
		names[i] = item.Name
		if item.Alias != "" {
			names[i] += " as " + item.Alias
		}
		changed = changed || item != imp.Items[i]
	}

	var text string
	if len(items) > 5 {
		newline := "\n"
		if i := strings.IndexByte(f.src[imp.Start:], '\n'); i >= 0 {
			if i > 0 && f.src[imp.Start+i-1] == '\r' {
				newline = "\r\n"
			}
		} else if i := strings.LastIndexByte(f.src[:imp.Start], '\n'); i > 0 && f.src[i-1] == '\r' {
			newline = "\r\n"
		}
		text = newline + "    " + strings.Join(names, ","+newline+"    ") + "," + newline
	} else {
		if !changed {
			return
		}
		text = " " + strings.Join(names, ", ") + " "
	}
	if text != inner {
		f.edits = append(f.edits, formatEdit{imp.Start, imp.End, text})
	}
}

type formatEdit struct {
	start, end int
	text       string
}

type formatter struct {
	src   string
	edits []formatEdit
}

func (f *formatter) indent(pos, depth int) {
	start := pos
	for start > 0 && (f.src[start-1] == ' ' || f.src[start-1] == '\t') {
		start--
	}
	if start > 0 && f.src[start-1] != '\n' {
		return
	}
	padding := strings.Repeat("    ", depth)
	if f.src[start:pos] != padding {
		f.edits = append(f.edits, formatEdit{start, pos, padding})
	}
}

// All edits use offsets from the original parse, including edits after Go blocks.
func (f *formatter) result() string {
	if len(f.edits) == 0 {
		return f.src
	}
	sort.Slice(f.edits, func(i, j int) bool { return f.edits[i].start < f.edits[j].start })
	var b strings.Builder
	pos := 0
	for _, edit := range f.edits {
		b.WriteString(f.src[pos:edit.start])
		b.WriteString(edit.text)
		pos = edit.end
	}
	b.WriteString(f.src[pos:])
	return b.String()
}

// config indents map, app and routes using their braces and parentheses.
// The caller handles JSX in app.head using the parsed elements.
func (f *formatter) config(start, end, depth int) int {
	src := f.src[start:end]
	if strings.TrimSpace(src) == "" {
		return depth
	}
	var s scanner.Scanner
	s.Init(strings.NewReader(src))
	s.Mode = scanner.ScanIdents | scanner.ScanComments
	continuation := false
	for tok := s.Scan(); tok != scanner.EOF; tok = s.Scan() {
		level := depth
		switch tok {
		case '}', ')':
			depth--
			level = depth
		case '{', '(':
			depth++
		case '-', '=', '>':
			level++
		default:
			if continuation {
				level++
			}
		}
		f.indent(start+s.Position.Offset, level)
		if tok != scanner.Comment {
			continuation = tok == '>' || tok == '=' || s.TokenText() == "layout" || s.TokenText() == "guard"
		}
		if tok == '"' {
			// GoX allows escaped characters in paths and route patterns.
			for ch := s.Next(); ch != '"' && ch != scanner.EOF; ch = s.Next() {
				if ch == '\\' {
					s.Next()
				}
			}
		}
	}
	return depth
}

func (f *formatter) view(site parser.ReturnSite, node parser.Node) {
	el := node.(*parser.ElementNode) // Component return views always start with a tag.
	f.indent(site.Start, site.Depth+1)
	f.element(el, site.Depth+2)
	if site.End > el.End {
		f.config(el.End, site.End-1, site.Depth+2) // trivia before ')'
		f.indent(site.End-1, site.Depth+1)
	}
}

func (f *formatter) element(el *parser.ElementNode, depth int) {
	f.indent(el.Start, depth)
	pos := el.Start + 1 + len(el.Tag)
	for _, attr := range el.Attrs {
		f.config(pos, attr.Start, depth+1) // whitespace and comments between attributes
		f.indent(attr.Start, depth+1)
		pos = attr.End
	}
	f.config(pos, el.OpenClose, depth+1)
	f.indent(el.OpenClose, depth)
	if el.SelfClosing {
		return
	}
	for _, pos := range el.Comments {
		f.indent(pos, depth+1)
	}
	for _, child := range el.Children {
		switch n := child.(type) {
		case *parser.ElementNode:
			f.element(n, depth+1)
		case *parser.ExprNode:
			f.indent(n.Start, depth+1)
		case *parser.GoBlockNode:
			f.goBlock(n, depth+1)
		}
	}
	f.indent(el.Close, depth)
}

func (f *formatter) goBlock(block *parser.GoBlockNode, depth int) {
	f.indent(block.Start, depth)
	if block.BracedEnd != 0 {
		f.indent(block.BracedStart, depth)
		f.indent(block.BracedEnd, depth)
	}
	nesting := 0
	for _, seg := range block.Segments {
		if seg.Element != nil {
			f.element(seg.Element, depth+1+nesting)
			continue
		}
		// Count Go braces only between elements. The scanner skips literals and comments.
		var s scanner.Scanner
		s.Init(strings.NewReader(seg.Code))
		for tok := s.Scan(); tok != scanner.EOF; tok = s.Scan() {
			switch tok {
			case '{':
				nesting++
			case '}':
				if nesting > 0 {
					nesting--
				}
			}
		}
	}
	f.indent(block.End-1, depth)
}
