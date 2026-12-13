package lsp

import (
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
