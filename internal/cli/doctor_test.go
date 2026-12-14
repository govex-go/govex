package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDoctorHealthyProject(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "_app.gox"), []byte("mod app\n\nexport component App() { return <h1>Hello</h1>\n}"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module testapp\n\ngo 1.22\n"), 0o644)

	code := Doctor(dir)
	if code != 0 {
		t.Fatalf("expected exit code 0 for healthy project, got %d", code)
	}
}

func TestDoctorMissingAppGox(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module testapp\n\ngo 1.22\n"), 0o644)

	code := Doctor(dir)
	if code == 0 {
		t.Fatalf("expected exit code 1 for missing _app.gox, got %d", code)
	}
}

func TestDoctorModGoxNoGoMod(t *testing.T) {
	for _, name := range []string{"_mod.gox", "_mods.gox"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, name), []byte("map {\n\troot -> \"./App.gox\"\n}"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "App.gox"), []byte("mod app\n\nexport component App() { return <h1>Hello</h1>\n}"), 0o644); err != nil {
				t.Fatal(err)
			}
			if code := Doctor(dir); code != 0 {
				t.Fatalf("Doctor returned %d for %s without go.mod; want 0", code, name)
			}
		})
	}
}

func TestDoctorNoGoModNoAppGox(t *testing.T) {
	dir := t.TempDir()

	code := Doctor(dir)
	if code == 0 {
		t.Fatalf("expected exit code 1 for project with neither go.mod nor _mod.gox, got %d", code)
	}
}

func TestDoctorShortAppGox(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "_app.gox"), []byte("x"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module testapp\n\ngo 1.22\n"), 0o644)

	code := Doctor(dir)
	if code == 0 {
		t.Fatalf("expected exit code 1 for short _app.gox, got %d", code)
	}
}

func TestDoctorMalformedGoMod(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "_app.gox"), []byte("mod app\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "go.mod"), []byte("not-a-module\n"), 0o644)

	code := Doctor(dir)
	if code == 0 {
		t.Fatalf("expected exit code 1 for malformed go.mod, got %d", code)
	}
}

func TestDoctorMissingGoModWithAppGox(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "_app.gox"), []byte("mod app\n"), 0o644)

	code := Doctor(dir)
	if code == 0 {
		t.Fatalf("expected exit code 1 for missing go.mod/_mod.gox, got %d", code)
	}
}

func TestDoctorFindsBuilderEntrypoints(t *testing.T) {
	for _, tc := range []struct {
		name, path, manifest string
	}{
		{"core fallback", "core/App.gox", ""},
		{"src fallback", "src/App.gox", ""},
		{"root alias", "pages/Start.gox", "map {\n root -> \"./pages/Start.gox\"\n}\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, tc.path)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("\n// Entry point\n/* Module */\nmod app\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module testapp\n\ngo 1.22\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if tc.manifest != "" {
				if err := os.WriteFile(filepath.Join(dir, "_mod.gox"), []byte(tc.manifest), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if got := Doctor(dir); got != 0 {
				t.Fatalf("Doctor returned %d for %s; want 0", got, tc.path)
			}
		})
	}
}

func TestDoctorAcceptsMinimalScaffold(t *testing.T) {
	dir := t.TempDir()
	if _, err := InitProject(InitOptions{Dir: dir, Template: "minimal"}); err != nil {
		t.Fatal(err)
	}
	if got := Doctor(dir); got != 0 {
		t.Fatalf("Doctor returned %d for the minimal scaffold; want 0", got)
	}
}
