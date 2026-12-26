package vex

import (
	"strings"
	"testing"

	"github.com/govex-go/govex/internal/diag"
	"github.com/govex-go/govex/internal/parser"
)

func TestLintComponentProps(t *testing.T) {
	const seven = "a int, b int, c int, d int, e int, f int, g int"
	const special = ", children any, nav any"
	for _, tc := range []struct {
		params string
		warn   bool
	}{
		{seven, false},
		{seven + special, false},
		{seven + ", h int", true},
		{seven + ", h int" + special, true},
	} {
		src := "mod test\n\ncomponent Demo(" + tc.params + ") {\n\treturn (<div></div>)\n}\n"
		file, err := parser.Parse(src)
		if err != nil {
			t.Fatal(err)
		}
		warnings := Lint(file, Options{SourceFile: "Demo.gox"})
		if !tc.warn {
			if len(warnings) != 0 {
				t.Errorf("%s: unexpected warnings: %v", tc.params, warnings)
			}
			continue
		}
		if len(warnings) != 1 || warnings[0].Code != "W040" || warnings[0].Line != 3 ||
			warnings[0].Severity != diag.Warning || !strings.Contains(warnings[0].Message, `"Demo" declares 8 props`) {
			t.Fatalf("%s: expected W040 on the component, got %v", tc.params, warnings)
		}
		if got := diag.FilterIgnored(warnings, strings.Replace(src, "\n\n", "\n// @gox-ignore W040\n", 1)); len(got) != 0 {
			t.Errorf("expected W040 to be suppressed, got %v", got)
		}
	}
}
