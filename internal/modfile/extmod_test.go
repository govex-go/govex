package modfile

import (
	"os"
	"path/filepath"
	"testing"
)

func writeExtFixture(t *testing.T, root, modName, goModule string) string {
	t.Helper()
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	modGox := "pkg {\n  name -> \"" + modName + "\"\n  entry -> \"./entry.gox\"\n}\n"
	if err := os.WriteFile(filepath.Join(root, "_mod.gox"), []byte(modGox), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "entry.gox"), []byte("mod "+modName+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	goMod := "module " + goModule + " // comment\n\ngo 1.24\n"
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestResolveGoModuleAlias(t *testing.T) {
	base := t.TempDir()
	extDir := writeExtFixture(t, filepath.Join(base, "ext"), "vexui", "github.com/Nehonix-Team/VexUI")

	appDir := filepath.Join(base, "app")
	if err := os.MkdirAll(filepath.Join(appDir, "core", "ui"), 0o755); err != nil {
		t.Fatal(err)
	}
	appMod := `map {
  vexui -> local "../ext/"
  ui    -> local "../ext/"
  comps -> "./core/ui/"
}
`
	if err := os.WriteFile(filepath.Join(appDir, "_mod.gox"), []byte(appMod), 0o644); err != nil {
		t.Fatal(err)
	}
	mf, err := LoadWithOptions(appDir, LoadOptions{AllowLocalExt: true})
	if err != nil {
		t.Fatalf("LoadWithOptions app: %v", err)
	}

	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"vexui", "github.com/Nehonix-Team/VexUI", true},
		{"vexui/toast", "github.com/Nehonix-Team/VexUI/toast", true},
		{"ui/theme/forms", "github.com/Nehonix-Team/VexUI/theme/forms", true},
		{"comps", "comps", false},
		{"comps/button", "comps/button", false},
		{"vexui/", "vexui/", false},
		{"vexui/../secret", "vexui/../secret", false},
		{"vexui//toast", "vexui//toast", false},
		{"vexui/./toast", "vexui/./toast", false},
		{"fmt", "fmt", false},
	}
	for _, tc := range cases {
		got, ok := mf.ResolveGoModuleAlias(tc.in)
		if ok != tc.ok || got != tc.want {
			t.Errorf("ResolveGoModuleAlias(%q) = (%q, %v), want (%q, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}

	// Extension's own _mod.gox resolves its pkg.name too.
	extMF, err := LoadWithOptions(extDir, LoadOptions{AllowLocalExt: true})
	if err != nil {
		t.Fatalf("LoadWithOptions ext: %v", err)
	}
	if got, ok := extMF.ResolveGoModuleAlias("vexui/toast"); !ok || got != "github.com/Nehonix-Team/VexUI/toast" {
		t.Fatalf("ext self ResolveGoModuleAlias(vexui/toast) = (%q, %v)", got, ok)
	}
}

func TestReadGoModModulePathQuoted(t *testing.T) {
	p := filepath.Join(t.TempDir(), "go.mod")
	if err := os.WriteFile(p, []byte("module \"example.com/my ext\" // note\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := readGoModModulePath(p); got != "example.com/my ext" {
		t.Fatalf("readGoModModulePath() = %q, want %q", got, "example.com/my ext")
	}
}

func TestPkgGoImportOverrideAndValidation(t *testing.T) {
	base := t.TempDir()
	extDir := filepath.Join(base, "ext-ui")
	if err := os.MkdirAll(extDir, 0o755); err != nil {
		t.Fatal(err)
	}
	extMod := `pkg {
  name -> "vex-ui"
  go_import -> "vexui"
  entry -> "./entry.gox"
}
`
	if err := os.WriteFile(filepath.Join(extDir, "_mod.gox"), []byte(extMod), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(extDir, "entry.gox"), []byte("mod vexui\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(extDir, "go.mod"), []byte("module github.com/Nehonix-Team/VexUI\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	extMF, err := LoadWithOptions(extDir, LoadOptions{AllowLocalExt: true})
	if err != nil {
		t.Fatalf("LoadWithOptions ext: %v", err)
	}
	if extMF.Pkg.GoImport != "vexui" || extMF.Pkg.EffectiveGoImport() != "vexui" {
		t.Fatalf("unexpected pkg GoImport metadata: %+v", extMF.Pkg)
	}
	if got, ok := extMF.ResolveGoModuleAlias("vexui/toast"); !ok || got != "github.com/Nehonix-Team/VexUI/toast" {
		t.Fatalf("ext self go_import resolve = (%q, %v)", got, ok)
	}
	if _, ok := extMF.ResolveGoModuleAlias("vex-ui/toast"); ok {
		t.Fatalf("expected pkg.name fallback not to apply when go_import is explicitly set")
	}

	// Consumer mounts under custom alias "myui": both "myui/*" and extension's "vexui/*" resolve.
	appDir := filepath.Join(base, "app")
	if err := os.MkdirAll(filepath.Join(appDir, "core", "ui"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "_mod.gox"), []byte("map {\n  myui -> local \"../ext-ui/\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	appMF, err := LoadWithOptions(appDir, LoadOptions{AllowLocalExt: true})
	if err != nil {
		t.Fatalf("LoadWithOptions app: %v", err)
	}
	for _, in := range []string{"myui/toast", "vexui/toast"} {
		if got, ok := appMF.ResolveGoModuleAlias(in); !ok || got != "github.com/Nehonix-Team/VexUI/toast" {
			t.Errorf("app ResolveGoModuleAlias(%q) = (%q, %v)", in, got, ok)
		}
	}

	// Consumer already using "vexui" for an unrelated local alias must NOT be shadowed.
	appConflictDir := filepath.Join(base, "app-conflict")
	if err := os.MkdirAll(filepath.Join(appConflictDir, "local_vexui"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appConflictDir, "_mod.gox"), []byte("map {\n  myui -> local \"../ext-ui/\"\n  vexui -> \"./local_vexui/\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	conflictMF, err := LoadWithOptions(appConflictDir, LoadOptions{AllowLocalExt: true})
	if err != nil {
		t.Fatalf("LoadWithOptions conflict app: %v", err)
	}
	if _, ok := conflictMF.ResolveGoModuleAlias("vexui/toast"); ok {
		t.Fatalf("expected unrelated consumer alias 'vexui' not to be overridden by extension go_import")
	}
	if got, ok := conflictMF.ResolveGoModuleAlias("myui/toast"); !ok || got != "github.com/Nehonix-Team/VexUI/toast" {
		t.Fatalf("expected consumer alias 'myui' to resolve, got (%q, %v)", got, ok)
	}

	// Validation errors for invalid go_import values.
	badCases := []struct {
		val      string
		wantCode string
	}{
		{"govex", "E010"},
		{"fmt", "E011"},
		{"VexUI", "E012"},
		{"a/b", "E012"},
		{"", "E012"},
		{"..", "E012"},
	}
	for _, tc := range badCases {
		src := "pkg {\n  name -> \"vex-ui\"\n  go_import -> \"" + tc.val + "\"\n  entry -> \"./entry.gox\"\n}\n"
		if _, err := Parse(src); err == nil {
			t.Errorf("go_import=%q: expected error %s, got nil", tc.val, tc.wantCode)
		} else if !containsCode(err.Error(), tc.wantCode) {
			t.Errorf("go_import=%q: expected code %s, got: %v", tc.val, tc.wantCode, err)
		}
	}
}

func containsCode(msg, code string) bool {
	for i := 0; i+len(code) <= len(msg); i++ {
		if msg[i:i+len(code)] == code {
			return true
		}
	}
	return false
}
