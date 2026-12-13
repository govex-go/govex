package vex

import (
	"strings"
	"testing"
)

// Regression tests for issue #166, internal/vex side:
// custom router alias for automatic Nav injection, and omitted earlier
// parameters must not duplicate a later explicit attribute.

func TestIssue166CustomRouterAliasInjectsNav(t *testing.T) {
	src := `mod app

import r "govex/router"

component Child(nav *r.Nav) {
	return <p>child</p>
}

export component App() {
	return <div><Child /></div>
}
`
	code, err := CompileSource(src, DefaultOptions())
	if err != nil {
		t.Fatalf("CompileSource failed: %v", err)
	}
	if !strings.Contains(string(code), "newChild(ctx, r.Use(ctx))") {
		t.Errorf("custom router alias: expected Nav injection newChild(ctx, r.Use(ctx)), got:\n%s", code)
	}
}

func TestIssue166OmittedParamDoesNotDuplicateAttr(t *testing.T) {
	comp := `mod app

component Comp(a string, b string) {
	return <p>{a}{b}</p>
}
`
	t.Run("explicit attrs bind by name", func(t *testing.T) {
		src := comp + `
export component App() {
	return <div><Comp a="x" b="hi" /></div>
}
`
		code, err := CompileSource(src, DefaultOptions())
		if err != nil {
			t.Fatalf("CompileSource failed: %v", err)
		}
		if !strings.Contains(string(code), `newComp(ctx, "x", "hi")`) {
			t.Errorf("expected newComp(ctx, \"x\", \"hi\"), got:\n%s", code)
		}
	})

	t.Run("omitted earlier param is a compile diagnostic", func(t *testing.T) {
		src := comp + `
export component App() {
	return <div><Comp b="hi" /></div>
}
`
		_, err := CompileSource(src, DefaultOptions())
		if err == nil {
			t.Fatalf("expected E033 for missing parameter a, got no error")
		}
		if !strings.Contains(err.Error(), "E033") || !strings.Contains(err.Error(), `"a"`) {
			t.Errorf("missing parameter: expected E033 naming \"a\", got: %v", err)
		}
	})
}
