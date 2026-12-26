package lsp

import (
	"testing"

	"github.com/govex-go/govex/internal/diag"
)

func TestFilterIgnoredDiagnostics(t *testing.T) {
	text := `mod pages

export component Home() {
	state count = 0
	// @govex-ignore
	msg := count + 1
	// @gox-ignore W033
	other := count + 2
	// @govex-ignore W033
	errLine := unknownSym
	{/* @govex-ignore */}
	<button>No type</button>
	<img src="/a.png" /> <!-- @govex-ignore W036 -->
}
`
	in := diag.List{
		{Line: 6, Code: "W033", Severity: diag.Warning, Message: "msg stale"},
		{Line: 8, Code: "W033", Severity: diag.Warning, Message: "other stale"},
		{Line: 10, Code: "E000", Severity: diag.Error, Message: "undefined: unknownSym"},
		{Line: 12, Code: "W035", Severity: diag.Warning, Message: "button missing type"},
		{Line: 13, Code: "W036", Severity: diag.Warning, Message: "img missing alt"},
	}

	got := diag.FilterIgnored(in, text)
	if len(got) != 1 || got[0].Line != 10 || got[0].Code != "E000" {
		t.Fatalf("expected only line 10 E000 to remain, got %+v", got)
	}
}
