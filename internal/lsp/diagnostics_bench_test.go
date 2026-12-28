package lsp

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// BenchmarkTypecheckGenerated measures the LSP's generated-main diagnostic build.
func BenchmarkTypecheckGenerated(b *testing.B) {
	dir := b.TempDir()
	core := filepath.Join(dir, "core")
	if err := os.Mkdir(core, 0o755); err != nil {
		b.Fatal(err)
	}
	path := filepath.Join(core, "App.gox")
	const app = "mod App\nexport component App() { return <div /> }\n"
	if err := os.WriteFile(path, []byte(app), 0o644); err != nil {
		b.Fatal(err)
	}
	for i := 0; i < 80; i++ {
		p := filepath.Join(core, fmt.Sprintf("Helper%d.gox", i))
		text := fmt.Sprintf("mod App\nexport component Helper%d() { return <div /> }\n", i)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			b.Fatal(err)
		}
	}
	m := newGoplsManager()
	if d := m.typecheckGoInProject(path, app); len(d) != 0 {
		b.Fatalf("warm-up diagnostics: %v", d)
	}
	if _, err := os.Stat(filepath.Join(dir, ".gox", "_auto", "main.go")); err != nil {
		b.Fatalf("warm-up did not generate the main: %v", err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if d := m.typecheckGoInProject(path, app); len(d) != 0 {
			b.Fatalf("unexpected diagnostics: %v", d)
		}
	}
}
