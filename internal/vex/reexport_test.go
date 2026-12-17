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

	mf, err := modfile.Parse(`pkg { entry -> "./entry.gox" }
map { components -> "./components/" }`)
	if err != nil {
		t.Fatal(err)
	}
	mf.RootDir = dir

	opts := DefaultOptions()
	opts.ModFile = mf
	opts.SourceFile = filepath.Join(dir, "entry.gox")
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

func TestPackageEncapsulation(t *testing.T) {
	appDir := t.TempDir()
	pkgDir := filepath.Join(appDir, ".gox", "pkg", "vex-toast-12345678@v0.1.0")
	compDir := filepath.Join(pkgDir, "src", "components")
	styleDir := filepath.Join(pkgDir, "src", "styles")
	if err := os.MkdirAll(compDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(styleDir, 0o755); err != nil {
		t.Fatal(err)
	}

	toastGox := `mod vex_components

export component Toast(msg string) {
	return <p>{msg}</p>
}

export component InternalModal() {
	return <div>hidden</div>
}
`
	if err := os.WriteFile(filepath.Join(compDir, "toast.gox"), []byte(toastGox), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(styleDir, "toast.css"), []byte(".toast { color: red; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	indexGox := `mod vex_toast

from "components" export { Toast }
from "css" export "toast.css"
`
	if err := os.WriteFile(filepath.Join(pkgDir, "index.gox"), []byte(indexGox), 0o644); err != nil {
		t.Fatal(err)
	}
	pkgMod := `pkg {
	name -> "vex-toast"
	version -> "0.1.0"
	entry -> "./index.gox"
}
map {
	components -> "./src/components/"
	css -> "./src/styles/"
}
`
	if err := os.WriteFile(filepath.Join(pkgDir, "_mod.gox"), []byte(pkgMod), 0o644); err != nil {
		t.Fatal(err)
	}

	appMF, err := modfile.Parse(`map { toast -> "./.gox/pkg/vex-toast-12345678@v0.1.0/" }`)
	if err != nil {
		t.Fatal(err)
	}
	appMF.RootDir = appDir

	opts := DefaultOptions()
	opts.ModFile = appMF
	opts.GenModule = "__gox_internal__"
	opts.SourceFile = filepath.Join(appDir, "App.gox")

	t.Run("consumer can import re-exported component and CSS", func(t *testing.T) {
		appSrc := `mod app

from "toast" use { Toast }
from "toast" use "toast.css"

export component App() {
	return <Toast msg="ok" />
}
`
		out, err := CompileSource(appSrc, opts)
		if err != nil {
			t.Fatalf("CompileSource failed: %v", err)
		}
		if !strings.Contains(string(out), "__gox_internal__/gen/__pkg__/") {
			t.Fatalf("expected isolated __pkg__ import path, got:\n%s", out)
		}
	})

	t.Run("consumer cannot import non-re-exported internal component", func(t *testing.T) {
		appSrc := `mod app

from "toast" use { InternalModal }

export component App() {
	return <InternalModal />
}
`
		_, err := CompileSource(appSrc, opts)
		if err == nil || !strings.Contains(err.Error(), "E031") {
			t.Fatalf("expected E031 for hidden internal component, got: %v", err)
		}
	})

	t.Run("consumer cannot bypass entry via subpath", func(t *testing.T) {
		appSrc := `mod app

from "toast/src/components" use { InternalModal }

export component App() {
	return <InternalModal />
}
`
		_, err := CompileSource(appSrc, opts)
		if err == nil || !strings.Contains(err.Error(), "E036") {
			t.Fatalf("expected E036 for subpath bypass, got: %v", err)
		}
	})

	t.Run("re-export outside package entry fails with E035", func(t *testing.T) {
		appSrc := `mod app

from "toast" export { Toast }
`
		_, err := CompileSource(appSrc, opts)
		if err == nil || !strings.Contains(err.Error(), "E035") {
			t.Fatalf("expected E035 for re-export in non-entry file, got: %v", err)
		}
	})
}
