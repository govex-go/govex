package guides

import (
	"fmt"
	"html"
	"regexp"
	"strings"
	"unicode"

	"website/core/code"

	"github.com/newoxanamerym/GoVex/pkg/runtime"
)

// Heading is an entry of a document's outline.
type Heading struct {
	ID    string
	Text  string
	Level int
}

// Document is rendered Markdown. All text is escaped, and raw HTML in the source is shown as text.
type Document struct {
	Body     runtime.HTML
	Headings []Heading
}

var (
	headingRE = regexp.MustCompile(`^(#{1,4})\s+(.+?)\s*#*$`)
	itemRE    = regexp.MustCompile(`^(\s*)([-*]|\d+\.)\s+(.*)$`)
	ruleRE    = regexp.MustCompile(`^\s*(-{3,}|\*{3,})\s*$`)
	tableRE   = regexp.MustCompile(`^\s*\|?[\s:|-]+\|[\s:|-]*$`)
	linkRE    = regexp.MustCompile(`^(!?)\[((?:[^\[\]]|\[[^\]]*\])*)\]\(([^)\s]+)\)`)
)

// goxRE spots GoX in blocks that are fenced as Go for highlighting.
var goxRE = regexp.MustCompile(`(?m)^\s*(mod |component |export component|from "|state |derived |flow |return \(|<)`)

var langNames = map[string]string{
	"bash": "Terminal", "sh": "Terminal", "go": "Go", "gox": "GoX", "html": "GoX", "css": "CSS",
	"js": "JavaScript", "json": "JSON", "toml": "TOML", "lua": "Lua", "elisp": "Emacs Lisp",
}

const repoURL = "https://github.com/newoxanamerym/GoVex/blob/master/"

type renderer struct {
	out      strings.Builder
	headings []Heading
	ids      map[string]int
}

// Render converts the Markdown subset used by docs/*.md. The leading h1 is dropped because the page
// prints the title itself.
func Render(src string) Document {
	r := &renderer{ids: map[string]int{}}
	r.blocks(strings.Split(src, "\n"))
	return Document{Body: runtime.HTML(r.out.String()), Headings: r.headings}
}

func indentOf(s string) int { return len(s) - len(strings.TrimLeft(s, " ")) }

func dedent(line string, n int) string {
	return line[min(n, indentOf(line)):]
}

func (r *renderer) blocks(lines []string) {
	for i := 0; i < len(lines); {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		switch {
		case trimmed == "" || ruleRE.MatchString(line):
			i++
		case strings.HasPrefix(trimmed, "```"):
			i = r.fence(lines, i)
		case headingRE.MatchString(trimmed):
			m := headingRE.FindStringSubmatch(trimmed)
			r.heading(len(m[1]), m[2])
			i++
		case strings.HasPrefix(trimmed, ">"):
			var quoted []string
			for ; i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), ">"); i++ {
				quoted = append(quoted, strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(lines[i]), ">"), " "))
			}
			r.out.WriteString(`<blockquote><i class="ic ic-info" aria-hidden="true"></i><div>`)
			r.blocks(quoted)
			r.out.WriteString("</div></blockquote>\n")
		case itemRE.MatchString(line):
			i = r.list(lines, i)
		case strings.Contains(line, "|") && i+1 < len(lines) && tableRE.MatchString(lines[i+1]):
			i = r.table(lines, i)
		default:
			var text []string
			for ; i < len(lines) && !startsBlock(lines[i]); i++ {
				text = append(text, strings.TrimSpace(lines[i]))
			}
			r.out.WriteString("<p>" + inline(strings.Join(text, "\n")) + "</p>\n")
		}
	}
}

func startsBlock(line string) bool {
	t := strings.TrimSpace(line)
	return t == "" || strings.HasPrefix(t, "```") || strings.HasPrefix(t, ">") ||
		headingRE.MatchString(t) || itemRE.MatchString(line) || ruleRE.MatchString(line)
}

func (r *renderer) fence(lines []string, i int) int {
	indent := indentOf(lines[i])
	lang := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(lines[i]), "```"))
	var body []string
	for i++; i < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[i]), "```"); i++ {
		body = append(body, dedent(lines[i], indent))
	}
	src := strings.Join(body, "\n")
	icon, name := "file-code", langNames[lang]
	switch {
	case name == "Terminal":
		icon = "terminal"
	case lang == "go" && goxRE.MatchString(src):
		name = "GoX"
	case name == "":
		name = "Text"
	}
	fmt.Fprintf(&r.out, `<div class="code"><p><i class="ic ic-%s" aria-hidden="true"></i>%s</p><button type="button" class="copy" data-copy="%s"><i class="ic ic-copy" aria-hidden="true"></i><span>Copy</span></button><pre tabindex="0"><code>%s</code></pre></div>`+"\n",
		icon, name, html.EscapeString(src), code.Highlight(lang, src))
	return i + 1
}

func (r *renderer) heading(level int, text string) {
	if level == 1 {
		return
	}
	plain := plainText(text)
	id := slugify(plain)
	if n := r.ids[id]; n > 0 {
		r.ids[id]++
		id = fmt.Sprintf("%s-%d", id, n)
	} else {
		r.ids[id] = 1
	}
	r.headings = append(r.headings, Heading{ID: id, Text: plain, Level: level})
	fmt.Fprintf(&r.out, `<h%d id="%s"><a href="#%s">%s</a></h%d>`+"\n", level, id, id, inline(text), level)
}

// list renders the list starting at i. Lines indented past the marker belong to the item.
func (r *renderer) list(lines []string, i int) int {
	first := itemRE.FindStringSubmatch(lines[i])
	base := len(first[1])
	tag := "ul"
	if unicode.IsDigit(rune(first[2][0])) {
		tag = "ol"
	}
	r.out.WriteString("<" + tag + ">\n")
	for i < len(lines) {
		m := itemRE.FindStringSubmatch(lines[i])
		if m == nil || len(m[1]) != base {
			break
		}
		width := len(lines[i]) - len(m[3])
		text := []string{m[3]}
		var nested []string
		for i++; i < len(lines); i++ {
			if strings.TrimSpace(lines[i]) == "" {
				// A blank line ends the item unless indented content follows.
				if i+1 >= len(lines) || indentOf(lines[i+1]) <= base || strings.TrimSpace(lines[i+1]) == "" {
					break
				}
				nested = append(nested, "")
				continue
			}
			if indentOf(lines[i]) <= base {
				break
			}
			if len(nested) == 0 && !startsBlock(lines[i]) {
				text = append(text, strings.TrimSpace(lines[i]))
				continue
			}
			nested = append(nested, dedent(lines[i], width))
		}
		r.out.WriteString("<li>" + inline(strings.Join(text, "\n")))
		if len(nested) > 0 {
			r.out.WriteString("\n")
			r.blocks(nested)
		}
		r.out.WriteString("</li>\n")
		// Items separated by blank lines still form one list.
		next := i
		for next < len(lines) && strings.TrimSpace(lines[next]) == "" {
			next++
		}
		if next < len(lines) && itemRE.MatchString(lines[next]) && indentOf(lines[next]) == base {
			i = next
		}
	}
	r.out.WriteString("</" + tag + ">\n")
	return i
}

func (r *renderer) table(lines []string, i int) int {
	row := func(cell, line string) {
		r.out.WriteString("<tr>")
		for _, c := range splitCells(line) {
			r.out.WriteString("<" + cell + ">" + cellText(c) + "</" + cell + ">")
		}
		r.out.WriteString("</tr>\n")
	}
	class := "table"
	if len(splitCells(lines[i])) > 2 {
		class = "table records" // becomes a list of records on narrow screens
	}
	r.out.WriteString(`<div class="` + class + `" tabindex="0"><table><thead>`)
	row("th", lines[i])
	r.out.WriteString("</thead><tbody>")
	for i += 2; i < len(lines) && strings.Contains(lines[i], "|"); i++ {
		row("td", lines[i])
	}
	r.out.WriteString("</tbody></table></div>\n")
	return i
}

// cellText renders a cell. The severities in the diagnostics table get an icon.
func cellText(c string) string {
	switch c {
	case "Error":
		return `<span class="sev error"><i class="ic ic-circle-x" aria-hidden="true"></i>Error</span>`
	case "Warning":
		return `<span class="sev warning"><i class="ic ic-triangle-alert" aria-hidden="true"></i>Warning</span>`
	}
	return inline(c)
}

// splitCells splits a table row on pipes that are neither escaped nor inside a code span.
func splitCells(line string) []string {
	line = strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(line), "|"), "|")
	var cells []string
	var cur strings.Builder
	inCode := false
	for i := 0; i < len(line); i++ {
		switch {
		case line[i] == '\\' && i+1 < len(line) && line[i+1] == '|':
			cur.WriteByte('|')
			i++
		case line[i] == '|' && !inCode:
			cells = append(cells, strings.TrimSpace(cur.String()))
			cur.Reset()
		default:
			if line[i] == '`' {
				inCode = !inCode
			}
			cur.WriteByte(line[i])
		}
	}
	return append(cells, strings.TrimSpace(cur.String()))
}

func inline(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		rest := s[i:]
		if rest[0] == '`' {
			ticks := len(rest) - len(strings.TrimLeft(rest, "`"))
			if end := strings.Index(rest[ticks:], rest[:ticks]); end > 0 {
				text := rest[ticks : ticks+end]
				if ticks > 1 {
					text = strings.TrimSpace(text)
				}
				b.WriteString("<code>" + html.EscapeString(text) + "</code>")
				i += 2*ticks + end
				continue
			}
		}
		if strings.HasPrefix(rest, "**") {
			if end := strings.Index(rest[2:], "**"); end > 0 {
				b.WriteString("<strong>" + inline(rest[2:2+end]) + "</strong>")
				i += end + 4
				continue
			}
		}
		if rest[0] == '*' && len(rest) > 2 && rest[1] != ' ' {
			if end := strings.IndexByte(rest[1:], '*'); end > 0 {
				b.WriteString("<em>" + inline(rest[1:1+end]) + "</em>")
				i += end + 2
				continue
			}
		}
		if m := linkRE.FindStringSubmatch(rest); m != nil {
			href := resolveLink(m[3])
			switch {
			case m[1] == "!":
				fmt.Fprintf(&b, `<img src="%s" alt="%s" />`, html.EscapeString(href), html.EscapeString(m[2]))
			case strings.HasPrefix(href, "/docs/"):
				fmt.Fprintf(&b, `<a href="%s" data-gox-link="1">%s</a>`, html.EscapeString(href), inline(m[2]))
			default:
				fmt.Fprintf(&b, `<a href="%s">%s</a>`, html.EscapeString(href), inline(m[2]))
			}
			i += len(m[0])
			continue
		}
		next := strings.IndexAny(rest[1:], "`*[!")
		if next < 0 {
			next = len(rest) - 1
		}
		b.WriteString(html.EscapeString(rest[:next+1]))
		i += next + 1
	}
	return b.String()
}

// resolveLink maps links that are relative to docs/ onto site pages or the repository.
func resolveLink(href string) string {
	switch {
	case strings.HasPrefix(href, "#"), strings.HasPrefix(href, "https://"), strings.HasPrefix(href, "http://"):
		return href
	case strings.Contains(strings.SplitN(href, "#", 2)[0], ":"):
		return "#" // No javascript: or data: URLs.
	}
	file, frag, _ := strings.Cut(strings.TrimPrefix(href, "./"), "#")
	if frag != "" {
		frag = "#" + frag
	}
	if slug, ok := strings.CutSuffix(file, ".md"); ok {
		for _, g := range index {
			if g.Slug == slug {
				return "/docs/" + slug + frag
			}
		}
	}
	if up, ok := strings.CutPrefix(file, "../"); ok {
		return repoURL + up + frag
	}
	return repoURL + "docs/" + file + frag
}

func plainText(s string) string {
	s = strings.NewReplacer("`", "", "**", "").Replace(s)
	return regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`).ReplaceAllString(s, "$1")
}

// slugify follows GitHub's heading anchors, so links written for the repository keep working.
func slugify(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r), r == '-', r == '_':
			b.WriteRune(r)
		case r == ' ':
			b.WriteByte('-')
		}
	}
	return b.String()
}
