package styles

import "testing"

func TestCxAndConditionalClassHelpers(t *testing.T) {
	if got := Cx("seg-btn", If(true, "active"), If(false, "disabled"), "  "); got != "seg-btn active" {
		t.Fatalf("Cx() = %q, want %q", got, "seg-btn active")
	}
	if got := Cx("btn", IfElse(false, "primary", "ghost")); got != "btn ghost" {
		t.Fatalf("Cx(IfElse) = %q, want %q", got, "btn ghost")
	}
}
