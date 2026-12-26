package server

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"
)

// defaultShutdownTimeout bounds graceful shutdown once a shutdown signal arrives.
const defaultShutdownTimeout = 5 * time.Second

// ListenAndServe starts the GoX HTTP/WebSocket server.
// If GOX_ADDR is set (e.g. by `govex dev`), it overrides addr.
// On SIGINT/SIGTERM it drains in-flight HTTP requests, sends WebSocket close
// frames (1001 Going Away), and shuts down within a bounded timeout.
func (a *App) ListenAndServe(addr string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return a.ListenAndServeContext(ctx, addr, defaultShutdownTimeout)
}

// ListenAndServeContext is ListenAndServe with caller-supplied shutdown trigger
// and a bounded shutdownTimeout for draining HTTP + WebSocket connections.
func (a *App) ListenAndServeContext(ctx context.Context, addr string, shutdownTimeout time.Duration) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if shutdownTimeout <= 0 {
		shutdownTimeout = defaultShutdownTimeout
	}
	if envAddr := os.Getenv("GOX_ADDR"); envAddr != "" {
		addr = envAddr
	}
	display := addr
	if strings.HasPrefix(addr, ":") {
		display = "localhost" + addr
	}
	log.Printf("GoVex server listening on http://%s", display)

	srv := &http.Server{
		Addr:              addr,
		Handler:           a,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	a.httpSrv.Store(srv)
	defer a.httpSrv.CompareAndSwap(srv, nil)

	errCh := make(chan error, 1)
	go func() {
		err := srv.ListenAndServe()
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		shutCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		shutdownErr := a.Shutdown(shutCtx)
		serveErr := <-errCh
		return errors.Join(serveErr, shutdownErr)
	}
}

// Shutdown gracefully stops the server: it stops accepting new connections,
// drains in-flight HTTP requests, and sends active WebSocket sessions a clean
// close frame (1001 Going Away) before closing them. Shutdown returns when all
// connections have drained or ctx expires, whichever comes first.
func (a *App) Shutdown(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}

	a.shutdownMu.Lock()
	defer a.shutdownMu.Unlock()

	a.shuttingDown.Store(true)

	var httpErr, reqErr, wsErr error
	var wg sync.WaitGroup

	if srv := a.httpSrv.Load(); srv != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			httpErr = srv.Shutdown(ctx)
		}()
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		reqErr = a.waitRequests(ctx)
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		wsErr = a.shutdownWebSockets(ctx)
	}()

	wg.Wait()
	return errors.Join(httpErr, reqErr, wsErr)
}

// shutdownWebSockets sends a 1001 Going Away close frame to every active
// WebSocket session, cancels session work, closes connections, and waits for
// session teardown, bounded by ctx.
func (a *App) shutdownWebSockets(ctx context.Context) error {
	a.wsMu.Lock()
	sessions := make([]*wsSession, 0, len(a.wsSessions))
	for s := range a.wsSessions {
		sessions = append(sessions, s)
	}
	a.wsMu.Unlock()

	if len(sessions) == 0 {
		return nil
	}

	closeAll := func() {
		for _, s := range sessions {
			s.cancel()
			_ = s.ws.Close()
		}
	}

	sendsDone := make(chan struct{})
	var sendWG sync.WaitGroup
	for _, s := range sessions {
		sendWG.Add(1)
		go func(s *wsSession) {
			defer sendWG.Done()
			_ = s.ws.WriteClose(wsCloseGoingAway)
			s.cancel()
			_ = s.ws.Close()
		}(s)
	}
	go func() {
		sendWG.Wait()
		close(sendsDone)
	}()

	var shutdownErr error

	select {
	case <-sendsDone:
	case <-ctx.Done():
		shutdownErr = ctx.Err()
		closeAll()
	}

	// Wait directly so a worker that ignores cancellation does not leave
	// an extra shutdown waiter behind after the caller's deadline.
	for _, s := range sessions {
		select {
		case <-s.done:
		case <-ctx.Done():
			closeAll()
			return ctx.Err()
		}
	}

	return shutdownErr
}

// beginRequest registers an in-flight request for shutdown draining.
func (a *App) beginRequest() {
	a.reqMu.Lock()
	a.inFlight++
	a.reqMu.Unlock()
}

// endRequest marks an in-flight request complete, releasing Shutdown when idle.
func (a *App) endRequest() {
	a.reqMu.Lock()
	a.inFlight--
	if a.inFlight == 0 && a.idleCh != nil {
		close(a.idleCh)
		a.idleCh = nil
	}
	a.reqMu.Unlock()
}

// inFlightDone returns a channel closed once no requests are in flight.
func (a *App) inFlightDone() <-chan struct{} {
	a.reqMu.Lock()
	defer a.reqMu.Unlock()
	if a.inFlight == 0 {
		ch := make(chan struct{})
		close(ch)
		return ch
	}
	if a.idleCh == nil {
		a.idleCh = make(chan struct{})
	}
	return a.idleCh
}

// waitRequests blocks until all in-flight requests finish or ctx expires.
func (a *App) waitRequests(ctx context.Context) error {
	select {
	case <-a.inFlightDone():
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// registerWSSession tracks an active WebSocket session for shutdown drain.
// It reports false when shutdown has already begun.
func (a *App) registerWSSession(s *wsSession) bool {
	a.wsMu.Lock()
	defer a.wsMu.Unlock()
	if a.shuttingDown.Load() {
		return false
	}
	if a.wsSessions == nil {
		a.wsSessions = make(map[*wsSession]struct{})
	}
	if a.wsByID == nil {
		a.wsByID = make(map[string]*wsSession)
	}
	a.wsSessions[s] = struct{}{}
	if s.id != "" {
		a.wsByID[s.id] = s
	}
	return true
}

func (a *App) unregisterWSSession(s *wsSession) {
	a.wsMu.Lock()
	delete(a.wsSessions, s)
	if s.id != "" && a.wsByID[s.id] == s {
		delete(a.wsByID, s.id)
	}
	a.wsMu.Unlock()
}

func (a *App) lookupWSSession(id string) *wsSession {
	if id == "" {
		return nil
	}
	a.wsMu.Lock()
	defer a.wsMu.Unlock()
	return a.wsByID[id]
}
