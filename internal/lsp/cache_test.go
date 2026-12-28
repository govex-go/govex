package lsp

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/govex-go/govex/internal/cli"
)

func TestOlderLSPPreservesNewerSDKAndWarnsOnce(t *testing.T) {
	original := cli.SDKVersion
	t.Cleanup(func() { cli.SDKVersion = original })
	dir := t.TempDir()
	b, err := cli.NewBuilder(dir)
	if err != nil {
		t.Fatal(err)
	}
	cli.SDKVersion = "0.10.0"
	if err := b.RefreshCache(); err != nil {
		t.Fatal(err)
	}
	stamp := filepath.Join(b.WorkDir, "_sdk", ".sdk-stamp")
	before, err := os.ReadFile(stamp)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "core"), 0o755); err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(dir, "core", "App.gox")
	const src = "mod app\nexport component App() { return <div>{missingName}</div> }"
	if err := os.WriteFile(app, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	cli.SDKVersion = "v0.9.0"
	var out bytes.Buffer
	s := NewServer(strings.NewReader(""), &out)
	// Exercise the diagnostic build and gopls setup, even without gopls installed.
	s.publishDiagnostics(pathToFileURI(app), src, true)
	s.diagnosticQueue.wg.Wait()
	t.Setenv("PATH", t.TempDir())
	_, _ = s.gopls.ClientFor(app)
	if got, err := os.ReadFile(stamp); err != nil || !bytes.Equal(got, before) {
		t.Fatalf("LSP replaced the newer SDK: %q (%v)", got, err)
	}
	if !strings.Contains(out.String(), "missingName") {
		t.Fatalf("missing Go compiler diagnostics: %s", out.String())
	}
	warnings := 0
	for _, msg := range readRPCOutput(t, &out) {
		if msg["method"] == "window/showMessage" {
			warnings++
			params := msg["params"].(map[string]any)
			if params["type"] != float64(2) || !strings.Contains(params["message"].(string), "restart govex lsp") {
				t.Errorf("unexpected warning: %v", params)
			}
		}
	}
	if warnings != 1 {
		t.Fatalf("got %d restart warnings, want one", warnings)
	}
}
