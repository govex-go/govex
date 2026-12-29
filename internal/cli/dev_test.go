package cli

import (
	"bufio"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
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
	case _, ok := <-done:
		if ok {
			t.Fatal("stopChild left the wait result unread")
		}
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

func TestDevProxyHandlerServesOverlayOnQueuedRebuildError(t *testing.T) {
	runner := &devRunner{readyCh: make(chan struct{}), builder: &Builder{ProjectDir: t.TempDir()}}

	upstreamCalled := false
	rp := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamCalled = true
		w.WriteHeader(http.StatusBadGateway)
	})

	handler := newDevProxyHandler(runner, rp)

	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		handler.ServeHTTP(rec, req)
		done <- rec
	}()

	// Give the goroutine a moment to block inside runner.waitReady.
	time.Sleep(15 * time.Millisecond)
	runner.setError("compile", "App.gox: unexpected token")

	rec := <-done
	if upstreamCalled {
		t.Fatalf("expected reverse proxy not to be called when rebuild failed")
	}
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	if !strings.Contains(rec.Body.String(), "App.gox: unexpected token") {
		t.Fatalf("expected error overlay body, got %q", rec.Body.String())
	}
}

func TestNewDevBuilderSetsClientJS(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/test\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := newDevBuilder(DevOptions{ProjectDir: dir, ClientJS: true})
	if err != nil {
		t.Fatalf("newDevBuilder failed: %v", err)
	}
	if !b.ClientJS {
		t.Fatalf("expected Builder.ClientJS to be true")
	}
}

func stylesheetProject(t *testing.T) (*Builder, string) {
	t.Helper()
	dir := t.TempDir()
	for name, src := range map[string]string{
		"_mod.gox":            "map {\n    root -> \"./core/App.gox\"\n    css -> \"./core/styles/\"\n    pub -> \"./public/\"\n}\n",
		"core/App.gox":        "mod app\n\nfrom \"css\" use \"app.css\"\nfrom \"pub\" use \"both.css\"\n\nexport component App() {\n    return (<p>Hi</p>)\n}\n",
		"core/styles/app.css": "p { color: red; }\n",
		"public/both.css":     "p { margin: 0; }\n",
		"public/site.css":     "p { padding: 0; }\n",
	} {
		file := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	b, err := NewBuilder(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := b.CompileGox(); err != nil {
		t.Fatal(err)
	}
	return b, dir
}

func TestCompileGoxReadsAChangedStylesheet(t *testing.T) {
	b, dir := stylesheetProject(t)
	file := filepath.Join(dir, "core", "styles", "app.css")
	if err := os.WriteFile(file, []byte("p { color: rebeccapurple; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := b.CompileGox(); err != nil {
		t.Fatal(err)
	}
	out, err := os.ReadFile(filepath.Join(b.GenDir, "app", "app_gox.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "rebeccapurple") {
		t.Fatal("the generated code still has the old stylesheet")
	}
}

func TestStaticOnlyChange(t *testing.T) {
	b, dir := stylesheetProject(t)
	public := filepath.Join(dir, "public")
	for _, tc := range []struct {
		name    string
		static  string
		changed []string
		want    bool
	}{
		{"stylesheet in the static directory", public, []string{"public/site.css"}, true},
		{"image in the static directory", public, []string{"public/logo.svg"}, true},
		{"imported stylesheet", public, []string{"core/styles/app.css"}, false},
		{"imported stylesheet in the static directory", public, []string{"public/both.css"}, false},
		{"component as well", public, []string{"public/site.css", "core/App.gox"}, false},
		{"deleted file", public, []string{"public/site.css (deleted)"}, false},
		{"no static directory", "", []string{"core/styles/app.css"}, false},
		{"nothing", public, nil, false},
	} {
		if got := b.isStaticOnlyChange(tc.static, tc.changed); got != tc.want {
			t.Errorf("%s: got %t, want %t", tc.name, got, tc.want)
		}
	}
}

func TestDevStatusReportsBuildTime(t *testing.T) {
	r := &devRunner{readyCh: make(chan struct{})}
	r.setRebuilding()
	if st := r.devStatusSnapshot(); st["building"] != true {
		t.Fatalf("status during a build: %v", st)
	}
	time.Sleep(20 * time.Millisecond)
	r.setReady()
	st := r.devStatusSnapshot()
	if st["building"] != false || st["lastReadyMs"].(int64) < 10 {
		t.Fatalf("status after a build: %v", st)
	}
	r.setRebuilding()
	r.setError("Go build error", "boom")
	if st := r.devStatusSnapshot(); st["building"] != false || st["ok"] != false {
		t.Fatalf("status after a failed build: %v", st)
	}
}
