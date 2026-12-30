package lsp

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/govex-go/govex/internal/modfile"
	"github.com/govex-go/govex/internal/parser"
)

func newMultilineImportProject(t *testing.T) (string, string, *Server) {
	t.Helper()
	dir := t.TempDir()
	uiDir := filepath.Join(dir, "ui")
	if err := os.MkdirAll(uiDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "_mod.gox"), []byte(`map { ui -> "./ui/" }`), 0o644); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"Button.gox": "mod ui\nexport component Button() { return <button type=\"button\">ok</button> }\n",
		"Badge.gox":  "mod ui\nexport component Badge() { return <span>ok</span> }\n",
		"Card.gox":   "mod ui\nexport component Card() { return <div>card</div> }\n",
		"Routes.gox": "mod ui\nexport routes PanelRoutes { \"/\" -> Button }\n",
	}
	for name, src := range files {
		if err := os.WriteFile(filepath.Join(uiDir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"app.css", "theme.css"} {
		if err := os.WriteFile(filepath.Join(uiDir, name), []byte("body {}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	srv := NewServer(bytes.NewBuffer(nil), io.Discard)
	srv.gopls = nil
	uri := pathToFileURI(filepath.Join(dir, "pages", "App.gox"))
	return dir, uri, srv
}

func completionLabels(items []completionItem) map[string]bool {
	out := make(map[string]bool, len(items))
	for _, it := range items {
		out[it.Label] = true
	}
	return out
}

func assertNoCompletionNoise(t *testing.T, items []completionItem) {
	t.Helper()
	for _, it := range items {
		switch it.Label {
		case "@go(...)", "@js(...)", "@js[string](...)", "@style(...)", "state", "derived", "derived flow",
			"flow", "export component", "server func", "export routes", "from ... use { ... }":
			t.Fatalf("unexpected Go/GoX snippet noise inside from-import block: %+v", it)
		}
	}
}

func TestMultilineFromUseBlockCompletion(t *testing.T) {
	_, uri, srv := newMultilineImportProject(t)

	t.Run("interior line suggests only unimported exports", func(t *testing.T) {
		src := "mod app\nfrom \"ui\" use {\n    Button,\n    \n}\nexport component App() { return <Button /> }\n"
		srv.docs[uri] = src
		items := srv.complete(uri, 3, 4)
		labels := completionLabels(items)
		if labels["Button"] {
			t.Fatalf("already-imported Button must be filtered out: %+v", items)
		}
		for _, want := range []string{"Badge", "Card", "PanelRoutes"} {
			if !labels[want] {
				t.Fatalf("expected %q from ui exports, got %+v", want, items)
			}
		}
		assertNoCompletionNoise(t, items)
	})

	t.Run("partial unclosed multiline block while editing", func(t *testing.T) {
		line := "    Ba"
		src := "mod app\nfrom \"ui\" use {\n    Button,\n" + line
		srv.docs[uri] = src
		items := srv.complete(uri, 3, len(line))
		labels := completionLabels(items)
		if labels["Button"] {
			t.Fatalf("already-imported Button must be filtered out: %+v", items)
		}
		if !labels["Badge"] || !labels["Card"] {
			t.Fatalf("expected unimported exports while editing, got %+v", items)
		}
		assertNoCompletionNoise(t, items)
	})

	t.Run("export block gets the same scoped exports", func(t *testing.T) {
		src := "mod app\nfrom \"ui\" export {\n    Card,\n    \n}\n"
		srv.docs[uri] = src
		items := srv.complete(uri, 3, 4)
		labels := completionLabels(items)
		if labels["Card"] {
			t.Fatalf("already-exported Card must be filtered out: %+v", items)
		}
		for _, want := range []string{"Badge", "Button", "PanelRoutes"} {
			if !labels[want] {
				t.Fatalf("expected %q from export block, got %+v", want, items)
			}
		}
		assertNoCompletionNoise(t, items)
	})

	t.Run("export header line stays scoped", func(t *testing.T) {
		header := `from "ui" export {`
		src := "mod app\n" + header + "\n"
		srv.docs[uri] = src
		items := srv.complete(uri, 1, len(header))
		labels := completionLabels(items)
		if !labels["Badge"] || !labels["Button"] {
			t.Fatalf("expected exports on multiline header, got %+v", items)
		}
		assertNoCompletionNoise(t, items)
	})

	t.Run("unknown alias returns no fallback snippets", func(t *testing.T) {
		src := "mod app\nfrom \"missing\" use {\n    \n}\n"
		srv.docs[uri] = src
		if items := srv.complete(uri, 2, 4); len(items) != 0 {
			t.Fatalf("expected no completions for unknown alias, got %+v", items)
		}
	})

	t.Run("CSS multiline block filters existing files", func(t *testing.T) {
		src := "mod app\nfrom \"ui\" use {\n    \"app.css\",\n    \n}\n"
		srv.docs[uri] = src
		items := srv.complete(uri, 3, 4)
		labels := completionLabels(items)
		if !labels[`"theme.css"`] {
			t.Fatalf("expected remaining CSS file completion, got %+v", items)
		}
		if labels[`"app.css"`] || labels["Badge"] || labels["Button"] {
			t.Fatalf("expected only unimported CSS items in CSS block, got %+v", items)
		}
		assertNoCompletionNoise(t, items)
	})
}

func applyOneTextEdit(src string, edit textEdit) string {
	lines := strings.Split(src, "\n")
	starts := lineStartOffsets(lines)
	start := starts[edit.Range.Start.Line] + edit.Range.Start.Character
	end := starts[edit.Range.End.Line] + edit.Range.End.Character
	return src[:start] + edit.NewText + src[end:]
}

func findCompletion(items []completionItem, label string) *completionItem {
	for i := range items {
		if items[i].Label == label {
			return &items[i]
		}
	}
	return nil
}

func TestMultilineJSXAutoImportEdit(t *testing.T) {
	dir := t.TempDir()
	uiDir := filepath.Join(dir, "ui")
	if err := os.MkdirAll(uiDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "_mod.gox"), []byte("map {\n    ui -> \"./ui/\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(uiDir, "Button.gox"), []byte("mod ui\nexport component Button() { return <button type=\"button\">ok</button> }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(uiDir, "Badge.gox"), []byte("mod ui\nexport component Badge() { return <span>ok</span> }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mf, err := modfile.Load(dir)
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		src  string
	}{
		{
			name: "trailing comma",
			src:  "mod pages\nfrom \"ui\" use {\n    Button,\n}\n\nexport component Home() {\n    return <Ba\n}\n",
		},
		{
			name: "no trailing comma",
			src:  "mod pages\nfrom \"ui\" use {\n    Button\n}\n\nexport component Home() {\n    return <Ba\n}\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			lines := strings.Split(tc.src, "\n")
			cursorLine := 6
			char := len("    return <Ba")
			items, ok := completeJSXTag(filepath.Join(dir, "pages", "Home.gox"), tc.src, lines, cursorLine, char, mf)
			if !ok {
				t.Fatal("expected JSX tag completions")
			}
			badge := findCompletion(items, "Badge")
			if badge == nil || len(badge.AdditionalTextEdits) != 1 {
				t.Fatalf("expected one auto-import edit for Badge, got %+v", badge)
			}
			updated := applyOneTextEdit(tc.src, badge.AdditionalTextEdits[0])
			if got := strings.Count(updated, `from "ui"`); got != 1 {
				t.Fatalf("auto-import duplicated from \"ui\" statements (%d):\n%s", got, updated)
			}
			if !strings.Contains(updated, "Badge") {
				t.Fatalf("auto-import edit did not add Badge:\n%s", updated)
			}
			// Make the JSX tag complete so the edited file can be parsed.
			compilable := strings.Replace(updated, "<Ba", "<Badge />", 1)
			if _, err := parser.Parse(compilable); err != nil {
				t.Fatalf("edited source does not parse: %v\n%s", err, compilable)
			}
		})
	}
}

func TestScanFromUseSymbolsMultiline(t *testing.T) {
	text := "mod app\n" +
		"from \"ui\" use {\n" +
		"    Card, // keep\n" +
		"    Button as Btn,\n" +
		"}\n" +
		"from \"pages\" export {\n" +
		"    Home,\n" +
		"}\n"
	items := scanFromUseSymbols(text)
	labels := completionLabels(items)
	for _, want := range []string{"Card", "Btn", "Home"} {
		if !labels[want] {
			t.Fatalf("expected %q from multiline fallback scan, got %+v", want, items)
		}
	}
	if labels["Button"] {
		t.Fatalf("aliased import should expose only its local alias Btn, got %+v", items)
	}
}

func TestMultilineUnusedImportDiagnostics(t *testing.T) {
	s := &Server{}

	t.Run("reports exact line and column in multiline block", func(t *testing.T) {
		src := `mod app
from "ui" use {
    Card,
    Button,
    Unused as Hidden,
}

export component App() {
    return <Card />
}
`
		diags := s.unusedImportDiagnostics("file:///App.gox", src)
		if len(diags) != 2 {
			t.Fatalf("expected exactly two H001 diagnostics (Button, Hidden), got %+v", diags)
		}
		button := findUnused(diags, "Button")
		if button == nil {
			t.Fatalf("expected unused Button diagnostic, got %+v", diags)
		}
		if button.Range.Start.Line != 3 || button.Range.Start.Character != 4 || button.Range.End.Character != 10 {
			t.Errorf("Button range = %+v, want line 3 cols 4-10", button.Range)
		}
		hidden := findUnused(diags, "Hidden")
		if hidden == nil {
			t.Fatalf("expected unused alias Hidden diagnostic, got %+v", diags)
		}
		if hidden.Range.Start.Line != 4 || hidden.Range.Start.Character != 14 || hidden.Range.End.Character != 20 {
			t.Errorf("Hidden range = %+v, want line 4 cols 14-20", hidden.Range)
		}
		if d := findUnused(diags, "Card"); d != nil {
			t.Errorf("Card is used, must not be reported: %+v", d)
		}
	})

	t.Run("same symbol in another import list is not usage", func(t *testing.T) {
		src := `mod app
from "ui" use {
    Button,
}
from "other" use {
    Button as OtherButton,
}
export component App() {
    return <OtherButton />
}
`
		diags := s.unusedImportDiagnostics("file:///App.gox", src)
		if d := findUnused(diags, "Button"); d == nil {
			t.Fatalf("Button should be unused even though another import mentions it, got %+v", diags)
		}
		if d := findUnused(diags, "OtherButton"); d != nil {
			t.Errorf("OtherButton is used, must not be reported: %+v", d)
		}
	})

	t.Run("comments inside multiline list keep item positions", func(t *testing.T) {
		src := `mod app
from "ui" use {
    // Button is documented here, not used
    Card,
    /* still unused */ Button,
}
export component App() { return <Card /> }
`
		diags := s.unusedImportDiagnostics("file:///App.gox", src)
		if d := findUnused(diags, "Button"); d == nil {
			t.Fatalf("expected unused Button despite comments, got %+v", diags)
		} else if d.Range.Start.Line != 4 || d.Range.Start.Character != 23 || d.Range.End.Character != 29 {
			t.Errorf("Button range = %+v, want line 4 cols 23-29", d.Range)
		}
		if d := findUnused(diags, "Card"); d != nil {
			t.Errorf("Card is used, must not be reported: %+v", d)
		}
	})

	t.Run("multiline export and CSS lists stay ignored", func(t *testing.T) {
		src := `mod app
from "ui" export {
    Toast,
}
from "css" use {
    "app.css",
    "theme.css",
}
export component App() { return <div /> }
`
		if diags := s.unusedImportDiagnostics("file:///App.gox", src); len(diags) != 0 {
			t.Fatalf("expected no diagnostics for export/CSS lists, got %+v", diags)
		}
	})
}
