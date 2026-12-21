package server

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	goxrt "github.com/newoxanamerym/GoVex/pkg/runtime"
)

func testShutdownApp() *App {
	return New("Test", func(ctx *goxrt.Context) goxrt.Component {
		return &counterTestComp{ctx: ctx, count: 1, label: "GoX"}
	})
}

func waitForCond(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestShutdownDrainsInFlightHTTPRequests(t *testing.T) {
	t.Setenv("GOX_ADDR", "")
	app := testShutdownApp()

	requestStarted := make(chan struct{})
	release := make(chan struct{})
	app.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) {
		close(requestStarted)
		<-release
		_, _ = w.Write([]byte("drained"))
	})

	addr := freeLocalAddr(t)
	serveErrCh := make(chan error, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { serveErrCh <- app.ListenAndServeContext(ctx, addr, 5*time.Second) }()

	waitForCond(t, "server to accept connections", func() bool {
		resp, err := http.Get("http://" + addr + "/")
		if err != nil {
			return false
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		return resp.StatusCode == http.StatusOK
	})

	type result struct {
		body string
		err  error
	}
	respCh := make(chan result, 1)
	go func() {
		resp, err := http.Get("http://" + addr + "/slow")
		if err != nil {
			respCh <- result{err: err}
			return
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		respCh <- result{body: string(body), err: err}
	}()

	select {
	case <-requestStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for in-flight request")
	}

	shutdownDone := make(chan error, 1)
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutdownCancel()
	go func() { shutdownDone <- app.Shutdown(shutdownCtx) }()

	// Shutdown must keep draining while the request is still in flight.
	select {
	case err := <-shutdownDone:
		t.Fatalf("Shutdown returned before in-flight request finished: %v", err)
	case <-time.After(150 * time.Millisecond):
	}

	close(release)

	select {
	case res := <-respCh:
		if res.err != nil {
			t.Fatalf("in-flight request failed: %v", res.err)
		}
		if res.body != "drained" {
			t.Fatalf("in-flight request body = %q, want %q", res.body, "drained")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for in-flight response")
	}

	select {
	case err := <-shutdownDone:
		if err != nil {
			t.Fatalf("Shutdown returned error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for Shutdown")
	}

	select {
	case err := <-serveErrCh:
		if err != nil {
			t.Fatalf("ListenAndServeContext returned error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for server to stop")
	}
}

func TestShutdownClosesActiveWebSocketWithGoingAway(t *testing.T) {
	app := testShutdownApp()
	ts := httptest.NewServer(app)
	defer ts.Close()

	conn, br := dialTestWS(t, ts.URL)
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))

	f, err := readWSTestFrame(br) // initial patch
	if err != nil {
		t.Fatalf("read initial patch: %v", err)
	}
	if f.opcode != 0x1 {
		t.Fatalf("first frame opcode = %#x, want text", f.opcode)
	}

	waitForCond(t, "websocket session registration", func() bool { return app.ActiveSessions() == 1 })

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := app.Shutdown(shutdownCtx); err != nil {
		t.Fatalf("Shutdown returned error: %v", err)
	}

	for {
		f, err := readWSTestFrame(br)
		if err != nil {
			t.Fatalf("connection closed before close frame: %v", err)
		}
		if f.opcode != 0x8 {
			continue // e.g. a trailing patch
		}
		if !f.fin {
			t.Fatalf("close frame not final: %+v", f)
		}
		if len(f.payload) < 2 {
			t.Fatalf("close frame payload %v, want 1001 Going Away", f.payload)
		}
		if code := binary.BigEndian.Uint16(f.payload[:2]); code != 1001 {
			t.Fatalf("close code = %d, want 1001 Going Away", code)
		}
		break
	}

	// Server closes the connection after sending the close frame.
	if _, err := readWSTestFrame(br); err == nil {
		t.Fatal("server did not close websocket connection")
	}

	waitForCond(t, "session teardown", func() bool { return app.ActiveSessions() == 0 })

	app.wsMu.Lock()
	tracked := len(app.wsSessions)
	app.wsMu.Unlock()
	if tracked != 0 {
		t.Fatalf("tracked websocket sessions = %d, want 0", tracked)
	}
}

type blockingShutdownComponent struct {
	renderStarted chan struct{}
	releaseRender <-chan struct{}
}

func (c *blockingShutdownComponent) Render(w io.Writer) error {
	select {
	case <-c.renderStarted:
	default:
		close(c.renderStarted)
	}
	<-c.releaseRender
	_, err := io.WriteString(w, "<p>render complete</p>")
	return err
}

func TestShutdownWaitsForActiveWebSocketWorker(t *testing.T) {
	renderStarted := make(chan struct{})
	releaseRender := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseRender) }) }
	app := New("Test", func(*goxrt.Context) goxrt.Component {
		return &blockingShutdownComponent{renderStarted: renderStarted, releaseRender: releaseRender}
	})
	ts := httptest.NewServer(app)
	defer ts.Close()
	defer release()
	conn, _ := dialTestWS(t, ts.URL)
	defer conn.Close()

	select {
	case <-renderStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for the session worker to render")
	}

	// The socket can close immediately, but component code is still running.
	ctx, cancel := context.WithTimeout(context.Background(), 750*time.Millisecond)
	defer cancel()
	if err := app.Shutdown(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Shutdown returned %v while the session worker was blocked; want deadline exceeded", err)
	}
	if got := app.ActiveSessions(); got != 1 {
		t.Fatalf("active sessions while rendering = %d, want 1", got)
	}

	release()
	drainCtx, stopDrain := context.WithTimeout(context.Background(), 5*time.Second)
	defer stopDrain()
	if err := app.Shutdown(drainCtx); err != nil {
		t.Fatalf("Shutdown after the worker finished: %v", err)
	}
	if got := app.ActiveSessions(); got != 0 {
		t.Fatalf("active sessions after shutdown = %d, want 0", got)
	}
}

func TestShutdownRejectsNewWebSocketSessions(t *testing.T) {
	app := testShutdownApp()
	ts := httptest.NewServer(app)
	defer ts.Close()

	if err := app.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown returned error: %v", err)
	}

	resp, err := http.Get(ts.URL + "/_gox/ws")
	if err != nil {
		t.Fatalf("GET /_gox/ws: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusServiceUnavailable)
	}
}

func TestShutdownReturnsWhenContextExpires(t *testing.T) {
	t.Setenv("GOX_ADDR", "")
	app := testShutdownApp()

	requestStarted := make(chan struct{})
	release := make(chan struct{})
	app.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) {
		close(requestStarted)
		<-release
		_, _ = w.Write([]byte("done"))
	})

	addr := freeLocalAddr(t)
	serveErrCh := make(chan error, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { serveErrCh <- app.ListenAndServeContext(ctx, addr, time.Second) }()

	waitForCond(t, "server to accept connections", func() bool {
		resp, err := http.Get("http://" + addr + "/")
		if err != nil {
			return false
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		return true
	})

	go func() {
		resp, err := http.Get("http://" + addr + "/slow")
		if err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
		}
	}()

	select {
	case <-requestStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for in-flight request")
	}

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer shutdownCancel()
	shutdownStart := time.Now()
	err := app.Shutdown(shutdownCtx)
	if err == nil {
		t.Fatal("Shutdown returned nil, want context expiry error")
	}
	if elapsed := time.Since(shutdownStart); elapsed > 4*time.Second {
		t.Fatalf("Shutdown took %v, want bounded return", elapsed)
	}

	close(release)
	cancel()
}

func TestListenAndServeContextSetsReadTimeout(t *testing.T) {
	t.Setenv("GOX_ADDR", "")
	app := testShutdownApp()

	addr := freeLocalAddr(t)
	serveErrCh := make(chan error, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { serveErrCh <- app.ListenAndServeContext(ctx, addr, time.Second) }()

	waitForCond(t, "http server initialized", func() bool {
		return app.httpSrv.Load() != nil
	})

	srv := app.httpSrv.Load()
	if srv.ReadTimeout <= 0 {
		t.Fatalf("ReadTimeout = %v, want > 0", srv.ReadTimeout)
	}
	if srv.ReadHeaderTimeout <= 0 {
		t.Fatalf("ReadHeaderTimeout = %v, want > 0", srv.ReadHeaderTimeout)
	}
	if srv.IdleTimeout <= 0 {
		t.Fatalf("IdleTimeout = %v, want > 0", srv.IdleTimeout)
	}

	cancel()
	select {
	case err := <-serveErrCh:
		if err != nil {
			t.Fatalf("ListenAndServeContext returned error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for server to stop")
	}
}

func freeLocalAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve port: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}
