package lsp

import (
	"bytes"
	"io"
	"os"
	"os/exec"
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

func TestBuildShadowGoPreservesAtGoHeaderAndClosingBrace(t *testing.T) {
	gox := `mod App

export component Board() {
	return (
		<div>
			@go(if ctrl.CanRedo() {
				<button type="button" onClick={() => ctrl.Redo()}>Redo</button>
			} else {
				<button type="button" disabled>Redo</button>
			})
			<form style={theme.Form} onSubmit={add}>
			</form>
		</div>
	)
}`
	doc := buildShadowGo(gox)
	lines := strings.Split(doc.Code, "\n")

	if !strings.Contains(lines[5], "if ctrl.CanRedo() {") {
		t.Fatalf("expected @go header line to preserve Go statement, got %q", lines[5])
	}
	if idx := strings.Index(lines[5], "CanRedo"); idx != strings.Index(strings.Split(gox, "\n")[5], "CanRedo") {
		t.Fatalf("expected CanRedo column to be preserved, got %d vs %d", idx, strings.Index(strings.Split(gox, "\n")[5], "CanRedo"))
	}
	if !strings.Contains(lines[6], "_ = ctrl.Redo()") {
		t.Fatalf("expected arrow expression inside @go JSX to extract Go body, got %q", lines[6])
	}
	if !strings.HasPrefix(strings.TrimSpace(lines[9]), "}") {
		t.Fatalf("expected closing `})` line to preserve `}`, got %q", lines[9])
	}
	if !strings.Contains(lines[10], "_ = theme.Form") || !strings.Contains(lines[10], "_ = add") {
		t.Fatalf("expected JSX attribute expressions after @go block to be extracted, got %q", lines[10])
	}
}

func TestExtractGoExprStatementsUnclosedAndArrow(t *testing.T) {
	unclosed := `<form style={theme.Form} onSubmit={ad`
	got := extractGoExprStatements(unclosed)
	if !strings.Contains(got, "_ = theme.Form") || !strings.Contains(got, "_ = ad") {
		t.Fatalf("expected unclosed JSX expr to be extracted, got %q", got)
	}
	if idx := strings.Index(got, "ad"); idx != strings.Index(unclosed, "ad") {
		t.Fatalf("expected unclosed expr column %d, got %d (%q)", strings.Index(unclosed, "ad"), idx, got)
	}
}

func TestCompleteJSXTagSkipsAttributeMenuInsideExpr(t *testing.T) {
	src := "mod App\nimport \"github.com/newoxanamerym/GoVex/pkg/router\"\nexport component Nav() {\n\treturn (<router.Link style={theme.} />)\n}\n"
	lines := strings.Split(src, "\n")
	col := strings.Index(lines[3], "theme.") + len("theme.")
	if items, handled := completeJSXTag(src, lines, 3, col, nil); handled {
		t.Fatalf("expected completeJSXTag to defer to gopls inside {...}, got handled=true (%d items)", len(items))
	}
}

func TestAtGoDefinitionAndCompletionWithGopls(t *testing.T) {
	if _, err := exec.LookPath("gopls"); err != nil {
		t.Skip("gopls not installed")
	}

	dir := t.TempDir()
	goMod := "module example.com/app\n\ngo 1.22\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(goMod), 0644); err != nil {
		t.Fatal(err)
	}
	ctrlGo := `package app

type Ctrl struct{}

func (c Ctrl) CanRedo() bool { return true }
func (c Ctrl) Redo() {}
`
	if err := os.WriteFile(filepath.Join(dir, "ctrl.go"), []byte(ctrlGo), 0644); err != nil {
		t.Fatal(err)
	}

	srv := NewServer(bytes.NewBuffer(nil), io.Discard)
	defer func() {
		if srv.gopls != nil {
			srv.gopls.CloseAll()
		}
	}()

	gox := `mod app

export component Board() {
	state ctrl = Ctrl{}
	add := func() {}
	return (
		<div>
			@go(if ctrl.CanRedo() {
				<button type="button" onClick={() => ctrl.Redo()}>Redo</button>
			} else {
				<button type="button" disabled>Redo</button>
			})
			<form onSubmit={ad}>
			</form>
		</div>
	)
}`
	uri := pathToFileURI(filepath.Join(dir, "Board.gox"))
	srv.docs[uri] = gox

	// 1. Go-to-definition on CanRedo inside @go(if ctrl.CanRedo() {
	lines := strings.Split(gox, "\n")
	defCol := strings.Index(lines[7], "CanRedo") + 2
	loc := srv.definition(uri, 7, defCol)
	if loc == nil {
		t.Fatalf("expected non-nil definition inside @go(...) header")
	}

	// 2. Completion inside @go(if ctrl.() {
	goxTyping := strings.Replace(gox, "ctrl.CanRedo()", "ctrl.()", 1)
	srv.docs[uri] = goxTyping
	compLines := strings.Split(goxTyping, "\n")
	compCol := strings.Index(compLines[7], "ctrl.") + len("ctrl.")
	items := srv.complete(uri, 7, compCol)
	foundCanRedo := false
	for _, it := range items {
		if it.Label == "CanRedo" {
			foundCanRedo = true
			break
		}
	}
	if !foundCanRedo {
		t.Fatalf("expected CanRedo completion inside @go(if ctrl.() {, got %+v", items)
	}

	// 3. Completion inside JSX attribute <form onSubmit={ad}> after @go block
	srv.docs[uri] = gox
	jsxCol := strings.Index(lines[12], "{ad}") + 3
	jsxItems := srv.complete(uri, 12, jsxCol)
	foundAdd := false
	for _, it := range jsxItems {
		if it.Label == "add" {
			foundAdd = true
			break
		}
	}
	if !foundAdd {
		t.Fatalf("expected `add` completion inside <form onSubmit={ad}> after @go block, got %+v", jsxItems)
	}
}
