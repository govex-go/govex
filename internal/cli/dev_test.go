package cli

import (
	"bufio"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestWaitForPortAbortsWhenChildExits(t *testing.T) {
	// Pick an unused ephemeral port so DialTimeout fails immediately.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()

	childDone := make(chan error, 1)
	childDone <- errors.New("exit status 1")
	close(childDone)

	start := time.Now()
	err = waitForPort(addr, 3*time.Second, childDone)
	elapsed := time.Since(start)
	if err == nil || !strings.Contains(err.Error(), "exited before listening") {
		t.Fatalf("expected early exit error, got %v", err)
	}
	if elapsed > 500*time.Millisecond {
		t.Fatalf("waitForPort waited %v instead of aborting promptly on child exit", elapsed)
	}
}

func TestStopChildWaitsAfterKill(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("SIGTERM trap test is Unix-specific")
	}

	// Ignore SIGTERM so stopChild must escalate to SIGKILL after 1s and reap the process.
	cmd := exec.Command("sh", "-c", "trap '' TERM; echo ready; while true; do sleep 1; done")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil || !strings.Contains(line, "ready") {
		t.Fatalf("child failed to arm SIGTERM trap: line=%q err=%v", line, err)
	}

	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
		close(done)
	}()

	r := &devRunner{
		cmd:       cmd,
		childDone: done,
	}
	r.stopChild()

	if cmd.ProcessState == nil {
		t.Fatalf("expected child process to be reaped (ProcessState != nil) before stopChild returned")
	}
	select {
	case <-done:
	default:
		t.Fatal("expected childDone channel to be closed before stopChild returned")
	}
}

func TestScanChangesWatchesGoModAndStaticAssets(t *testing.T) {
	root := t.TempDir()
	staticDir := filepath.Join(root, "public")
	if err := os.MkdirAll(staticDir, 0o755); err != nil {
		t.Fatal(err)
	}

	appGox := `mod __app__
app {
  static = "./public"
}
export component App() {
  return <h1>Hi</h1>
}
`
	write := func(rel, content string, mt time.Time) {
		t.Helper()
		p := filepath.Join(root, rel)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, mt, mt); err != nil {
			t.Fatal(err)
		}
	}

	t0 := time.Now().Add(-10 * time.Second).Truncate(time.Second)
	write("_app.gox", appGox, t0)
	write("go.mod", "module example.com/test\ngo 1.24\n", t0)
	write("public/logo.png", "png1", t0)
	write("notes.txt", "ignored", t0)

	resolvedStatic := resolveAppStaticDir(root)
	if resolvedStatic != staticDir {
		t.Fatalf("resolveAppStaticDir = %q, want %q", resolvedStatic, staticDir)
	}

	snapshot := make(map[string]watchEntry)
	var changed []string
	scanChanges(root, resolvedStatic, snapshot, 1, false, &changed)
	if len(changed) != 0 {
		t.Fatalf("expected no initial changes, got %v", changed)
	}
	if _, ok := snapshot[filepath.Join(root, "notes.txt")]; ok {
		t.Fatalf("notes.txt outside staticDir should not be watched")
	}

	// Update go.mod and static asset, delete _app.gox
	t1 := t0.Add(2 * time.Second)
	write("go.mod", "module example.com/test\ngo 1.25\n", t1)
	write("public/logo.png", "png2", t1)
	if err := os.Remove(filepath.Join(root, "_app.gox")); err != nil {
		t.Fatal(err)
	}

	changed = changed[:0]
	scanChanges(root, resolvedStatic, snapshot, 2, true, &changed)
	slices.Sort(changed)
	want := []string{
		"_app.gox (deleted)",
		"go.mod",
		filepath.Join("public", "logo.png"),
	}
	slices.Sort(want)
	if !slices.Equal(changed, want) {
		t.Fatalf("scanChanges = %v, want %v", changed, want)
	}
}
