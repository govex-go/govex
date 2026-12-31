package server

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestClientJSModulesParse verifies that every modular source file in
// pkg/server/client/*.js AND the assembled in-memory /_gox/client.js bundle
// are syntactically valid JavaScript, contain no accidental CRLF line endings,
// and preserve the enclosing IIFE envelope.
func TestClientJSModulesParse(t *testing.T) {
	if len(clientJS) == 0 {
		t.Fatal("assembled clientJS is empty")
	}
	if bytes.Contains(clientJS, []byte("\r\n")) {
		t.Fatal("assembled clientJS must normalize CRLF to LF")
	}
	if !strings.HasPrefix(string(clientJS), clientJSHeader) || !strings.HasSuffix(string(clientJS), clientJSFooter) {
		t.Fatal("assembled clientJS is missing IIFE header or footer")
	}

	// Ensure the standalone monolithic client.js file is never reintroduced on disk.
	if _, err := os.Stat("client.js"); !os.IsNotExist(err) {
		t.Fatal("pkg/server/client.js must not exist on disk; edit modular files under pkg/server/client/*.js instead")
	}

	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("this test needs Node in CI")
		}
		t.Skip("Node is not installed")
	}

	tmpBundle := filepath.Join(t.TempDir(), "client.js")
	if err := os.WriteFile(tmpBundle, clientJS, 0o644); err != nil {
		t.Fatalf("write temp bundle: %v", err)
	}
	if out, err := exec.Command(node, "--check", tmpBundle).CombinedOutput(); err != nil {
		t.Errorf("assembled clientJS failed syntax check: %v\n%s", err, out)
	}

	entries, err := os.ReadDir("client")
	if err != nil {
		t.Fatalf("read client/: %v", err)
	}
	jsCount := 0
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".js" {
			continue
		}
		jsCount++
		p := filepath.Join("client", e.Name())
		if out, err := exec.Command(node, "--check", p).CombinedOutput(); err != nil {
			t.Errorf("%s failed syntax check: %v\n%s", p, err, out)
		}
	}
	if jsCount == 0 {
		t.Fatal("no .js modules found in pkg/server/client/")
	}
}
