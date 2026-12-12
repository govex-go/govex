// Package code highlights Go, .gox and shell source for the docs and example pages.
package code

import (
	"html"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/newoxanamerym/GoVex/pkg/runtime"
)

var keywords = words(`break case chan const continue default defer else export fallthrough for from
func go if import interface map mod package range return select struct switch type use var
component state derived flow app routes layout guard`)

var builtins = words(`any bool byte error false float64 int int64 iota len append make new nil rune string true uint64`)

func words(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

// Highlight returns src as escaped HTML with token spans. Unknown languages are only escaped.
func Highlight(lang, src string) runtime.HTML {
	src = strings.Trim(src, "\n")
	switch lang {
	case "go", "gox", "html", "jsx":
		return runtime.HTML(highlightGo(src))
	case "bash", "sh", "shell":
		return runtime.HTML(highlightShell(src))
	}
	return runtime.HTML(html.EscapeString(src))
}

func span(b *strings.Builder, class, text string) {
	b.WriteString(`<span class="t-` + class + `">` + html.EscapeString(text) + `</span>`)
}

func highlightShell(src string) string {
	var b strings.Builder
	for i, line := range strings.Split(src, "\n") {
		if i > 0 {
			b.WriteByte('\n')
		}
		if at := strings.Index(line, "#"); at == 0 || at > 0 && line[at-1] == ' ' {
			b.WriteString(html.EscapeString(line[:at]))
			span(&b, "com", line[at:])
			continue
		}
		b.WriteString(html.EscapeString(line))
	}
	return b.String()
}

func highlightGo(src string) string {
	var b strings.Builder
	isWord := func(c byte) bool {
		return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
	}
	until := func(i int, end string) int {
		if at := strings.Index(src[i:], end); at >= 0 {
			return i + at
		}
		return len(src)
	}
	for i := 0; i < len(src); {
		c := src[i]
		rest := src[i:]
		j := i + 1
		switch {
		case strings.HasPrefix(rest, "//") && (i == 0 || src[i-1] != ':'):
			j = until(i, "\n")
			span(&b, "com", src[i:j])
		case strings.HasPrefix(rest, "/*"):
			j = min(until(i, "*/")+2, len(src))
			span(&b, "com", src[i:j])
		case strings.HasPrefix(rest, "<!--"):
			j = min(until(i, "-->")+3, len(src))
			span(&b, "com", src[i:j])
		case c == '"' || c == '`' || c == '\'' && runeLen(rest) > 0:
			j = stringEnd(src, i)
			span(&b, "str", src[i:j])
		case c == '<' && len(rest) > 1 && (rest[1] == '/' || unicode.IsLetter(rune(rest[1]))):
			if rest[1] == '/' {
				j++
			}
			start := j
			for j < len(src) && (isWord(src[j]) || src[j] == '.') {
				j++
			}
			b.WriteString(html.EscapeString(src[i:start]))
			span(&b, "tag", src[start:j])
		case c >= '0' && c <= '9':
			for j < len(src) && (isWord(src[j]) || src[j] == '.') {
				j++
			}
			span(&b, "num", src[i:j])
		case isWord(c):
			for j < len(src) && isWord(src[j]) {
				j++
			}
			word := src[i:j]
			// `type="button"` and `for="id"` are attributes, not Go keywords.
			attr := j < len(src) && src[j] == '=' && !strings.HasPrefix(src[j:], "==")
			switch {
			case keywords[word] && !attr && (i == 0 || src[i-1] != '.'):
				span(&b, "key", word)
			case builtins[word] && !attr:
				span(&b, "num", word)
			default:
				b.WriteString(word)
			}
		default:
			_, size := utf8.DecodeRuneInString(rest) // Keep multi-byte runes intact.
			j = i + size
			b.WriteString(html.EscapeString(src[i:j]))
		}
		i = j
	}
	return b.String()
}

// runeLen reports the length of a rune literal at the start of s, or 0 for a plain apostrophe.
func runeLen(s string) int {
	end := strings.IndexByte(s[1:], '\'')
	if end < 0 || end > 4 || strings.ContainsAny(s[1:end+1], " \n") && end != 1 {
		return 0
	}
	return end + 2
}

func stringEnd(src string, i int) int {
	quote := src[i]
	for j := i + 1; j < len(src); j++ {
		switch {
		case src[j] == '\\' && quote != '`':
			j++
		case src[j] == quote:
			return j + 1
		case src[j] == '\n' && quote != '`':
			return j
		}
	}
	return len(src)
}
