package vex

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/newoxanamerym/GoVex/internal/modfile"
)

func TestCompileFromExportDoesNotPanicOrEmitUnusedImport(t *testing.T) {
	dir := t.TempDir()
	compDir := filepath.Join(dir, "components")
	if err := os.MkdirAll(compDir, 0o755); err != nil {
		t.Fatal(err)
	}
	toastSrc := `mod components

export component Toast(msg string) {
	return <p>{msg}</p>
}
`
	if err := os.WriteFile(filepath.Join(compDir, "toast.gox"), []byte(toastSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	mf, err := modfile.Parse(`map { components -> "./components/" }`)
	if err != nil {
		t.Fatal(err)
	}
	mf.RootDir = dir

	opts := DefaultOptions()
	opts.ModFile = mf
	opts.GenModule = "__gox_internal__"

	t.Run("wildcard export does not panic", func(t *testing.T) {
		src := `mod entry

from "components" export *
`
		out, err := CompileSource(src, opts)
		if err != nil {
			t.Fatalf("CompileSource failed: %v", err)
		}
		if strings.Contains(string(out), "__gox_internal__/gen/components") {
			t.Fatalf("expected wildcard re-export not to emit a local Go import:\n%s", out)
		}
	})

	t.Run("named export does not emit unused local import", func(t *testing.T) {
		src := `mod entry

from "components" export { Toast }
`
		out, err := CompileSource(src, opts)
		if err != nil {
			t.Fatalf("CompileSource failed: %v", err)
		}
		if strings.Contains(string(out), "__gox_internal__/gen/components") {
			t.Fatalf("expected named re-export not to emit a local Go import:\n%s", out)
		}
	})

	t.Run("unknown alias still reports E001", func(t *testing.T) {
		src := `mod entry

from "missing" export *
`
		_, err := CompileSource(src, opts)
		if err == nil || !strings.Contains(err.Error(), "E001") {
			t.Fatalf("expected E001 error for unknown alias, got: %v", err)
		}
	})
}
