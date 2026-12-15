package lsp

import (
	"strings"
	"testing"
)

// `server func` must be rewritten to a plain Go `func` so gopls parses it,
// and the removed `server ` prefix must be recorded as a column delta.
func TestBuildShadowGoServerFuncStripsPrefix(t *testing.T) {
	src := "mod main\n\nserver func SaveNote(title string) (string, error) {\n\treturn title, nil\n}\n"
	doc := buildShadowGo(src)
	lines := strings.Split(doc.Code, "\n")
	want := "func SaveNote(title string) (string, error) {"
	if lines[2] != want {
		t.Fatalf("buildShadowGo server func line: want %q, got %q", want, lines[2])
	}
	if len(lines) != len(strings.Split(src, "\n")) {
		t.Fatalf("buildShadowGo changed line count: got %d lines", len(lines))
	}
	if got := doc.ColDeltas[2]; got != -len("server ") {
		t.Fatalf("buildShadowGo server func column delta: want %d, got %d", -len("server "), got)
	}
}
