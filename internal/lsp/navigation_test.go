package lsp

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGoxImportDefinition(t *testing.T) {
	dir := t.TempDir()
	uiDir := filepath.Join(dir, "core", "ui")
	if err := os.MkdirAll(uiDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "_mod.gox"), []byte(`map { ui -> "./core/ui/" }`), 0o644); err != nil {
		t.Fatal(err)
	}
	headerSrc := `mod ui

export component Header() {
	return <h1 />
}

export component Panel() {
	return <div />
}
`
	headerPath := filepath.Join(uiDir, "Header.gox")
	if err := os.WriteFile(headerPath, []byte(headerSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	appPath := filepath.Join(dir, "core", "App.gox")
	appURI := pathToFileURI(appPath)
	srv := NewServer(bytes.NewBuffer(nil), io.Discard)

	named := `mod app

from "ui" use { Header }
`
	srv.docs[appURI] = named
	assertDefinition(t, srv.definition(appURI, 2, wordColumn(t, named, 2, "Header")), headerPath, 2)
	// Clicking the module alias resolves to the first imported symbol.
	assertDefinition(t, srv.definition(appURI, 2, wordColumn(t, named, 2, `"ui"`)+1), headerPath, 2)

	namespace := `mod app

from "ui" use ui

export component App() {
	return <ui.Panel />
}
`
	srv.docs[appURI] = namespace
	assertDefinition(t, srv.definition(appURI, 5, wordColumn(t, namespace, 5, "Panel")), headerPath, 6)
	assertDefinition(t, srv.definition(appURI, 2, wordColumn(t, namespace, 2, "ui")), headerPath, 2)
}

func TestGoxImportDefinitionSingleFileAlias(t *testing.T) {
	dir := t.TempDir()
	mainDir := filepath.Join(dir, "core")
	if err := os.MkdirAll(mainDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "_mod.gox"), []byte(`map { root -> "./core/Main.gox" }`), 0o644); err != nil {
		t.Fatal(err)
	}
	mainSrc := `mod main

export component Main() {
	return <main />
}
`
	mainPath := filepath.Join(mainDir, "Main.gox")
	if err := os.WriteFile(mainPath, []byte(mainSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	appURI := pathToFileURI(filepath.Join(mainDir, "App.gox"))
	src := `mod app

from "root" use { Main }
`
	srv := NewServer(bytes.NewBuffer(nil), io.Discard)
	srv.docs[appURI] = src
	assertDefinition(t, srv.definition(appURI, 2, wordColumn(t, src, 2, "Main")), mainPath, 2)
}

func TestImportedComponentHover(t *testing.T) {
	dir := t.TempDir()
	icons := filepath.Join(dir, "icons")
	if err := os.Mkdir(icons, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "_mod.gox"), []byte(`map { icons -> "./icons/" }`), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `mod icons

export component Activity() { return <svg /> }

// AlarmClock displays the time.
// The size is in pixels.
export component AlarmClock(size int = 24) {
	return <svg width={size} />
}
`
	for _, suffix := range "ABCDEFGHIJKLM" {
		source += "export component Icon" + string(suffix) + "() { return <svg /> }\n"
	}
	if err := os.WriteFile(filepath.Join(icons, "icons.gox"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	uri := pathToFileURI(filepath.Join(dir, "App.gox"))
	srv := NewServer(bytes.NewBuffer(nil), io.Discard)
	for _, tc := range []struct {
		use, tag            string
		importLine, tagLine int
	}{
		{"{ Activity, AlarmClock }", "AlarmClock", 1, 3},
		{"{ AlarmClock as Clock }", "Clock", 1, 3},
		{"{\n Activity,\n AlarmClock,\n}", "AlarmClock", 3, 6},
		{"ui", "ui.AlarmClock", 0, 3},
	} {
		src := "mod app\nfrom \"icons\" use " + tc.use + "\nexport component App() {\n return <" + tc.tag + " />\n}"
		check := func(line int, word string) {
			t.Helper()
			raw, _ := json.Marshal(srv.goxSymbolHover(uri, src, line, wordColumn(t, src, line, word)))
			got := string(raw)
			if !strings.Contains(got, "component AlarmClock(size int = 24)") ||
				!strings.Contains(got, "displays the time.") || !strings.Contains(got, "in pixels.") ||
				strings.Contains(got, "Activity") {
				t.Errorf("hover on %s in %s: %s", word, tc.use, got)
			}
		}
		if tc.importLine != 0 {
			check(tc.importLine, "AlarmClock")
		}
		check(tc.tagLine, strings.TrimPrefix(tc.tag, "ui."))
		raw, _ := json.Marshal(srv.goxSymbolHover(uri, src, 1, wordColumn(t, src, 1, "icons")))
		if !strings.Contains(string(raw), "GoX Module") || !strings.Contains(string(raw), "Activity") ||
			strings.Contains(string(raw), "IconM") || !strings.Contains(string(raw), "3 more") {
			t.Errorf("module hover: %s", raw)
		}
	}
}

func TestGoxBindingHover(t *testing.T) {
	src := `mod app

export component App() {
	state count = 0
	derived doubled = count * 2
	derived label string = "items"
	flow cart = store.Cart
	derived flow total = store.CartTotal
	return <div>{count}{doubled}{label}{cart.Data}{total}</div>
}
`
	uri := pathToFileURI(filepath.Join(t.TempDir(), "App.gox"))
	srv := NewServer(bytes.NewBuffer(nil), io.Discard)
	srv.docs[uri] = src

	tests := []struct {
		name string
		line int
		word string
		want []string
	}{
		{name: "state decl", line: 3, word: "count", want: []string{"GoX state", "Reactive", "count"}},
		{name: "derived decl", line: 4, word: "doubled", want: []string{"GoX derived", "recomputed", "doubled"}},
		{name: "typed derived decl", line: 5, word: "label", want: []string{"GoX derived", "string", "label"}},
		{name: "flow decl", line: 6, word: "cart", want: []string{"GoX flow", "Data", "Ctrl", "Actions"}},
		{name: "derived flow decl", line: 7, word: "total", want: []string{"GoX derived flow", "Data"}},
		{name: "flow member", line: 8, word: "Data", want: []string{"GoX flow data", "cart.Data"}},
		{name: "state usage", line: 8, word: "count", want: []string{"GoX state", "count"}},
		{name: "derived usage", line: 8, word: "doubled", want: []string{"GoX derived", "doubled"}},
		{name: "derived flow usage", line: 8, word: "total", want: []string{"GoX derived flow", "total"}},
		{name: "flow keyword", line: 6, word: "flow", want: []string{"GoX flow", "Data", "Ctrl", "Actions"}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			char := wordColumn(t, src, tc.line, tc.word)
			res := srv.hover(uri, tc.line, char)
			raw, _ := json.Marshal(res)
			for _, want := range tc.want {
				if !strings.Contains(string(raw), want) {
					t.Errorf("hover for %q missing %q, got: %s", tc.word, want, string(raw))
				}
			}
		})
	}
}

func wordColumn(t *testing.T, src string, line int, word string) int {
	t.Helper()
	lines := strings.Split(src, "\n")
	if line < 0 || line >= len(lines) {
		t.Fatalf("line %d out of range", line)
	}
	col := strings.Index(lines[line], word)
	if col < 0 {
		t.Fatalf("word %q not found on line %d (%q)", word, line, lines[line])
	}
	return col
}

func assertDefinition(t *testing.T, loc any, wantPath string, wantLine int) {
	t.Helper()
	m, ok := loc.(map[string]any)
	if !ok || m == nil {
		t.Fatalf("expected definition for %s, got: %#v", wantPath, loc)
	}
	if m["uri"] != pathToFileURI(wantPath) {
		t.Fatalf("definition uri = %v, want %v", m["uri"], pathToFileURI(wantPath))
	}
	r, ok := m["range"].(lspRange)
	if !ok {
		t.Fatalf("definition range missing, got: %#v", m)
	}
	if r.Start.Line != wantLine {
		t.Fatalf("definition line = %d, want %d", r.Start.Line, wantLine)
	}
}

func TestPackageReexportDefinitionAndCompletion(t *testing.T) {
	dir := t.TempDir()
	pkgDir := filepath.Join(dir, ".gox", "pkg", "govex-icons-12345678@v0.1.0")
	svgDir := filepath.Join(pkgDir, "src", "icons")
	if err := os.MkdirAll(svgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "_mod.gox"), []byte("pkg {\n  name -> \"icons\"\n  entry -> \"./index.gox\"\n}\nmap {\n  svg -> \"./src/icons/\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "index.gox"), []byte("mod icons\n\nfrom \"svg\" export *\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	checkPath := filepath.Join(svgDir, "Check.gox")
	if err := os.WriteFile(checkPath, []byte("mod svg\n\nexport component Check(size int = 24) {\n  return <svg width={size}></svg>\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	loc := findComponentDeclInPath(pkgDir, "Check")
	assertDefinition(t, loc, checkPath, 2)
	decl := lookupComponentDecl(pkgDir, "Check")
	if decl == nil || decl.component == nil || !strings.Contains(decl.markdown(), "component Check(size int = 24)") {
		t.Fatal("expected hover signature for re-exported Check")
	}

	items := exportedComponentsInDir(pkgDir)
	found := false
	for _, it := range items {
		if it.Label == "Check" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected Check in exportedComponentsInDir(%s), got %+v", pkgDir, items)
	}
}
