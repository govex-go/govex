package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuilderCompilesEncapsulatedPackageAndBridgesGoMod(t *testing.T) {
	dir := t.TempDir()

	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/app\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "_mod.gox"), []byte("map {\n    root  -> \"./core/App.gox\"\n    toast -> \"./.gox/pkg/vex-toast-12345678@v0.1.0/\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "core"), 0o755); err != nil {
		t.Fatal(err)
	}
	appGox := `mod app

from "toast" use { Toast }
from "toast" use "toast.css"

export component App() {
    return (
        <main>
            <Toast title="Hello" />
        </main>
    )
}
`
	if err := os.WriteFile(filepath.Join(dir, "core", "App.gox"), []byte(appGox), 0o644); err != nil {
		t.Fatal(err)
	}

	pkgDir := filepath.Join(dir, ".gox", "pkg", "vex-toast-12345678@v0.1.0")
	if err := os.MkdirAll(filepath.Join(pkgDir, "src", "components"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(pkgDir, "src", "styles"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(pkgDir, "core", "fmtutil"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(pkgDir, "go.mod"), []byte("module github.com/acme/vex-toast\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "core", "fmtutil", "fmtutil.go"), []byte("package fmtutil\n\nfunc Prefix(s string) string { return \"[toast] \" + s }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pkgMod := `pkg {
    name    -> "vex-toast"
    version -> "0.1.0"
    entry   -> "./index.gox"
}
map {
    components -> "./src/components/"
    css        -> "./src/styles/"
}
`
	if err := os.WriteFile(filepath.Join(pkgDir, "_mod.gox"), []byte(pkgMod), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "index.gox"), []byte("mod vex_toast\n\nfrom \"components\" export { Toast }\nfrom \"css\" export \"toast.css\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	toastGox := `mod components

import "github.com/acme/vex-toast/core/fmtutil"

export component Toast(title string) {
    return <div>{fmtutil.Prefix(title)}</div>
}
`
	if err := os.WriteFile(filepath.Join(pkgDir, "src", "components", "Toast.gox"), []byte(toastGox), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "src", "styles", "toast.css"), []byte(".toast { color: blue; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	b, err := NewBuilder(dir)
	if err != nil {
		t.Fatalf("NewBuilder failed: %v", err)
	}
	if _, err := b.Check(); err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if err := b.EnsureGoMod(); err != nil {
		t.Fatalf("EnsureGoMod failed: %v", err)
	}
	goModBytes, err := os.ReadFile(filepath.Join(b.WorkDir, "go.mod"))
	if err != nil {
		t.Fatalf("read .gox/go.mod failed: %v", err)
	}
	goModStr := string(goModBytes)
	if !strings.Contains(goModStr, "require github.com/acme/vex-toast") || !strings.Contains(goModStr, "replace github.com/acme/vex-toast =>") {
		t.Fatalf("expected .gox/go.mod to bridge extension go.mod, got:\n%s", goModStr)
	}
	if _, err := b.Build(filepath.Join(dir, "app-bin"), false); err != nil {
		t.Fatalf("Build failed: %v", err)
	}
}

func TestBuilderTreeShakesUnusedPackageModules(t *testing.T) {
	dir := t.TempDir()

	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/treeshake\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "_mod.gox"), []byte("map {\n    root  -> \"./core/App.gox\"\n    icons -> \"./.gox/pkg/govex-icons-12345678@v0.1.0/\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "core"), 0o755); err != nil {
		t.Fatal(err)
	}
	appGox := `mod app

from "icons" use { Check }

export component App() {
    return <Check />
}
`
	if err := os.WriteFile(filepath.Join(dir, "core", "App.gox"), []byte(appGox), 0o644); err != nil {
		t.Fatal(err)
	}

	pkgDir := filepath.Join(dir, ".gox", "pkg", "govex-icons-12345678@v0.1.0")
	for _, sub := range []string{"icons_check", "icons_unused"} {
		if err := os.MkdirAll(filepath.Join(pkgDir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	pkgMod := `pkg {
    name    -> "icons"
    version -> "0.1.0"
    entry   -> "./index.gox"
}
map {
    icons_check  -> "./icons_check/"
    icons_unused -> "./icons_unused/"
}
`
	if err := os.WriteFile(filepath.Join(pkgDir, "_mod.gox"), []byte(pkgMod), 0o644); err != nil {
		t.Fatal(err)
	}
	indexGox := `mod icons

from "icons_check" export { Check }
from "icons_unused" export { Unused }
`
	if err := os.WriteFile(filepath.Join(pkgDir, "index.gox"), []byte(indexGox), 0o644); err != nil {
		t.Fatal(err)
	}
	checkGox := `mod icons_check

export component Check(size int = 24) {
    return <svg width={size}></svg>
}
`
	if err := os.WriteFile(filepath.Join(pkgDir, "icons_check", "Check.gox"), []byte(checkGox), 0o644); err != nil {
		t.Fatal(err)
	}
	unusedGox := `mod icons_unused

export component Unused(size int = 24) {
    return <svg width={size}></svg>
}
`
	if err := os.WriteFile(filepath.Join(pkgDir, "icons_unused", "Unused.gox"), []byte(unusedGox), 0o644); err != nil {
		t.Fatal(err)
	}

	b, err := NewBuilder(dir)
	if err != nil {
		t.Fatalf("NewBuilder failed: %v", err)
	}
	checked, err := b.Check()
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if checked != 3 {
		t.Fatalf("expected 3 checked files (App.gox, index.gox, Check.gox), got %d", checked)
	}
	stats, err := b.Build(filepath.Join(dir, "app-bin"), false)
	if err != nil {
		t.Fatalf("Build failed: %v", err)
	}
	if stats.GoxCompiled != 3 {
		t.Fatalf("expected 3 compiled .gox files (tree-shaken), got %d", stats.GoxCompiled)
	}
}

func TestBuilderTreeShakesSingleDirWildcardExport(t *testing.T) {
	dir := t.TempDir()

	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/iconsdemo\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "_mod.gox"), []byte("map {\n    root  -> \"./core/App.gox\"\n    icons -> \"./.gox/pkg/govex-icons-12345678@v0.1.0/\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "core"), 0o755); err != nil {
		t.Fatal(err)
	}
	appGox := `mod app

from "icons" use { Check }

export component App() {
    return <Check />
}
`
	if err := os.WriteFile(filepath.Join(dir, "core", "App.gox"), []byte(appGox), 0o644); err != nil {
		t.Fatal(err)
	}

	pkgDir := filepath.Join(dir, ".gox", "pkg", "govex-icons-12345678@v0.1.0")
	svgDir := filepath.Join(pkgDir, "src", "icons")
	if err := os.MkdirAll(svgDir, 0o755); err != nil {
		t.Fatal(err)
	}

	pkgMod := `pkg {
    name    -> "icons"
    version -> "0.1.0"
    entry   -> "./index.gox"
}
map {
    svg -> "./src/icons/"
}
`
	if err := os.WriteFile(filepath.Join(pkgDir, "_mod.gox"), []byte(pkgMod), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "index.gox"), []byte("mod icons\n\nfrom \"svg\" export *\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(svgDir, "Check.gox"), []byte("mod svg\n\nexport component Check(size int = 24) {\n    return <svg width={size}></svg>\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(svgDir, "Unused.gox"), []byte("mod svg\n\nexport component Unused(size int = 24) {\n    return <svg width={size}></svg>\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	b, err := NewBuilder(dir)
	if err != nil {
		t.Fatalf("NewBuilder failed: %v", err)
	}
	checked, err := b.Check()
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if checked != 3 {
		t.Fatalf("expected 3 checked files (App.gox, index.gox, Check.gox), got %d", checked)
	}
	stats, err := b.Build(filepath.Join(dir, "app-bin"), false)
	if err != nil {
		t.Fatalf("Build failed: %v", err)
	}
	if stats.GoxCompiled != 3 {
		t.Fatalf("expected 3 compiled .gox files (file-level tree-shaken), got %d", stats.GoxCompiled)
	}
}
