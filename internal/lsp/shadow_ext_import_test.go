package lsp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/govex-go/govex/internal/modfile"
)

func TestShadowRewritesExtGoImports(t *testing.T) {
	base := t.TempDir()
	extDir := filepath.Join(base, "VexUI")
	if err := os.MkdirAll(extDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(extDir, "_mod.gox"), []byte("pkg {\n  name -> \"vexui\"\n  entry -> \"./entry.gox\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(extDir, "entry.gox"), []byte("mod vexui\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(extDir, "go.mod"), []byte("module github.com/Nehonix-Team/VexUI\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	appDir := filepath.Join(base, "app")
	if err := os.MkdirAll(filepath.Join(appDir, "components"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "_mod.gox"), []byte("map {\n  vexui -> local \"../VexUI/\"\n  comps -> \"./components/\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mf, err := modfile.LoadWithOptions(appDir, modfile.LoadOptions{AllowLocalExt: true})
	if err != nil {
		t.Fatalf("LoadWithOptions: %v", err)
	}

	src := strings.Join([]string{
		`mod pages`,
		`from "vexui" use { Button }`,
		`import "vexui/toast"`,
		`import t "vexui/theme"`,
		`import (`,
		`	"fmt"`,
		`	"vexui/icons"`,
		`	"govex/styles"`,
		`)`,
		`export component Home() {`,
		`	msg := "vexui/toast"`,
		`	_ = fmt.Sprint(msg)`,
		`	return <div>{msg}</div>`,
		`}`,
	}, "\n")

	doc := buildShadowGoWithMod(src, mf)
	gotLines := strings.Split(doc.Code, "\n")
	if len(gotLines) != len(strings.Split(src, "\n")) {
		t.Fatalf("line count changed: got %d, want %d", len(gotLines), len(strings.Split(src, "\n")))
	}
	checks := map[int]string{
		2: `import "github.com/Nehonix-Team/VexUI/toast"`,
		3: `import t "github.com/Nehonix-Team/VexUI/theme"`,
		6: `	"github.com/Nehonix-Team/VexUI/icons"`,
		7: `	"github.com/govex-go/govex/pkg/styles"`,
	}
	for idx, want := range checks {
		if gotLines[idx] != want {
			t.Errorf("line %d = %q, want %q", idx+1, gotLines[idx], want)
		}
	}
	if !strings.Contains(gotLines[10], `msg := "vexui/toast"`) {
		t.Errorf("string literal must not be rewritten, got line 11: %q", gotLines[10])
	}

	// Diagnostics: extension Go import alias produces no E002; regular alias still produces E002.
	pagePath := filepath.Join(appDir, "Home.gox")
	diagsOK := ValidateDocument(pagePath, src)
	for _, d := range diagsOK {
		if d.Code == "E002" {
			t.Fatalf("unexpected E002 for extension Go import: %+v", d)
		}
	}
	badSrc := "mod pages\nimport \"comps\"\nexport component Home() { return <div>x</div> }\n"
	diagsBad := ValidateDocument(pagePath, badSrc)
	foundE002 := false
	for _, d := range diagsBad {
		if d.Code == "E002" {
			foundE002 = true
		}
	}
	if !foundE002 {
		t.Fatalf("expected E002 for non-extension alias, got: %+v", diagsBad)
	}
}
