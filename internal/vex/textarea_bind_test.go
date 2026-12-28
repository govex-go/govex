package vex

import (
	"strings"
	"testing"
)

func TestTextareaBindEmitsInnerTextNotValueAttr(t *testing.T) {
	src := `mod pages

export component Form() {
	state description string = "hello"
	return <textarea bind:live:100={description}></textarea>
}
`
	code, err := CompileSource(src, DefaultOptions())
	if err != nil {
		t.Fatalf("CompileSource failed: %v", err)
	}
	out := string(code)
	if strings.Contains(out, `WriteAttr(w, "value"`) {
		t.Fatalf("textarea bind must not emit value attribute:\n%s", out)
	}
	if !strings.Contains(out, `goxrt.WriteEscaped(__w, description)`) {
		t.Fatalf("expected textarea bind to emit inner text via goxrt.WriteEscaped(__w, description):\n%s", out)
	}
}
