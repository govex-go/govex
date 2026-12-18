package lsp

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestShadowComponentDefaults(t *testing.T) {
	src := `mod ui
export component Card(title string = "😀,=", color string = pick("a", "b"), width int = 2) {
    _ = width
}
component List(
    items []int = []int{1, 2},
    match func(int, int) bool = func(a, b int) bool { return a == b },
    other []int = []int{
        2, 3,
    },
) {
    _ = items
}`
	doc := buildShadowGo(src)
	if _, err := parser.ParseFile(token.NewFileSet(), "shadow.go", doc.Code, parser.AllErrors); err != nil {
		t.Fatalf("%v\n%s", err, doc.Code)
	}
	lines := strings.Split(doc.Code, "\n")
	if len(lines) != strings.Count(src, "\n")+1 || !strings.Contains(lines[6], "match func(int, int) bool") {
		t.Fatalf("lost parameter or line: %s", doc.Code)
	}
	column := func(s string) int {
		prefix, _, ok := strings.Cut(s, "width")
		if !ok {
			t.Fatalf("missing width in %s", s)
		}
		return len(utf16.Encode([]rune(prefix)))
	}
	if column(lines[1]) != column(strings.Split(src, "\n")[1])+doc.ColDeltas[1] {
		t.Fatalf("wrong column for width: %q", lines[1])
	}
}

func TestShadowFromGroups(t *testing.T) {
	src := `mod ui
from "buttons" use {
   Button as Btn, // }
   Icon
}
from "theme" export {
   "base.css",
   "main.css"
}
func keep() {}`
	doc := buildShadowGo(src)
	if _, err := parser.ParseFile(token.NewFileSet(), "shadow.go", doc.Code, parser.AllErrors); err != nil {
		t.Fatalf("%v\n%s", err, doc.Code)
	}
	if lines := strings.Split(doc.Code, "\n"); len(lines) != 10 || lines[9] != "func keep() {}" {
		t.Fatalf("lost declaration after imports: %s", doc.Code)
	}
}
