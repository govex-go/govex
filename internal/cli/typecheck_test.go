package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTypecheckReportsHandlerAndUnreferencedSibling(t *testing.T) {
	dir := writeExportFiles(t, t.TempDir(), map[string]string{
		"go.mod": "module example.org/app\n\ngo 1.24\n",
		"core/App.gox": `mod __app__

func submit() {}

export component App() {
	return <form onSubmit={(e) => { submit() }}><button type="submit">Submit</button></form>
}
`,
		"core/theme/theme.go": "package theme\ntype Style struct{ Shadow string }\nvar Box = Style{BoxShadow: \"x\"}\n",
	})
	b, err := NewBuilder(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Check(); err != nil {
		t.Fatalf("Vex-only check: %v", err)
	}
	err = b.Typecheck()
	if err == nil {
		t.Fatal("expected type errors")
	}
	msg := filepath.ToSlash(err.Error())
	for _, want := range []string{"core/App.gox:6:", "declared and not used: e", "core/theme/theme.go:3:", "BoxShadow"} {
		if !strings.Contains(msg, want) || strings.Contains(msg, "_gox.go:") {
			t.Fatalf("want %q and no generated path, got %s", want, msg)
		}
	}
	writeExportFiles(t, dir, map[string]string{
		"core/App.gox":        "mod app\nexport component App() { return <p>Hello</p> }\n",
		"core/theme/theme.go": "package theme\nvar Shadow = \"x\"\n",
	})
	if err := b.Typecheck(); err != nil {
		t.Fatalf("retry after fixing sources: %v", err)
	}
	if n, skipped, _, err := b.CompileGox(); err != nil || n != 0 || skipped != 1 {
		t.Fatalf("cache after typecheck: compiled %d, skipped %d, err %v", n, skipped, err)
	}
}

func TestTypecheckCustomMainIncludesUnreferencedGeneratedPackage(t *testing.T) {
	dir := writeExportFiles(t, t.TempDir(), map[string]string{
		"go.mod":     "module example.org/custom\n\ngo 1.24\n",
		"main.go":    "package main\nfunc main() {}\n",
		"Unused.gox": "mod widgets\nexport component Widget() { return <p>{missingName}</p> }\n",
	})
	b, err := NewBuilder(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Typecheck(); err == nil || !strings.Contains(err.Error(), "Unused.gox:2:") {
		t.Fatalf("missing generated package diagnostic: %v", err)
	}
}

func TestTypecheckExtensionNeedsNoAppOrExecutable(t *testing.T) {
	dir := writeExportFiles(t, t.TempDir(), map[string]string{
		"_mod.gox":      "pkg {\n name -> \"widgets\"\n entry -> \"./index.gox\"\n}\nmap {\n ui -> \"./ui/\"\n}\n",
		"index.gox":     "mod widgets\nfrom \"ui\" export { Widget }\n",
		"ui/Widget.gox": "mod ui\nexport component Widget() { return <span>Widget</span> }\n",
	})
	b, err := NewBuilder(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Typecheck(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(b.AutoDir, "main.go")); !os.IsNotExist(err) {
		t.Fatal("typecheck should not generate an application entrypoint")
	}
}
