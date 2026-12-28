package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckRefreshCache(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", t.TempDir())
	write := func(name, data string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	userFiles := map[string]string{
		"App.gox":           "mod app\nexport component App() { return <h1>Hello</h1> }",
		"go.mod":            "module example.org/app\n\ngo 1.23\n",
		"go.work":           "go 1.23\nuse .\n",
		".gox/pkg/keep":     "installed package",
		".gox/gen/keep":     "generated app",
		".gox/_auto/go.mod": "auto module",
	}
	for name, data := range userFiles {
		write(name, data)
	}
	if err := runCheck([]string{dir, "--refresh-cache"}); err != nil {
		t.Fatal(err)
	}
	// Leave the valid stamp in place: a normal incremental extraction would skip this.
	write(".gox/_sdk/pkg/runtime/runtime.go", "stale")
	write(".gox/_govex/styles/styles.go", "stale")
	write(".gox/_sdk/obsolete", "stale")
	write(".gox/_govex/obsolete", "stale")
	write(".gox/lsp_shadow_v2/app/shadow.go", "stale")
	if err := runCheck([]string{"--refresh-cache", dir}); err != nil {
		t.Fatal(err)
	}
	for name, want := range userFiles {
		if got, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(got) != want {
			t.Errorf("%s changed: %q (%v)", name, got, err)
		}
	}
	for name, want := range map[string]string{
		"_sdk/pkg/runtime/runtime.go": "package runtime",
		"_govex/styles/styles.go":     "type Style = realstyles.Style",
		"_govex/go.mod":               "go 1.23",
	} {
		if got, err := os.ReadFile(filepath.Join(dir, ".gox", name)); err != nil || !strings.Contains(string(got), want) {
			t.Errorf("%s not regenerated: missing %q (%v)", name, want, err)
		}
	}
	for _, name := range []string{"_sdk/obsolete", "_govex/obsolete", "lsp_shadow_v2"} {
		if _, err := os.Stat(filepath.Join(dir, ".gox", name)); !os.IsNotExist(err) {
			t.Errorf("%s not purged: %v", name, err)
		}
	}
}
