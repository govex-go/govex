package lsp

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Hold the real diagnostic build subprocess at a controlled barrier, then
// send an unrelated LSP request. A synchronous build cannot read that request.
func TestLSPRespondsWhileGoDiagnosticsBuildIsRunning(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture uses a POSIX shell")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0755); err != nil {
		t.Fatal(err)
	}
	entered := filepath.Join(dir, "entered")
	release := filepath.Join(dir, "release")
	t.Setenv("DOT_TEST_ENTERED", entered)
	t.Setenv("DOT_TEST_RELEASE", release)
	t.Setenv("PATH", bin)
	t.Setenv("HOME", dir)
	script := "#!/bin/sh\nif [ \"$1\" = build ]; then\n  : > \"$DOT_TEST_ENTERED\"\n  while [ ! -f \"$DOT_TEST_RELEASE\" ]; do /bin/sleep 0.01; done\nfi\n"
	if err := os.WriteFile(filepath.Join(bin, "go"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	core := filepath.Join(dir, "core")
	if err := os.Mkdir(core, 0755); err != nil {
		t.Fatal(err)
	}
	src := "mod app\nexport component App() { return <div /> }\n"
	path := filepath.Join(core, "App.gox")
	if err := os.WriteFile(path, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}

	pr, pw := io.Pipe()
	rr, rw := io.Pipe()
	done := make(chan struct{})
	srv := NewServer(pr, rw)
	go func() { _ = srv.Serve(); _ = rw.Close(); close(done) }()
	replies := make(chan map[string]any, 32)
	go func() {
		defer close(replies)
		br := bufio.NewReader(rr)
		for {
			frame, err := readLSPFrame(br)
			if err != nil {
				return
			}
			var m map[string]any
			if json.Unmarshal(frame, &m) == nil {
				replies <- m
			}
		}
	}()
	defer func() {
		_ = os.WriteFile(release, nil, 0644)
		_ = pw.Close()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("server did not exit")
		}
		_ = rr.Close()
	}()
	write := func(msg map[string]any) {
		b, _ := json.Marshal(msg)
		_, _ = fmt.Fprintf(pw, "Content-Length: %d\r\n\r\n%s", len(b), b)
	}
	write(map[string]any{"jsonrpc": "2.0", "method": "textDocument/didOpen", "params": map[string]any{"textDocument": map[string]any{"uri": pathToFileURI(path), "text": src}}})
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(entered); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("diagnostic build did not start")
		}
		time.Sleep(10 * time.Millisecond)
	}
	go write(map[string]any{"jsonrpc": "2.0", "id": 41, "method": "initialize", "params": map[string]any{}})
	timeout := time.After(time.Second)
	for {
		select {
		case m, ok := <-replies:
			if !ok {
				t.Fatal("server stopped")
			}
			if m["id"] == float64(41) {
				return
			}
		case <-timeout:
			t.Fatal("LSP request blocked by running Go diagnostic build")
		}
	}
}

// Replacing a pending diagnostic build must discard its result, then report
// the newly saved document. This uses the real build call and error mapping.
func TestAsyncDiagnosticsDiscardSupersededBuild(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture uses a POSIX shell")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0755); err != nil {
		t.Fatal(err)
	}
	entered := filepath.Join(dir, "entered")
	release := filepath.Join(dir, "release")
	t.Setenv("DOT_TEST_ENTERED", entered)
	t.Setenv("DOT_TEST_RELEASE", release)
	t.Setenv("PATH", bin)
	t.Setenv("HOME", dir)
	script := `#!/bin/sh
if [ "$1" = build ]; then
    if [ ! -f "$DOT_TEST_ENTERED" ]; then
        : > "$DOT_TEST_ENTERED"
        while [ ! -f "$DOT_TEST_RELEASE" ]; do /bin/sleep 0.01; done
        echo 'core/App.gox:2:1: stale diagnostic' >&2
    else
        echo 'core/App.gox:2:1: latest diagnostic' >&2
    fi
    exit 1
fi
`
	if err := os.WriteFile(filepath.Join(bin, "go"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	core := filepath.Join(dir, "core")
	if err := os.Mkdir(core, 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(core, "App.gox")
	src := "mod app\nexport component App() { return <div /> }\n"
	if err := os.WriteFile(path, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	uri := pathToFileURI(path)
	var out bytes.Buffer
	srv := NewServer(strings.NewReader(""), &out)
	defer func() { _ = os.WriteFile(release, nil, 0644); srv.stopDiagnostics() }()
	srv.docs[uri] = src
	srv.publishDiagnostics(uri, src, true)
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(entered); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("old diagnostic build did not start")
		}
		time.Sleep(10 * time.Millisecond)
	}
	newSrc := strings.Replace(src, "<div />", "<span />", 1)
	if err := os.WriteFile(path, []byte(newSrc), 0644); err != nil {
		t.Fatal(err)
	}
	removeOld, _ := json.Marshal(map[string]any{"textDocument": map[string]any{"uri": uri}, "contentChanges": []map[string]any{{"text": newSrc}}})
	srv.handleMessage(rpcMessage{Method: "textDocument/didChange", Params: removeOld})
	save, _ := json.Marshal(map[string]any{"textDocument": map[string]any{"uri": uri}})
	srv.handleMessage(rpcMessage{Method: "textDocument/didSave", Params: save})
	finished := make(chan struct{})
	go func() { srv.diagnosticQueue.wg.Wait(); close(finished) }()
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("new diagnostics did not finish")
	}
	if strings.Contains(out.String(), "stale diagnostic") {
		t.Fatalf("old result was published: %s", out.String())
	}
	if !strings.Contains(out.String(), "latest diagnostic") {
		t.Fatalf("new result missing: %s", out.String())
	}
}
