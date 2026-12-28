package vex

import (
	"strings"
	"testing"
)

// <Comp server /> keeps that instance on the server, unless the component has a
// parameter called server, which then gets the value as before.
func TestServerAttribute(t *testing.T) {
	src := "mod root\n" +
		"component Plain() { return (<p>x</p>) }\n" +
		"component Flag(server bool) { return (<p>{server}</p>) }\n" +
		"export component App() {\n return (<div><Plain server /><Plain /><Flag server /></div>)\n}\n"
	out, err := CompileSource(src, Options{Format: true})
	if err != nil {
		t.Fatal(err)
	}
	code := string(out)
	for _, want := range []string{
		"ctx.RenderChildOnServer(__w, ", "return newPlain(ctx) }",
		"ctx.RenderChildProps(__w, ", "return newFlag(ctx, true), []any{true} }",
	} {
		if !strings.Contains(code, want) {
			t.Errorf("missing %q in:\n%s", want, code)
		}
	}
	if n := strings.Count(code, "RenderChildOnServer"); n != 1 {
		t.Errorf("RenderChildOnServer used %d times, want 1:\n%s", n, code)
	}
}
