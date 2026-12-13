package lsp

import (
	"bytes"
	"io"
	"path/filepath"
	"strings"
	"testing"
)

// A `}` inside a Go string literal within an HTML `{...}` expression must not
// end the expression early.
func TestExtractGoExprStatementsSkipsStringLiterals(t *testing.T) {
	line := `<p>{fmt.Sprintf("}")}</p>`
	got := extractGoExprStatements(line)
	want := `_ = fmt.Sprintf("}")`
	if !strings.Contains(got, want) {
		t.Fatalf("extractGoExprStatements(%s) want %s, got %s", line, want, got)
	}
}

// An unterminated quote inside a `{...}` expression must not swallow the rest of
// the line: the closing `}` still ends the expression.
func TestExtractGoExprStatementsUnterminatedQuoteKeepsBraceScan(t *testing.T) {
	line := `<p>{fmt.Sprintf("x}</p><i>{y}</i>`
	got := extractGoExprStatements(line)
	want := `_ = fmt.Sprintf("x`
	if !strings.Contains(got, want) {
		t.Fatalf("extractGoExprStatements(%s) want %s, got %s", line, want, got)
	}
	if !strings.Contains(got, "_ = y") {
		t.Fatalf("extractGoExprStatements(%s) lost the expression after the malformed one, got %s", line, got)
	}
}

// Completing inside an open `@go(...)` block must query gopls instead of
// returning the GoX directive snippets (`@go(...)`, `@js(...)`, ...).
func TestCompleteInsideAtGoBlockSkipsDirectiveSnippets(t *testing.T) {
	srv := NewServer(bytes.NewBuffer(nil), io.Discard)
	dir := t.TempDir()
	uri := pathToFileURI(filepath.Join(dir, "core", "Board.gox"))
	line := "@go(if board.Ctrl."
	srv.docs[uri] = "mod Board\n" + line + "\n"
	items := srv.complete(uri, 1, len(line))
	for _, it := range items {
		if strings.HasPrefix(it.Label, "@") {
			t.Fatalf("expected no directive snippets inside @go(...), got %q among %+v", it.Label, items)
		}
	}
}
