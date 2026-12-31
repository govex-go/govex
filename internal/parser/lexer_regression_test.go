package parser

import (
	"strings"
	"testing"
)

func TestIssue166LexerEscapesAndComments(t *testing.T) {
	t.Run("quoted string escapes", func(t *testing.T) {
		p := &parser{src: `"a\nb\t\"c\"\\d"`, line: 1}
		got, err := p.readQuotedString()
		if err != nil {
			t.Fatalf("readQuotedString error: %v", err)
		}
		want := "a\nb\t\"c\"\\d"
		if got != want {
			t.Errorf("quoted string escapes: got %q, want %q", got, want)
		}
	})

	cases := []struct {
		name string
		src  string
		want string
	}{
		{"block comment with closer", "a /* ) */ b) rest", "a /* ) */ b"},
		{"line comment with closer", "a // )\n b) rest", "a // )\n b"},
		{"line comment with brace", "x // }\n) rest", "x // }\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := &parser{src: tc.src, line: 1}
			got, err := p.readUntilMatching('(', ')')
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("delimiter matching: got %q, want %q", got, tc.want)
			}
		})
	}

	if got := splitTopLevel("a /* , */ b, c // ,\n, d", ','); len(got) != 3 {
		t.Errorf("splitTopLevel with comments: got %d parts %q, want 3", len(got), got)
	}
	if got := splitTopLevel(`url string = "http://x", tag string = "/*", n int`, ','); len(got) != 3 {
		t.Errorf("splitTopLevel with comment-like strings: got %d parts %q, want 3", len(got), got)
	}
	if got := splitTopLevel("a int, b int // trailing", ','); len(got) != 2 {
		t.Errorf("splitTopLevel with unterminated line comment: got %d parts %q, want 2", len(got), got)
	}
}

func TestUnterminatedExpressions(t *testing.T) {
	const component = "mod app\ncomponent App() {\n"
	tests := []struct {
		name string
		src  string
		want string
	}{
		{"child", component + "return <p>{\nvalue", "line 3: column 11: unmatched '{'"},
		{"attribute", component + "return <p id={value", "expected '}'"},
		{"parameter", "mod app\ncomponent App(fn func()", "expected ')'"},
		{"style", "mod app\n@style(\n", "line 3: column 1: unexpected EOF, expected ')'"},
		{"JS type", component + "@js[[]string", "expected ']'"},
		{"JS body", component + "@js(alert(1)", "expected ')'"},
		{"child literal", component + `return <p>{"text`, "unterminated literal"},
		{"state literal", component + `state title = "text`, "unterminated literal"},
		{"derived literal", component + "derived label = `text", "unterminated literal"},
		{"flow literal", component + "flow initial = 'a", "unterminated literal"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse(tt.src)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Parse() error = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestJSXTextBraceDiagnostics(t *testing.T) {
	const prefix = "mod app\ncomponent App() {\nreturn (\n"
	for _, tc := range []struct {
		name, view, location string
	}{
		{"SVG text", "<svg viewBox=\"0 0 200 200\">\n" +
			"    <text x=\"34\" y=\"60\" fill=\"#FF5D8F\">server {</text>\n" +
			"    <text x=\"34\" y=\"154\" fill=\"#FF5D8F\">}</text>\n</svg>", "line 5: column 47"},
		{"stray closing brace", "<text>prefix }</text>", "line 4: column 14"},
		{"fragment closing tag", "<>before {</>", "line 4: column 10"},
		{"missing brace after nested element", "<p>{<i>ok</i></p>", "line 4: column 4"},
		{"stray closing brace in fragment", "<>before }</>", "line 4: column 10"},
		{"Unicode text byte column", "<p>\u00e9\U0001f642}</p>", "line 4: column 10"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse(prefix + tc.view + "\n)\n}")
			if err == nil || !strings.Contains(err.Error(), tc.location) ||
				!strings.Contains(err.Error(), "{\"{\"}") || !strings.Contains(err.Error(), "{\"}\"}") {
				t.Fatalf("Parse() error = %v; want %s and literal brace examples", err, tc.location)
			}
		})
	}
}

func TestJSXTextBraceExpressionBoundaries(t *testing.T) {
	for _, expr := range []string{
		"a < b", "a > b", "map[string]int{\n\"a\": 1,\n}", "map[string]int{\"a\": 1}", "struct{ N int }{N: 1}",
		"\"</text>}\"", "`</text>}`", "'}'",
		"a </* </text>} */ b", "a <// </text>}\nb",
		"\"{\"", "\"}\"",
	} {
		t.Run(expr, func(t *testing.T) {
			p := &parser{src: "<text>{" + expr + "}</text>", line: 1}
			el, err := p.parseElement()
			if err != nil || len(el.Children) != 1 {
				t.Fatalf("parseElement() = %v, %v", el, err)
			}
			got, ok := el.Children[0].(*ExprNode)
			if !ok || got.Expr != expr {
				t.Errorf("expression = %#v, want %q", el.Children[0], expr)
			}
		})
	}
}
