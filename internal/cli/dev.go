package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/govex-go/govex/internal/parser"
)

const (
	// debounce must exceed interval so changes across consecutive polls coalesce
	// into one build instead of flushing between polls.
	devPollInterval = 30 * time.Millisecond
	devDebounce     = 75 * time.Millisecond
)

// DevOptions configures `govex dev`.
type DevOptions struct {
	ProjectDir    string
	Port          int
	InternalPort  int
	ClientJS      bool
	AllowLocalExt bool
	PreviewFile   string
	DevTools      bool
}

func newDevBuilder(opts DevOptions) (*Builder, error) {
	builder, err := NewBuilder(opts.ProjectDir)
	if err != nil {
		return nil, err
	}
	builder.ClientJS = opts.ClientJS
	builder.AllowLocalExt = opts.AllowLocalExt
	builder.PreviewFile = opts.PreviewFile
	return builder, nil
}

// RunDev starts the GoVex development workflow:
//   - Reverse-proxy on :Port holding requests cleanly during binary swaps
//   - Incremental Vex + Go rebuild on .gox/.go/.css file changes
//   - Automatic restart of `.gox/dev-server`
func RunDev(opts DevOptions) error {
	if opts.Port == 0 {
		opts.Port = 3000
	}
	if opts.InternalPort == 0 {
		opts.InternalPort = opts.Port + 1
	}

	builder, err := newDevBuilder(opts)
	if err != nil {
		return err
	}

	devBinName := "dev-server"
	if runtime.GOOS == "windows" {
		devBinName += ".exe"
	}
	binPath := filepath.Join(builder.ProjectDir, ".gox", devBinName)
	internalAddr := fmt.Sprintf("127.0.0.1:%d", opts.InternalPort)
	targetURL, _ := url.Parse("http://" + internalAddr)

	runner := &devRunner{
		builder:      builder,
		binPath:      binPath,
		internalAddr: internalAddr,
		readyCh:      make(chan struct{}),
		devTools:     opts.DevTools,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Initial build & start
	PrintDevBanner(opts.Port, builder.ProjectDir)
	if err := runner.rebuildAndSwap(ctx); err != nil && ctx.Err() == nil {
		stage := classifyErrorStage(err)
		runner.setError(stage, err.Error())
		PrintBuildError(stage, err)
	}

	// Start reverse-proxy (with /_gox/dev-status + live browser Error Overlay)
	rp := httputil.NewSingleHostReverseProxy(targetURL)
	proxyHandler := newDevProxyHandler(runner, rp)

	srv := &http.Server{
		Addr:    fmt.Sprintf(":%d", opts.Port),
		Handler: proxyHandler,
	}

	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Printf("dev proxy error: %v", err)
		}
	}()

	buildQueue := &devBuildQueue{
		ctx: ctx,
		rebuild: func(buildCtx context.Context, _ []string) error {
			return runner.rebuildAndSwap(buildCtx)
		},
		onError: func(err error) {
			stage := classifyErrorStage(err)
			runner.setError(stage, err.Error())
			PrintBuildError(stage, err)
		},
	}

	// File watcher loop (30ms poll + 75ms debounce — zero external deps, works everywhere)
	staticDir := resolveAppStaticDir(builder.ProjectDir)
	go watchLoop(ctx, builder.ProjectDir, devPollInterval, devDebounce, func(changed []string) {
		fmt.Printf("  %s %s\n", Yellow("↻ Changed:"), Bold(strings.Join(changed, ", ")))
		if !builder.HasCustomMain && builder.isStaticOnlyChange(staticDir, changed) {
			if _, err := builder.syncStaticAssets(staticDir); err != nil {
				PrintBuildError("Static Sync Error", err)
				return
			}
			runner.bumpCSSEpoch(strings.Join(changed, ", "))
			fmt.Printf("  %s %s\n", BoldGreen("✓ CSS/Static hot-swapped"), Dim("(no Go rebuild)"))
			return
		}
		runner.setChanged(strings.Join(changed, ", "))
		buildQueue.request(changed)
	})

	<-ctx.Done()
	fmt.Printf("\n  %s\n", Dim("Shutting down GoVex dev..."))
	buildQueue.wait()
	runner.stopChild()
	shutCtx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutCtx); err != nil {
		_ = srv.Close()
	}
	return nil
}

type devRunner struct {
	builder      *Builder
	binPath      string
	internalAddr string
	devTools     bool

	mu           sync.Mutex
	cmd          *exec.Cmd
	childDone    chan error
	ready        bool
	readyCh      chan struct{}
	building     bool
	buildStage   string
	buildStarted time.Time
	lastReadyMs  int64
	lastChanged  string
	cssEpoch     int64
	lastErrStage string
	lastErrMsg   string
}

func (r *devRunner) setChanged(changed string) {
	r.mu.Lock()
	r.lastChanged = changed
	r.mu.Unlock()
}

func (r *devRunner) bumpCSSEpoch(changed string) {
	r.mu.Lock()
	r.cssEpoch++
	r.lastChanged = changed
	r.mu.Unlock()
}

func (r *devRunner) setError(stage, msg string) {
	// Stop the old child process so connected browser tabs immediately see the error overlay
	r.stopChild()
	r.mu.Lock()
	r.building = false
	r.buildStage = stage
	r.lastErrStage = stage
	r.lastErrMsg = msg
	if !r.ready {
		r.ready = true
		close(r.readyCh)
	}
	r.mu.Unlock()
}

func (r *devRunner) devStatusSnapshot() map[string]any {
	r.mu.Lock()
	defer r.mu.Unlock()
	var elapsedMs int64
	if r.building && !r.buildStarted.IsZero() {
		elapsedMs = time.Since(r.buildStarted).Milliseconds()
	}
	return map[string]any{
		"ok":          r.lastErrMsg == "",
		"stage":       r.lastErrStage,
		"error":       r.lastErrMsg,
		"building":    r.building,
		"buildStage":  r.buildStage,
		"elapsedMs":   elapsedMs,
		"lastReadyMs": r.lastReadyMs,
		"changed":     r.lastChanged,
		"cssEpoch":    r.cssEpoch,
	}
}

func (r *devRunner) getError() (string, string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.lastErrStage, r.lastErrMsg
}

func (r *devRunner) setRebuilding() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lastErrStage = ""
	r.lastErrMsg = ""
	r.building, r.buildStarted = true, time.Now()
	if r.ready {
		r.ready = false
		r.readyCh = make(chan struct{})
	}
}

func (r *devRunner) setReady() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.building {
		r.building, r.lastReadyMs = false, time.Since(r.buildStarted).Milliseconds()
	}
	if !r.ready {
		r.ready = true
		close(r.readyCh)
	}
}

func (r *devRunner) waitReady(ctx context.Context) error {
	r.mu.Lock()
	if r.ready {
		r.mu.Unlock()
		return nil
	}
	ch := r.readyCh
	r.mu.Unlock()

	select {
	case <-ch:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(10 * time.Second):
		return fmt.Errorf("timeout waiting for dev server")
	}
}

func (r *devRunner) stopChild() {
	r.mu.Lock()
	cmd := r.cmd
	done := r.childDone
	r.cmd = nil
	r.childDone = nil
	r.mu.Unlock()

	if cmd != nil && cmd.Process != nil {
		if done == nil {
			ch := make(chan error, 1)
			go func() {
				ch <- cmd.Wait()
				close(ch)
			}()
			done = ch
		}
		if runtime.GOOS == "windows" {
			_ = cmd.Process.Kill()
		} else {
			_ = cmd.Process.Signal(syscall.SIGTERM)
			timer := time.NewTimer(1 * time.Second)
			defer timer.Stop()
			select {
			case <-done:
			case <-timer.C:
				_ = cmd.Process.Kill()
			}
		}
		// The waiter sends cmd.Wait's result before closing done. Join it
		// even if the select or waitForPort already consumed the result.
		for range done {
		}
	}
}

// devBuildQueue serializes rebuilds so the fixed .gox/dev-server.next path is
// never written by two builds at once. A newer request cancels the in-flight
// build; superseded builds are discarded without surfacing an error overlay.
type devBuildQueue struct {
	mu      sync.Mutex
	wg      sync.WaitGroup
	ctx     context.Context
	running bool
	cancel  context.CancelFunc
	pending []string
	rebuild func(context.Context, []string) error
	onError func(error)
}

func (q *devBuildQueue) request(changed []string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.ctx.Err() != nil {
		return
	}
	if q.cancel != nil {
		q.cancel()
	}
	q.pending = append(q.pending, changed...)
	if !q.running {
		q.running = true
		q.wg.Add(1)
		go q.loop()
	}
}

func (q *devBuildQueue) loop() {
	defer q.wg.Done()
	for {
		q.mu.Lock()
		if q.ctx.Err() != nil || len(q.pending) == 0 {
			q.running = false
			q.mu.Unlock()
			return
		}
		batch := q.pending
		q.pending = nil
		buildCtx, cancel := context.WithCancel(q.ctx)
		q.cancel = cancel
		q.mu.Unlock()

		err := q.rebuild(buildCtx, batch)

		q.mu.Lock()
		superseded := buildCtx.Err() != nil
		cancel()
		q.cancel = nil
		q.mu.Unlock()

		if err != nil && !superseded && q.onError != nil {
			q.onError(err)
		}
	}
}

func (q *devBuildQueue) wait() {
	q.mu.Lock()
	if q.cancel != nil {
		q.cancel()
	}
	q.mu.Unlock()
	q.wg.Wait()
}

func (r *devRunner) rebuildAndSwap(ctx context.Context) error {
	r.setRebuilding()

	// Build to a temp path first, then swap atomically
	tmpBin := r.binPath + ".next"
	if runtime.GOOS == "windows" {
		tmpBin = strings.TrimSuffix(r.binPath, ".exe") + ".next.exe"
	}
	stats, err := r.builder.BuildContext(ctx, tmpBin, true)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	r.stopChild()
	if runtime.GOOS == "windows" {
		_ = os.Remove(r.binPath)
	}
	if err := os.Rename(tmpBin, r.binPath); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	cmd := exec.Command(r.binPath)
	cmd.Dir = r.builder.ProjectDir
	cmd.Env = append(os.Environ(), "GOX_ADDR="+r.internalAddr, "GOX_DEV=1")
	if r.devTools {
		cmd.Env = append(cmd.Env, "GOX_DEVTOOLS=1")
	}
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start dev-server: %w", err)
	}

	childDone := make(chan error, 1)
	go func() {
		childDone <- cmd.Wait()
		close(childDone)
	}()

	r.mu.Lock()
	r.cmd = cmd
	r.childDone = childDone
	r.mu.Unlock()

	// Wait until the internal TCP port accepts connections (or fail fast if child exits)
	if err := waitForPort(ctx, r.internalAddr, 3*time.Second, childDone); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	r.setReady()
	fmt.Printf("  %s %s\n",
		BoldGreen("✓ Ready"),
		Dim(fmt.Sprintf("(Vex: %d compiled / %d cached in %dms, Go: %dms)",
			stats.GoxCompiled, stats.GoxSkipped, stats.VexTime.Milliseconds(), stats.GoBuildTime.Milliseconds())))
	if len(stats.Client) > 0 {
		PrintClientJS(os.Stdout, stats.Client)
	}
	return nil
}

func classifyErrorStage(err error) string {
	s := err.Error()
	switch {
	case strings.Contains(s, "vex parse"):
		return "Vex Parse Error"
	case strings.Contains(s, "vex compile"), strings.Contains(s, "vex format"):
		return "Vex Compile Error"
	case strings.Contains(s, "go build"):
		return "Go Build Error"
	default:
		return "Build Error"
	}
}

func waitForPort(ctx context.Context, addr string, timeout time.Duration, childDone <-chan error) error {
	deadline := time.Now().Add(timeout)
	timer := time.NewTimer(25 * time.Millisecond)
	defer timer.Stop()

	for time.Now().Before(deadline) {
		if err := ctx.Err(); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err, ok := <-childDone:
			if !ok || err == nil {
				return fmt.Errorf("dev-server exited before listening on %s", addr)
			}
			return fmt.Errorf("dev-server exited before listening on %s: %v", addr, err)
		default:
		}

		conn, err := net.DialTimeout("tcp", addr, 100*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return nil
		}

		wait := time.Until(deadline)
		if wait <= 0 {
			break
		}
		if wait > 25*time.Millisecond {
			wait = 25 * time.Millisecond
		}
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(wait)

		select {
		case <-ctx.Done():
			return ctx.Err()
		case err, ok := <-childDone:
			if !ok || err == nil {
				return fmt.Errorf("dev-server exited before listening on %s", addr)
			}
			return fmt.Errorf("dev-server exited before listening on %s: %v", addr, err)
		case <-timer.C:
		}
	}
	return fmt.Errorf("dev-server did not listen on %s within %s", addr, timeout)
}

type watchEntry struct {
	modTime time.Time
	seen    uint64
}

func resolveAppStaticDir(root string) string {
	data, err := os.ReadFile(filepath.Join(root, "_app.gox"))
	if err != nil {
		return ""
	}
	f, err := parser.Parse(string(data))
	if err != nil || f.App == nil || f.App.Static == "" {
		return ""
	}
	return filepath.Clean(filepath.Join(root, filepath.FromSlash(f.App.Static)))
}

func shouldWatchFile(root, path, name, staticDir string) bool {
	if name == "go.mod" && filepath.Dir(path) == root {
		return true
	}
	if staticDir != "" && (path == staticDir || strings.HasPrefix(path, staticDir+string(filepath.Separator))) {
		return true
	}
	ext := filepath.Ext(name)
	return ext == ".gox" || ext == ".go" || ext == ".css"
}

func watchLoop(ctx context.Context, root string, interval, debounce time.Duration, onChange func(changed []string)) {
	snapshot := make(map[string]watchEntry)
	staticDir := resolveAppStaticDir(root)
	var gen uint64 = 1
	var changed []string
	scanChanges(root, staticDir, snapshot, gen, false, &changed)

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	// Coalesce changes across polls until the filesystem is quiet for `debounce`.
	pending := make(map[string]struct{})
	var timer *time.Timer
	var timerC <-chan time.Time
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()
	arm := func() {
		if timer == nil {
			timer = time.NewTimer(debounce)
		} else {
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(debounce)
		}
		timerC = timer.C
	}
	flush := func() {
		out := make([]string, 0, len(pending))
		for rel := range pending {
			out = append(out, rel)
		}
		slices.Sort(out)
		clear(pending)
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timerC = nil
		onChange(out)
	}

	for {
		select {
		case <-ctx.Done():
			return
		case <-timerC:
			flush()
		case <-ticker.C:
			gen++
			changed = changed[:0]
			scanChanges(root, staticDir, snapshot, gen, true, &changed)
			if len(changed) == 0 {
				continue
			}
			for _, rel := range changed {
				if rel == "_app.gox" || rel == "_app.gox (deleted)" {
					staticDir = resolveAppStaticDir(root)
					break
				}
			}
			for _, rel := range changed {
				pending[rel] = struct{}{}
			}
			arm()
		}
	}
}

func scanChanges(root, staticDir string, snapshot map[string]watchEntry, gen uint64, collect bool, changed *[]string) {
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == ".gox" || name == "node_modules" || name == "dist" || name == "gen" {
				return filepath.SkipDir
			}
			return nil
		}
		if !shouldWatchFile(root, path, d.Name(), staticDir) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		mt := info.ModTime()
		prev, ok := snapshot[path]
		snapshot[path] = watchEntry{modTime: mt, seen: gen}
		if collect && (!ok || !mt.Equal(prev.modTime)) {
			rel, _ := filepath.Rel(root, path)
			*changed = append(*changed, rel)
		}
		return nil
	})
	for path, entry := range snapshot {
		if entry.seen != gen {
			delete(snapshot, path)
			if collect {
				rel, _ := filepath.Rel(root, path)
				*changed = append(*changed, rel+" (deleted)")
			}
		}
	}
}

func newDevProxyHandler(runner *devRunner, rp http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_gox/dev-status" {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			_ = json.NewEncoder(w).Encode(runner.devStatusSnapshot())
			return
		}
		if r.URL.Path == "/_gox/open" {
			handleDevOpenInEditor(w, r, runner.builder.ProjectDir)
			return
		}

		serveDevError := func(stage, errMsg string) {
			if r.URL.Path == "/_gox/ws" {
				http.Error(w, errMsg, http.StatusServiceUnavailable)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(RenderErrorOverlayHTML(runner.builder.ProjectDir, stage, errMsg)))
		}

		if stage, errMsg := runner.getError(); errMsg != "" {
			serveDevError(stage, errMsg)
			return
		}

		if err := runner.waitReady(r.Context()); err != nil {
			if stage, errMsg := runner.getError(); errMsg != "" {
				serveDevError(stage, errMsg)
				return
			}
			http.Error(w, "GoVex dev server is rebuilding...", http.StatusServiceUnavailable)
			return
		}
		if stage, errMsg := runner.getError(); errMsg != "" {
			serveDevError(stage, errMsg)
			return
		}
		rp.ServeHTTP(w, r)
	})
}

// isStaticOnlyChange reports whether every changed file is served from staticDir as it is.
// A stylesheet that a component imports is compiled into the app, so it needs a build.
func (b *Builder) isStaticOnlyChange(staticDir string, changed []string) bool {
	if len(changed) == 0 || staticDir == "" {
		return false
	}
	for _, rel := range changed {
		if strings.HasSuffix(rel, " (deleted)") {
			return false
		}
		abs := filepath.Join(b.ProjectDir, filepath.FromSlash(rel))
		if !strings.HasPrefix(abs, staticDir+string(filepath.Separator)) || b.importsStylesheet(filepath.Base(abs)) {
			return false
		}
	}
	return true
}

// importsStylesheet reports whether a parsed .gox file imports a stylesheet with this name.
func (b *Builder) importsStylesheet(name string) bool {
	for _, src := range b.sources {
		for _, imp := range src.file.GoxImports {
			for _, file := range imp.Files {
				if strings.EqualFold(path.Base(filepath.ToSlash(file)), name) {
					return true
				}
			}
		}
	}
	return false
}

func handleDevOpenInEditor(w http.ResponseWriter, r *http.Request, projectDir string) {
	file := strings.TrimSpace(r.URL.Query().Get("file"))
	if file == "" {
		http.Error(w, "missing file", http.StatusBadRequest)
		return
	}
	line := strings.TrimSpace(r.URL.Query().Get("line"))
	if line == "" {
		line = "1"
	}
	abs := file
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(projectDir, filepath.FromSlash(file))
	}
	abs = filepath.Clean(abs)
	rootClean := filepath.Clean(projectDir)
	if abs != rootClean && !strings.HasPrefix(abs, rootClean+string(filepath.Separator)) {
		http.Error(w, "path outside project", http.StatusForbidden)
		return
	}
	if codeBin, err := exec.LookPath("code"); err == nil {
		_ = exec.Command(codeBin, "-g", abs+":"+line).Start()
	}
	w.WriteHeader(http.StatusNoContent)
}
