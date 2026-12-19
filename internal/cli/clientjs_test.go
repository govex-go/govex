package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExportClientJS(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs a GoVex app")
	}
	dir := writeExportFiles(t, t.TempDir(), map[string]string{
		"_mod.gox": "map {\n    root -> \"./core/App.gox\"\n    ui -> \"./core/ui/\"\n}\n",
		"core/ui/Counter.gox": `mod ui

import look "github.com/newoxanamerym/GoVex/pkg/styles"

export component Counter() {
    state n = 0
    return (<button type="button" style={look.Style{Display: "flex"}} onClick={() => n++}>{n}</button>)
}
`,
		"core/ui/Label.gox": `mod ui

export component Label(text string) {
    return (<b>{text}</b>)
}
`,
		"core/App.gox": `mod root

from "ui" use { Counter, Label }

export component App() {
    return (<main><Counter /><Label text="Hello" /></main>)
}
`,
	})
	outDir := filepath.Join(t.TempDir(), "dist")
	var log bytes.Buffer
	if _, err := Export(ExportOptions{ProjectDir: dir, OutDir: outDir, BasePath: "/sub", Log: &log, ClientJS: true}); err != nil {
		t.Fatalf("Export: %v\n%s", err, log.String())
	}
	page := readExported(t, outDir, "index.html")
	for _, want := range []string{
		`<div id="gox-root" data-gox-static=""`, `<button data-gox-client="__gox_internal__/gen/ui.Counter.`, `display:flex`, `<b data-gox-client="__gox_internal__/gen/ui.Label.`, `data-gox-client-props="[&#34;Hello&#34;]">Hello</b>`,
		`src="/sub/_gox/components.js"`, `src="/sub/_gox/client.js"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("index.html is missing %q:\n%s", want, page)
		}
	}
	js := readExported(t, outDir, "_gox/components.js")
	if !strings.Contains(js, `goxComponents["__gox_internal__/gen/ui.Counter.`) || !strings.Contains(js, `goxChildComponents["__gox_internal__/gen/ui.Label"]`) || !strings.Contains(js, `goxComponents["__gox_internal__/gen/ui.Label.`) || !strings.Contains(js, "display:flex") {
		t.Errorf("unexpected components.js:\n%s", js)
	}
	readExported(t, outDir, "_gox/client.js")

	// A build without the option leaves nothing behind.
	b, err := NewBuilder(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Build(filepath.Join(t.TempDir(), "app.exe"), false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(b.GenDir, "ui", "zz_client_0_gox.go")); !os.IsNotExist(err) {
		t.Errorf("the registration is still there: %v", err)
	}
}
