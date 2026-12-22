package vex

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/newoxanamerym/GoVex/internal/modfile"
)

// An unused `from "ui" use { Btn }` must not leak its Go import into the generated
// file: Go rejects unused imports at build time (issue #362).
func TestUnusedNamedGoxImportIsNotEmitted(t *testing.T) {
	dir := t.TempDir()
	uiDir := filepath.Join(dir, "core", "components")
	_ = os.MkdirAll(uiDir, 0o755)
	_ = os.WriteFile(filepath.Join(uiDir, "Btn.gox"), []byte(`mod ui
export component Btn() {
    return <button type="button">Go</button>
}
`), 0o644)

	mf, err := modfile.Parse(`map { ui -> "./core/components/" }`)
	if err != nil {
		t.Fatal(err)
	}
	mf.RootDir = dir

	opts := DefaultOptions()
	opts.ModFile = mf
	opts.GenModule = "__gox_internal__"

	src := `mod app
from "ui" use { Btn }
export component App() { return <div>Hi</div> }
`
	out, err := CompileSource(src, opts)
	if err != nil {
		t.Fatalf("unused named import should compile, got: %v", err)
	}
	if strings.Contains(string(out), "__gox_internal__/gen/ui") {
		t.Fatalf("unused named import leaked into generated Go (unused import would fail go build):\n%s", out)
	}

	// Used named import must still be emitted.
	usedSrc := `mod app
from "ui" use { Btn }
export component App() { return <div><Btn /></div> }
`
	out, err = CompileSource(usedSrc, opts)
	if err != nil {
		t.Fatalf("used named import should compile, got: %v", err)
	}
	if !strings.Contains(string(out), `"__gox_internal__/gen/ui"`) {
		t.Fatalf("used named import missing from generated Go:\n%s", out)
	}
}
