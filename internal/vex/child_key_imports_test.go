package vex

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

// A child with a fixed string key needs no fmt call, so the generated file
// must not import fmt, or Go rejects it as an unused import.
func TestChildKeyImportsFmtOnlyWhenUsed(t *testing.T) {
	cases := []struct {
		name string
		use  string
		fmt  bool
	}{
		{"string key", `<Item key="a" />`, false},
		{"expression key", `<Item key={n} />`, true},
		{"no key", `<Item />`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := "mod root\ncomponent Item() { return (<p>x</p>) }\nexport component App() {\n state n = 1\n return (<div>" + tc.use + "</div>)\n}\n"
			out, err := CompileSource(src, Options{Format: true})
			if err != nil {
				t.Fatal(err)
			}
			f, err := parser.ParseFile(token.NewFileSet(), "app.go", out, parser.ImportsOnly)
			if err != nil {
				t.Fatal(err)
			}
			imported := false
			for _, imp := range f.Imports {
				if imp.Path.Value == `"fmt"` && imp.Name == nil {
					imported = true
				}
			}
			used := strings.Contains(string(out), "fmt.")
			if imported != used || used != tc.fmt {
				t.Fatalf("fmt imported=%v used=%v, want both %v\n%s", imported, used, tc.fmt, out)
			}
		})
	}
}
