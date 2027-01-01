package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	goxrt "github.com/govex-go/govex/pkg/runtime"
)

type viewportPayload struct {
	Width  int  `json:"width"`
	Height int  `json:"height"`
	Touch  bool `json:"touch"`
}

// Wire protocol messages
type clientMessage struct {
	Type     string            `json:"type"`
	ID       string            `json:"id"`
	Seq      uint64            `json:"seq,omitempty"`
	Gen      int64             `json:"gen,omitempty"` // Gen of the page the event was sent from, -1 if from an earlier session
	Path     string            `json:"path"`
	Binds    map[string]string `json:"binds"`
	Value    any               `json:"value"`
	Error    string            `json:"error"`
	Steps    []replayStep      `json:"steps,omitempty"` // For "replay"
	Viewport *viewportPayload  `json:"viewport,omitempty"`
	Dark     *bool             `json:"dark,omitempty"`
}

type darkPayload struct {
	Enabled bool `json:"enabled"`
	Persist bool `json:"persist"`
}

type serverMessage struct {
	Type      string                `json:"type"`
	ID        string                `json:"id,omitempty"`
	Ack       uint64                `json:"ack,omitempty"`
	Target    string                `json:"target,omitempty"`
	HTML      string                `json:"html,omitempty"`
	Keep      *[2]int               `json:"keep,omitempty"`  // See splitPatch
	Parts     []patchPart           `json:"parts,omitempty"` // Instead of HTML, see diffPage
	Gen       int64                 `json:"gen,omitempty"`   // Numbers each version of the page HTML
	CSS       *string               `json:"css,omitempty"`
	Title     string                `json:"title,omitempty"`
	Head      *string               `json:"head,omitempty"`
	URL       string                `json:"url,omitempty"`
	Replace   bool                  `json:"replace,omitempty"`
	Nav       bool                  `json:"nav,omitempty"`
	Viewport  bool                  `json:"viewport,omitempty"`
	TrackDark bool                  `json:"trackDark,omitempty"`
	Dark      *darkPayload          `json:"dark,omitempty"`
	Events    []goxrt.EmittedEvent  `json:"events,omitempty"`
	Effects   *[]goxrt.ClientEffect `json:"effects,omitempty"`
	DevTools  *devToolsSnapshot     `json:"devtools,omitempty"`
	Code      string                `json:"code,omitempty"`
	Vars      map[string]any        `json:"vars,omitempty"`
	Message   string                `json:"message,omitempty"`
}

type devToolsSnapshot struct {
	Scopes     []goxrt.ScopeTiming `json:"scopes,omitempty"`
	PatchBytes int                 `json:"patchBytes"`
	Effects    int                 `json:"effects"`
}

type jsEvalResult struct {
	val any
	err error
}

const maxHandlerGenerations = 16

type genHandlerEntry struct {
	gen      int64
	handlers map[string]func(args []any)
}

// wsSession manages one live browser tab's WebSocket connection, component instance, and @js bridge.
type wsSession struct {
	id               string
	app              *App
	ws               *wsConn
	ctx              context.Context
	cancel           context.CancelFunc
	rtCtx            *goxrt.Context
	comp             goxrt.Component
	events           chan clientMessage
	bindNotify       chan struct{}
	dirtyNotify      chan struct{} // Wakes the session worker when a render is due
	updNotify        chan struct{} // Wakes the session worker when ctx.Update callbacks are queued
	renderMu         sync.Mutex
	lastHTML         string
	ssrHash          string // SSR digest sent by client.js on initial connect to skip redundant HTML
	clientSynced     bool   // True once client.js holds server-exact pageHTML for splitPatch
	partial          bool   // The browser can rebuild the page from a partial patch
	parts            bool   // The browser can also rebuild it from several parts
	gen              int64  // Version of lastHTML; only the session worker changes it
	genHandlers      []genHandlerEntry
	lastCSS          string
	lastTitle        string
	lastHead         string
	lastEffects      []goxrt.ClientEffect
	lastPath         string
	lastDark         *bool
	navMu            sync.Mutex
	pendingURL       string
	pendingReplace   bool
	lastAckSeq       atomic.Uint64
	lastSentAck      uint64
	bindMu           sync.Mutex
	pendingBinds     map[string]string
	pendingBindSeq   uint64
	updateMu         sync.Mutex
	pendingUpdates   []func() // ctx.Update callbacks waiting for the session worker, in queue order
	workerAppliedSeq uint64
	replayed         atomic.Bool // Enforces one-shot client replay per WebSocket session
	evalSeq          atomic.Uint64
	pendingMu        sync.Mutex
	pending          map[string]chan jsEvalResult
	runDone          chan struct{} // Closed when the session worker exits; nil until it starts
	done             chan struct{} // Closed after both the worker and connection have been torn down
}

const (
	wsPingInterval      = 25 * time.Second
	wsReadTimeout       = 60 * time.Second
	wsCloseDrainTimeout = 250 * time.Millisecond
	wsEventQueueSize    = 64

	// wsUpdateQueueLimit caps the ctx.Update callbacks waiting for one session's
	// worker; Update returns false instead of queueing more.
	wsUpdateQueueLimit = 1024
)

// wsOriginAllowed enforces, in order, an explicit CheckOrigin hook, the
// AllowedOrigins allowlist, and finally strict same-origin validation. The
// same-origin check uses the effective host, so deployments behind a trusted
// reverse proxy (TrustProxy/TrustedProxies) validate against X-Forwarded-Host.
func (a *App) wsOriginAllowed(r *http.Request) bool {
	if a.CheckOrigin != nil {
		if !a.CheckOrigin(r) {
			return false
		}
		if len(a.AllowedOrigins) == 0 {
			return true
		}
	}
	if len(a.AllowedOrigins) > 0 {
		return originAllowed(r.Header.Get("Origin"), a.AllowedOrigins)
	}
	return a.checkSameOrigin(r)
}

func (a *App) handleWS(w http.ResponseWriter, r *http.Request) {
	if !a.wsOriginAllowed(r) {
		http.Error(w, "websocket origin not allowed", http.StatusForbidden)
		return
	}
	if a.shuttingDown.Load() {
		http.Error(w, "server shutting down", http.StatusServiceUnavailable)
		return
	}

	for {
		cur := a.activeSessions.Load()
		if a.MaxSessions > 0 && cur >= int64(a.MaxSessions) {
			http.Error(w, "too many active sessions", http.StatusServiceUnavailable)
			return
		}
		if a.activeSessions.CompareAndSwap(cur, cur+1) {
			break
		}
	}

	ws, err := upgradeWebSocketExt(w, r, a.WSCompression)
	if err != nil {
		a.activeSessions.Add(-1)
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	ws.SetLimits(a.MaxMessageBytes, a.MaxEventRate, a.EventBurst)

	ctx, cancel := context.WithCancel(r.Context())
	sess := &wsSession{
		id:          r.URL.Query().Get("sid"),
		app:         a,
		ws:          ws,
		ctx:         ctx,
		cancel:      cancel,
		rtCtx:       goxrt.NewContext(),
		events:      make(chan clientMessage, wsEventQueueSize),
		bindNotify:  make(chan struct{}, 1),
		dirtyNotify: make(chan struct{}, 1),
		updNotify:   make(chan struct{}, 1),
		pending:     make(map[string]chan jsEvalResult),
		done:        make(chan struct{}),
	}
	// Asked for by client.js, because a tab opened before an upgrade still runs the old one.
	q := r.URL.Query()
	partial := q.Get("partial")
	sess.partial = partial == "1" || partial == "2"
	sess.parts = partial == "2"
	sess.ssrHash = q.Get("ssr")
	loc, tzName := resolveBrowserLocation(q.Get("tz"), q.Get("tzo"))
	sess.rtCtx.SetTimeLocation(loc, tzName)
	sess.rtCtx.ReqCtx = ctx
	sess.rtCtx.Bridge = sess
	sess.rtCtx.OnUpdate = sess.queueUpdate
	sess.rtCtx.InitViewportFromHeaders(r.UserAgent(), r.Header.Get("Sec-CH-UA-Mobile"))

	if !a.registerWSSession(sess) {
		a.activeSessions.Add(-1)
		cancel()
		_ = ws.Close()
		return
	}

	// Registered before the component is mounted, so a panic in its constructor
	// still releases the connection and the session slot.
	defer func() {
		cancel()
		ws.drainBeforeClose(wsCloseDrainTimeout)
		_ = ws.Close()
		sess.failAllPending(errors.New("websocket disconnected"))
		// A failed mount never starts the worker. Otherwise keep tracking it
		// until it stops running component code, even after the socket is closed.
		if sess.runDone != nil {
			<-sess.runDone
		}
		a.unregisterWSSession(sess)
		a.activeSessions.Add(-1)
		close(sess.done)
	}()

	initLoc := r.URL.Query().Get("path")
	initPath, initQuery := splitWSPath(initLoc)
	sess.rtCtx.SetLocation(initPath, initQuery)
	sess.rtCtx.OnDirty = sess.requestRender

	if !sess.guard("mount", func() {
		if a.Router != nil {
			sess.comp = a.Router.RootComponent(sess.rtCtx)
		} else {
			sess.comp = a.Factory(sess.rtCtx)
		}
	}) {
		return
	}
	sess.rtCtx.OnNavigate = func(target string, replace bool) {
		if leavesApp(target) {
			// The page stays as it is: a download link, for example, never replaces it.
			sess.requestRender()
		} else {
			p, q := splitWSPath(target)
			sess.rtCtx.SetLocation(p, q)
		}
		sess.setPendingNavigate(target, replace)
	}
	sess.rtCtx.OnSetCookie = func(c http.Cookie) {
		if tok, err := a.cookies.put(c, sess.id); err == nil {
			sess.ExecJS(`fetch("/_gox/cookie",{method:"POST",credentials:"same-origin",keepalive:true,headers:{"X-GoVex-Cookie-Token":__v.t,"X-GoVex-Session":__v.sid}})`, map[string]any{"t": tok, "sid": sess.id})
		}
	}

	sess.runDone = make(chan struct{})
	go sess.run(r.URL.Query().Get("recover") == "1")

	// Heartbeat goroutine: pings client periodically so dead tabs are reaped cleanly
	go func() {
		ticker := time.NewTicker(wsPingInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := ws.WritePing(); err != nil {
					cancel()
					_ = ws.Close()
					return
				}
			}
		}
	}()

	ws.SetReadTimeout(wsReadTimeout)
	for {
		raw, err := ws.ReadText()
		if err != nil {
			return
		}

		var msg clientMessage
		if err := json.Unmarshal(raw, &msg); err != nil {
			continue
		}

		switch msg.Type {
		case "bind":
			select {
			case sess.events <- msg:
			default:
				// Coalesce latest bind updates when queue is full so live typing never stalls or drops final state
				sess.coalesceBind(msg)
			}

		case "event", "recover", "navigate", "viewport", "dark":
			select {
			case sess.events <- msg:
			default:
				// Backpressure: drop excess events when the per-session queue is full
			}

		case "replay":
			sess.enqueueReplay(msg)

		case "js_result":
			sess.resolvePending(msg.ID, msg.Value, msg.Error)
		}
	}
}

// hasClientComponents reports whether the app registered client-side components.
// Overridden in tests so global component registration is not mutated.
var hasClientComponents = func() bool {
	return goxrt.ClientScript() != ""
}

// enqueueReplay guards WebSocket "replay" messages against CPU amplification DoS
// and read-loop stalls: it requires registered client-side components, charges the
// per-connection rate limiter proportionally to the step count (ReadText already
// charged 1 token), allows at most one replay per session, and drops under
// backpressure rather than blocking the read loop indefinitely.
func (s *wsSession) enqueueReplay(msg clientMessage) bool {
	if !hasClientComponents() || len(msg.Steps) == 0 {
		return false
	}
	if s.replayed.Load() {
		return false
	}
	cost := len(msg.Steps)
	if cost > maxReplaySteps {
		cost = maxReplaySteps
	}
	if cost > 1 && s.ws != nil && !s.ws.limiter.allowN(cost-1) {
		return false
	}
	if !s.replayed.CompareAndSwap(false, true) {
		return false
	}
	select {
	case s.events <- msg:
		return true
	default:
		// Backpressure: do not stall the WebSocket read loop when the session queue is full.
		s.replayed.Store(false)
		return false
	}
}

// run is the session worker. It is the only goroutine that runs this tab's event
// handlers, binders, ctx.Update callbacks and renders, so component state needs no
// locks. It is separate from the WebSocket read loop, which must stay free to
// receive the reply to an @js[T](...) call made by a handler.
func (s *wsSession) run(recovering bool) {
	defer close(s.runDone)

	// The first render below covers anything the constructor marked dirty.
	select {
	case <-s.dirtyNotify:
	default:
	}
	if recovering {
		// Prime binders/handlers without pushing an initial patch that would overwrite half-filled DOM inputs
		s.primeRender()
	} else {
		// Initial render to bind server-side handlers on this live session
		s.pushPatch()
	}

	for {
		select {
		case <-s.ctx.Done():
			return
		case ev := <-s.events:
			s.handleEvent(ev)
		case <-s.bindNotify:
			s.flushPendingBinds()
		case <-s.updNotify:
			s.runPendingUpdates()
		case <-s.dirtyNotify:
			s.pushPatch()
			continue
		}
		// Render what the step above changed before taking the next event, so that
		// event meets the handlers of the page it was sent from.
		s.renderIfDirty()
	}
}

// guard runs app code and reports whether it returned normally. A panic is logged
// with its stack and goes no further: without this, one failing handler would end
// the process and every other visitor's session with it. The tab that hit the panic
// gets an error frame so the failure is not silent.
func (s *wsSession) guard(what string, fn func()) (ok bool) {
	defer func() {
		if v := recover(); v != nil {
			log.Printf("gox: panic in %s: %v\n%s", what, v, debug.Stack())
			s.reportPanic(what, v)
		}
	}()
	fn()
	return true
}

// reportPanic tells the active tab that the action failed without ending the
// session. Production users only see a generic message; dev mode names the panic so
// it can be fixed. The stack trace stays in the server log either way.
func (s *wsSession) reportPanic(what string, v any) {
	message := "Something went wrong. Please try again."
	if s.app.DevMode {
		message = fmt.Sprintf("panic in %s: %v", what, v)
	}
	s.sendJSON(serverMessage{Type: "error", Message: message})
}

// queueUpdate hands a ctx.Update callback to the session worker without blocking,
// so it is safe to call from the worker itself (an event handler, another update's
// fn) and during a render. It reports false, without queueing fn, once the session
// context is cancelled or wsUpdateQueueLimit callbacks are already waiting.
func (s *wsSession) queueUpdate(fn func()) bool {
	if s.ctx.Err() != nil {
		return false
	}
	s.updateMu.Lock()
	if len(s.pendingUpdates) >= wsUpdateQueueLimit {
		s.updateMu.Unlock()
		return false
	}
	s.pendingUpdates = append(s.pendingUpdates, fn)
	s.updateMu.Unlock()

	select {
	case s.updNotify <- struct{}{}:
	default:
	}
	return true
}

// runPendingUpdates runs the queued ctx.Update callbacks on the session worker, in
// queue order, and pushes one patch afterwards. The callbacks run under renderMu,
// like input binders, so they cannot overlap a render; MarkDirty calls inside them
// are batched until renderMu is released. Callbacks queued while these run are
// picked up on the worker's next pass.
func (s *wsSession) runPendingUpdates() {
	s.updateMu.Lock()
	fns := s.pendingUpdates
	s.pendingUpdates = nil
	s.updateMu.Unlock()

	if len(fns) == 0 || s.ctx.Err() != nil {
		return
	}
	s.rtCtx.Batch(func() {
		s.renderMu.Lock()
		defer s.renderMu.Unlock()
		for _, fn := range fns {
			s.guard("ctx.Update", fn)
		}
		s.rtCtx.MarkDirty()
	})
}

// resolveBrowserLocation validates the client's tz and tzo handshake parameters.
// It rejects malformed or oversized IANA names before calling time.LoadLocation,
// falls back to a clamped FixedZone when tz is unavailable, and defaults to UTC.
func resolveBrowserLocation(tz, tzo string) (*time.Location, string) {
	if isValidIANATimezone(tz) {
		if loc, err := time.LoadLocation(tz); err == nil && loc != nil {
			return loc, loc.String()
		}
	}
	if tzo != "" {
		if mins, err := strconv.Atoi(tzo); err == nil {
			if mins < -840 {
				mins = -840
			} else if mins > 840 {
				mins = 840
			}
			return time.FixedZone("Client", mins*60), "UTC"
		}
	}
	return time.UTC, "UTC"
}

func isValidIANATimezone(tz string) bool {
	if len(tz) == 0 || len(tz) > 64 {
		return false
	}
	if tz[0] == '/' || tz[len(tz)-1] == '/' || strings.Contains(tz, "..") {
		return false
	}
	for i := 0; i < len(tz); i++ {
		b := tz[i]
		if b <= 0x20 || b >= 0x7f || b == '\\' {
			return false
		}
	}
	return true
}
