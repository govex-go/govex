package vex

import (
	"strings"
	"testing"
)

// Each of these was rejected, or compiled to Go that did not build.
func TestNestedTernariesAndGoroutinesThatUseState(t *testing.T) {
	out, err := CompileSource((`mod demo

export component Panel() {
    state count = 0
    state level = 2

    go func() {
        count++
    }()

    return (
        <div class={level == 1 ? "low" : level == 2 ? "mid" : "high"}>
            <p title={level > 0 ? level > 1 ? "a" : "b" : "c"}>{count}</p>
        </div>
    )
}
`), DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	code := string(out)
	for _, want := range []string{
		`goxrt.Ternary(level == 1, "low", goxrt.Ternary(level == 2, "mid", "high"))`,
		`goxrt.Ternary(level > 0, goxrt.Ternary(level > 1, "a", "b"), "c")`,
	} {
		if !strings.Contains(code, want) {
			t.Errorf("missing %s in\n%s", want, code)
		}
	}
	if strings.Index(code, "count := 0") > strings.Index(code, "go func()") {
		t.Error("a goroutine that uses state is placed above the state")
	}
}

func TestSyntaxErrorQuotesTheLine(t *testing.T) {
	_, err := CompileSource(("mod demo\n\nexport component Bad() {\n    return (<p title={one two}>x</p>)\n}\n"), DefaultOptions())
	if err == nil {
		t.Fatal("want an error")
	}
	if msg := err.Error(); !strings.Contains(msg, "one two") || len(msg) > 400 {
		t.Errorf("the error should quote only the bad line, got\n%s", msg)
	}
}
