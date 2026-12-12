package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGeneratedMainWiresGracefulShutdown(t *testing.T) {
	markers := []string{
		`"os/signal"`,
		`"syscall"`,
		`"time"`,
		`"context"`,
		"signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)",
		"shutdownTimeout := 10 * time.Second",
		"app.ListenAndServeContext(ctx, \":\"+port, shutdownTimeout)",
	}

	t.Run("component app", func(t *testing.T) {
		dir := t.TempDir()
		coreDir := filepath.Join(dir, "core")
		if err := os.MkdirAll(coreDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(coreDir, "App.gox"), []byte(`mod app
export component App() { return <h1>Hi</h1> }
`), 0o644); err != nil {
			t.Fatal(err)
		}

		b, err := NewBuilder(dir)
		if err != nil {
			t.Fatal(err)
		}
		if err := b.ensureAutoMain(); err != nil {
			t.Fatalf("ensureAutoMain: %v", err)
		}

		mainBytes, err := os.ReadFile(filepath.Join(b.WorkDir, "main.go"))
		if err != nil {
			t.Fatalf("read generated main: %v", err)
		}
		mainSrc := string(mainBytes)
		for _, marker := range markers {
			if !strings.Contains(mainSrc, marker) {
				t.Fatalf("generated main missing %q:\n%s", marker, mainSrc)
			}
		}
	})

	t.Run("router app", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "_app.gox"), []byte(`mod __app__
routes {
    _ -> Home
}
`), 0o644); err != nil {
			t.Fatal(err)
		}

		b, err := NewBuilder(dir)
		if err != nil {
			t.Fatal(err)
		}
		if err := b.ensureAutoMain(); err != nil {
			t.Fatalf("ensureAutoMain: %v", err)
		}

		mainBytes, err := os.ReadFile(filepath.Join(b.WorkDir, "main.go"))
		if err != nil {
			t.Fatalf("read generated main: %v", err)
		}
		mainSrc := string(mainBytes)
		for _, marker := range markers {
			if !strings.Contains(mainSrc, marker) {
				t.Fatalf("generated main missing %q:\n%s", marker, mainSrc)
			}
		}
	})
}
