package vex

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/govex-go/govex/internal/modfile"
)

func setupExtApp(t *testing.T, appAlias string) (*modfile.ModFile, *modfile.ModFile) {
	t.Helper()
	base := t.TempDir()
	extDir := filepath.Join(base, "VexUI")
	if err := os.MkdirAll(extDir, 0o755); err != nil {
		t.Fatal(err)
	}
	extMod := `pkg {
  name -> "vexui"
  entry -> "./entry.gox"
}
`
	if err := os.WriteFile(filepath.Join(extDir, "_mod.gox"), []byte(extMod), 0o644); err != nil {
		t.Fatal(err)
	}
	extEntry := `mod vexui

export component Button() {
  return <button type="button">ok</button>
}
`
	if err := os.WriteFile(filepath.Join(extDir, "entry.gox"), []byte(extEntry), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(extDir, "go.mod"), []byte("module github.com/Nehonix-Team/VexUI\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	appDir := filepath.Join(base, "app")
	if err := os.MkdirAll(filepath.Join(appDir, "components"), 0o755); err != nil {
		t.Fatal(err)
	}
	appMod := "map {\n  " + appAlias + " -> local \"../VexUI/\"\n  comps -> \"./components/\"\n}\n"
	if err := os.WriteFile(filepath.Join(appDir, "_mod.gox"), []byte(appMod), 0o644); err != nil {
		t.Fatal(err)
	}
	appMF, err := modfile.LoadWithOptions(appDir, modfile.LoadOptions{AllowLocalExt: true})
	if err != nil {
		t.Fatalf("load app modfile: %v", err)
	}
	extMF, err := modfile.LoadWithOptions(extDir, modfile.LoadOptions{AllowLocalExt: true})
	if err != nil {
		t.Fatalf("load ext modfile: %v", err)
	}
	return appMF, extMF
}

func TestExtGoImportRewrite(t *testing.T) {
	appMF, extMF := setupExtApp(t, "vexui")

	src := `mod pages
from "vexui" use { Button }
import "vexui/toast"
import t "vexui/theme/forms"

export component Home() {
  _ = toast.Store{}
  _ = t.Config{}
  return <Button />
}
`
	opts := DefaultOptions()
	opts.ModFile = appMF
	opts.GenModule = "__gox_internal__"
	code, err := CompileSource(src, opts)
	if err != nil {
		t.Fatalf("CompileSource failed: %v", err)
	}
	out := string(code)
	for _, want := range []string{
		`"github.com/Nehonix-Team/VexUI/toast"`,
		`t "github.com/Nehonix-Team/VexUI/theme/forms"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("expected rewritten import %s in:\n%s", want, out)
		}
	}

	// Renamed alias (--as ui).
	uiMF, _ := setupExtApp(t, "ui")
	uiSrc := `mod pages
import "ui/toast"

export component Home() {
  _ = toast.Store{}
  return <div>ok</div>
}
`
	uiOpts := DefaultOptions()
	uiOpts.ModFile = uiMF
	uiOpts.GenModule = "__gox_internal__"
	uiCode, err := CompileSource(uiSrc, uiOpts)
	if err != nil {
		t.Fatalf("renamed alias compile failed: %v", err)
	}
	if !strings.Contains(string(uiCode), `"github.com/Nehonix-Team/VexUI/toast"`) {
		t.Fatalf("expected ui/toast rewritten, got:\n%s", string(uiCode))
	}

	// Extension's own .gox file importing its pkg.name subpath.
	extSrc := `mod vexui
import "vexui/toast"

export component Toaster() {
  _ = toast.Store{}
  return <div>ok</div>
}
`
	extOpts := DefaultOptions()
	extOpts.ModFile = extMF
	extOpts.GenModule = "__gox_internal__"
	extCode, err := CompileSource(extSrc, extOpts)
	if err != nil {
		t.Fatalf("ext self compile failed: %v", err)
	}
	if !strings.Contains(string(extCode), `"github.com/Nehonix-Team/VexUI/toast"`) {
		t.Fatalf("expected self vexui/toast rewritten, got:\n%s", string(extCode))
	}

	// Non-extension _mod.gox alias still triggers E002.
	badAliasSrc := `mod pages
import "comps"

export component Home() {
  return <div>ok</div>
}
`
	if _, err := CompileSource(badAliasSrc, opts); err == nil || !strings.Contains(err.Error(), "E002") {
		t.Fatalf("expected E002 for non-extension alias, got: %v", err)
	}

	// Extension internal/ package still triggers E040 in auto-main (__gox_internal__) builds.
	internalSrc := `mod pages
import "vexui/internal/secret"

export component Home() {
  _ = secret.Key
  return <div>ok</div>
}
`
	if _, err := CompileSource(internalSrc, opts); err == nil || !strings.Contains(err.Error(), "E040") {
		t.Fatalf("expected E040 for vexui/internal/secret, got: %v", err)
	}
}
