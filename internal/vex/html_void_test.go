package vex

import (
	"strings"
	"testing"
)

func TestSelfClosingNonVoidHTMLElementsEmitClosingTag(t *testing.T) {
	src := `mod pages

export component Hero() {
	return (
		<section>
			<div class="sky" />
			<span class="dot" />
			<img src="/a.png" alt="a" />
			<br />
			<input type="text" aria-label="name" />
		</section>
	)
}
`
	code, err := CompileSource(src, DefaultOptions())
	if err != nil {
		t.Fatalf("CompileSource failed: %v", err)
	}
	out := string(code)
	for _, want := range []string{`</div>`, `</span>`} {
		if !strings.Contains(out, want) {
			t.Errorf("expected closing tag %s for self-closing non-void element:\n%s", want, out)
		}
	}
	for _, notWant := range []string{`</img>`, `</br>`, `</input>`} {
		if strings.Contains(out, notWant) {
			t.Errorf("void element must not emit %s:\n%s", notWant, out)
		}
	}
}
