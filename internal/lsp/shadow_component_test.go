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

func TestShadowComponentContext(t *testing.T) {
	src := `mod ui
import (
    rt "govex/runtime"
)
component Card(
    ctx *rt.Context,
    title string = "title",
) {
    _ = ctx
}
export component List(callback func(ctx int)) {
    _ = ctx.Viewport()
}`
	doc := buildShadowGo(src)
	if _, err := parser.ParseFile(token.NewFileSet(), "shadow.go", doc.Code, parser.AllErrors); err != nil {
		t.Fatalf("%v\n%s", err, doc.Code)
	}
	if strings.Count(doc.Code, "/pkg/runtime") != 1 || strings.Count(doc.Code, "ctx *rt.Context") != 2 {
		t.Fatalf("expected a single runtime import and one context per component:\n%s", doc.Code)
	}
	if !strings.Contains(doc.Code, "func List(ctx *rt.Context, callback func(ctx int))") {
		t.Fatalf("nested parameter hid the implicit context:\n%s", doc.Code)
	}
}

func TestShadowContextImport(t *testing.T) {
	src := `mod ui
import goxrt "example.org/other"
component Empty(
) {
    _ = ctx
}
component Next() {
    _ = ctx
}`
	doc := buildShadowGo(src)
	if _, err := parser.ParseFile(token.NewFileSet(), "shadow.go", doc.Code, parser.AllErrors); err != nil {
		t.Fatalf("%v\n%s", err, doc.Code)
	}
	if strings.Count(doc.Code, "\n") != strings.Count(src, "\n") ||
		strings.Count(doc.Code, "/pkg/runtime") != 1 || strings.Count(doc.Code, "ctx *goxrt_.Context") != 2 {
		t.Fatalf("expected one non-conflicting import without shifting lines:\n%s", doc.Code)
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
