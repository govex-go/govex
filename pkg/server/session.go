package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	goxrt "github.com/newoxanamerym/GoVex/pkg/runtime"
)

// Wire protocol messages
type clientMessage struct {
	Type  string            `json:"type"`
	ID    string            `json:"id"`
	Seq   uint64            `json:"seq,omitempty"`
	Gen   int64             `json:"gen,omitempty"` // Gen of the page the event was sent from, -1 if from an earlier session
	Path  string            `json:"path"`
	Binds map[string]string `json:"binds"`
	Value any               `json:"value"`
	Error string            `json:"error"`
}

type serverMessage struct {
	Type    string         `json:"type"`
	ID      string         `json:"id,omitempty"`
	Ack     uint64         `json:"ack,omitempty"`
	Target  string         `json:"target,omitempty"`
	HTML    string         `json:"html,omitempty"`
	Keep    *[2]int        `json:"keep,omitempty"` // See splitPatch
	Gen     int64          `json:"gen,omitempty"`  // Numbers each version of the page HTML
	CSS     *string        `json:"css,omitempty"`
	Title   string         `json:"title,omitempty"`
	Head    *string        `json:"head,omitempty"`
	URL     string         `json:"url,omitempty"`
	Replace bool           `json:"replace,omitempty"`
	Nav     bool           `json:"nav,omitempty"`
	Code    string         `json:"code,omitempty"`
	Vars    map[string]any `json:"vars,omitempty"`
}

type jsEvalResult struct {
	val any
	err error
}

// wsSession manages one live browser tab's WebSocket connection, component instance, and @js bridge.
type wsSession struct {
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
	partial          bool  // The browser can rebuild the page from a partial patch
	gen              int64 // Version of lastHTML; only the session worker changes it
	lastCSS          string
	lastTitle        string
	lastHead         string
	lastPath         string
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
	evalSeq          atomic.Uint64
	pendingMu        sync.Mutex
	pending          map[string]chan jsEvalResult
	done             chan struct{} // Closed when the session handler has returned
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
// AllowedOrigins allowlist, and finally strict same-origin validation.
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
	return checkSameOrigin(r)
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

	ws, err := upgradeWebSocket(w, r)
	if err != nil {
		a.activeSessions.Add(-1)
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	ws.SetLimits(a.MaxMessageBytes, a.MaxEventRate, a.EventBurst)

	ctx, cancel := context.WithCancel(r.Context())
	sess := &wsSession{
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
	sess.partial = r.URL.Query().Get("partial") == "1"
	sess.rtCtx.ReqCtx = ctx
	sess.rtCtx.Bridge = sess
	sess.rtCtx.OnUpdate = sess.queueUpdate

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
		p, q := splitWSPath(target)
		sess.rtCtx.SetLocation(p, q)
		sess.setPendingNavigate(target, replace)
	}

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

		case "event", "recover", "navigate":
			select {
			case sess.events <- msg:
			default:
				// Backpressure: drop excess events when the per-session queue is full
			}

		case "js_result":
			sess.resolvePending(msg.ID, msg.Value, msg.Error)
		}
	}
}

// run is the session worker. It is the only goroutine that runs this tab's event
// handlers, binders, ctx.Update callbacks and renders, so component state needs no
// locks. It is separate from the WebSocket read loop, which must stay free to
// receive the reply to an @js[T](...) call made by a handler.
func (s *wsSession) run(recovering bool) {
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

// requestRender asks the session worker for a render. It never blocks and may be
// called from any goroutine, such as another tab writing a shared flow. Requests
// made before the worker gets to them share one render.
func (s *wsSession) requestRender() {
	select {
	case s.dirtyNotify <- struct{}{}:
	default:
	}
}

func (s *wsSession) renderIfDirty() {
	select {
	case <-s.dirtyNotify:
		s.pushPatch()
	default:
	}
}

// guard runs app code and reports whether it returned normally. A panic is logged
// with its stack and goes no further: without this, one failing handler would end
// the process and every other visitor's session with it.
func (s *wsSession) guard(what string, fn func()) (ok bool) {
	defer func() {
		if v := recover(); v != nil {
			log.Printf("gox: panic in %s: %v\n%s", what, v, debug.Stack())
		}
	}()
	fn()
	return true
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

func (s *wsSession) recordAck(seq uint64) {
	if seq == 0 {
		return
	}
	for {
		cur := s.lastAckSeq.Load()
		if seq <= cur {
			return
		}
		if s.lastAckSeq.CompareAndSwap(cur, seq) {
			return
		}
	}
}

func (s *wsSession) coalesceBind(msg clientMessage) {
	s.bindMu.Lock()
	if s.pendingBinds == nil {
		s.pendingBinds = make(map[string]string, len(msg.Binds))
	}
	for k, v := range msg.Binds {
		s.pendingBinds[k] = v
	}
	if msg.Seq > s.pendingBindSeq {
		s.pendingBindSeq = msg.Seq
	}
	s.bindMu.Unlock()

	select {
	case s.bindNotify <- struct{}{}:
	default:
	}
}

func (s *wsSession) flushPendingBinds() {
	s.bindMu.Lock()
	binds := s.pendingBinds
	seq := s.pendingBindSeq
	s.pendingBinds = nil
	s.pendingBindSeq = 0
	s.bindMu.Unlock()

	if len(binds) == 0 && seq == 0 {
		return
	}
	s.applyBinds(binds)

	if seq > s.workerAppliedSeq {
		s.workerAppliedSeq = seq
	}
	s.recordAck(seq)
	s.pushPatch()
}

func (s *wsSession) handleEvent(msg clientMessage) {
	if msg.Type == "navigate" {
		p, q := splitWSPath(msg.Path)
		s.rtCtx.SetLocation(p, q)
		s.recordAck(msg.Seq)
		s.pushPatch()
		return
	}
	if msg.Type == "bind" {
		if msg.Seq > 0 && msg.Seq <= s.workerAppliedSeq {
			return
		}
		s.applyBinds(msg.Binds)
		if msg.Seq > s.workerAppliedSeq {
			s.workerAppliedSeq = msg.Seq
		}
		s.recordAck(msg.Seq)
		s.pushPatch()
		return
	}

	unapplied := s.applyBinds(msg.Binds)

	if msg.Seq > s.workerAppliedSeq {
		s.workerAppliedSeq = msg.Seq
	}

	if msg.Type == "recover" {
		// Only inputs rendered in the latest pass accept binds. A recovered value can reveal another bound
		// input (e.g. a checkbox gating a field), so re-render and retry until no further bind applies.
		for len(unapplied) > 0 {
			s.primeRender()
			next := s.applyBinds(unapplied)
			if len(next) == len(unapplied) {
				break
			}
			unapplied = next
		}
		s.recordAck(msg.Seq)
		s.pushPatch()
		return
	}

	var args []any
	if msg.Value != nil {
		args = []any{msg.Value}
	}
	// Acknowledge even if the handler panics, so the button that was clicked does not
	// stay pending. The page is rendered either way: the handler may have changed
	// state before it failed.
	dispatched := false
	s.rtCtx.Batch(func() {
		// Event IDs restart on every render, so an event sent from an older version of
		// the page could name a different handler by now. Ignore it.
		if msg.Gen == 0 || msg.Gen == s.gen {
			ok := s.guard("event handler", func() {
				dispatched = s.rtCtx.Dispatch(msg.ID, args)
			})
			if !ok {
				dispatched = true
				s.rtCtx.MarkDirty()
			}
		}
		s.recordAck(msg.Seq)
	})
	if !dispatched {
		s.flushAck()
	}
}

func (s *wsSession) flushAck() {
	s.renderMu.Lock()
	defer s.renderMu.Unlock()
	s.flushAckLocked()
}

func (s *wsSession) flushAckLocked() {
	ack := s.lastAckSeq.Load()
	if ack == 0 || ack <= s.lastSentAck {
		return
	}
	s.lastSentAck = ack
	s.sendJSON(serverMessage{
		Type: "ack",
		Ack:  ack,
	})
}

// applyBinds sets each bound field whose input was rendered in the latest pass and returns the binds
// that were rejected.
func (s *wsSession) applyBinds(binds map[string]string) map[string]string {
	s.renderMu.Lock()
	defer s.renderMu.Unlock()
	var rejected map[string]string
	for k, v := range binds {
		applied := true
		s.guard("input binding", func() { applied = s.rtCtx.SetBind(k, v) })
		if !applied {
			if rejected == nil {
				rejected = make(map[string]string)
			}
			rejected[k] = v
		}
	}
	return rejected
}

func (s *wsSession) setPendingNavigate(target string, replace bool) {
	s.navMu.Lock()
	s.pendingURL = target
	s.pendingReplace = replace
	s.navMu.Unlock()
}

func (s *wsSession) popPendingNavigate() (string, bool) {
	s.navMu.Lock()
	defer s.navMu.Unlock()
	u := s.pendingURL
	rep := s.pendingReplace
	s.pendingURL = ""
	s.pendingReplace = false
	return u, rep
}

func splitWSPath(raw string) (string, string) {
	if raw == "" {
		return "/", ""
	}
	raw, _, _ = strings.Cut(raw, "#")
	pathPart, queryPart, hasQ := strings.Cut(raw, "?")
	if pathPart == "" {
		pathPart = "/"
	} else if !strings.HasPrefix(pathPart, "/") {
		pathPart = "/" + pathPart
	}
	if !hasQ {
		queryPart = ""
	}
	return pathPart, queryPart
}

// render runs one render pass into w and reports whether the result is usable.
// Callers must hold renderMu.
func (s *wsSession) render(w io.Writer) bool {
	var err error
	ok := s.guard("render", func() {
		s.rtCtx.BeginRender()
		err = s.comp.Render(w)
		s.rtCtx.EndRender()
	})
	if err != nil {
		log.Printf("gox render error: %v", err)
	}
	return ok && err == nil
}

func (s *wsSession) primeRender() {
	s.renderMu.Lock()
	defer s.renderMu.Unlock()

	s.render(io.Discard)
}

func (s *wsSession) pushPatch() {
	s.renderMu.Lock()
	defer s.renderMu.Unlock()

	buf := getRenderBuffer()
	defer putRenderBuffer(buf) // nextHTML below is a copy; sendJSON writes synchronously.
	if !s.render(buf) {
		// The browser keeps the last page that worked.
		s.flushAckLocked()
		return
	}

	nextHTML := strings.ToValidUTF8(buf.String(), "\uFFFD") // JSON cannot carry anything else
	nextCSS := s.rtCtx.CollectedCSS()
	nextTitle := s.app.formatTitle(s.rtCtx.CurrentTitle())
	nextHead := mergeHeadHTML(s.app.HeadHTML, s.rtCtx.CurrentHeadTags())
	navURL, navReplace := s.popPendingNavigate()
	curPath := s.rtCtx.CurrentPath()
	isNav := s.lastPath != "" && (curPath != s.lastPath || navURL != "")
	s.lastPath = curPath

	if nextHTML == s.lastHTML && nextCSS == s.lastCSS && nextTitle == s.lastTitle && nextHead == s.lastHead && navURL == "" {
		s.flushAckLocked()
		return
	}
	if nextHTML != s.lastHTML || s.gen == 0 {
		s.gen++
	}
	changed, keep := nextHTML, (*[2]int)(nil)
	if s.partial {
		changed, keep = splitPatch(s.lastHTML, nextHTML)
	}
	s.lastHTML = nextHTML

	msg := serverMessage{
		Type: "patch",
		Ack:  s.lastAckSeq.Load(),
		HTML: changed,
		Keep: keep,
		Gen:  s.gen,
		Nav:  isNav,
	}
	if msg.Ack > s.lastSentAck {
		s.lastSentAck = msg.Ack
	}
	if nextCSS != s.lastCSS {
		s.lastCSS = nextCSS
		msg.CSS = &nextCSS
	}
	if nextTitle != s.lastTitle {
		s.lastTitle = nextTitle
		if nextTitle != "" {
			msg.Title = nextTitle
		}
	}
	if nextHead != s.lastHead {
		s.lastHead = nextHead
		msg.Head = &nextHead
	}
	if navURL != "" {
		msg.URL = navURL
		msg.Replace = navReplace
	}

	s.sendJSON(msg)
}

// splitPatch returns the part of next that differs from prev, and how much of prev
// the browser keeps before and after it. The lengths are in UTF-16 code units, which
// is what JavaScript strings count. keep is nil when next has to be sent whole.
func splitPatch(prev, next string) (changed string, keep *[2]int) {
	if prev == "" {
		return next, nil
	}
	limit := min(len(prev), len(next))
	start := 0
	for start < limit && prev[start] == next[start] {
		start++
	}
	for start > 0 && !(runeStartAt(prev, start) && runeStartAt(next, start)) {
		start--
	}
	end := 0
	for end < limit-start && prev[len(prev)-1-end] == next[len(next)-1-end] {
		end++
	}
	for end > 0 && !utf8.RuneStart(next[len(next)-end]) {
		end--
	}
	return next[start : len(next)-end], &[2]int{utf16Len(next[:start]), utf16Len(next[len(next)-end:])}
}

func runeStartAt(s string, i int) bool { return i == len(s) || utf8.RuneStart(s[i]) }

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		n++
		if r > 0xFFFF {
			n++
		}
	}
	return n
}

func (s *wsSession) sendJSON(msg serverMessage) {
	// json.Marshal writes < and > as \u003c and \u003e, which more than doubles the
	// size of a patch. That protects JSON placed inside a <script> tag; this JSON only
	// ever reaches JSON.parse.
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(msg); err != nil {
		return
	}
	if err := s.ws.WriteText(bytes.TrimSuffix(buf.Bytes(), []byte{'\n'})); err != nil {
		s.cancel()
		_ = s.ws.Close()
	}
}

// ExecJS implements goxrt.JSBridge (fire-and-forget @js(...)).
func (s *wsSession) ExecJS(code string, vars map[string]any) {
	s.sendJSON(serverMessage{
		Type: "js_exec",
		Code: code,
		Vars: vars,
	})
}

// EvalJS implements goxrt.JSBridge (synchronous @js[T](...) waiting for browser reply).
func (s *wsSession) EvalJS(code string, vars map[string]any) (any, error) {
	id := fmt.Sprintf("js_%d", s.evalSeq.Add(1))
	ch := make(chan jsEvalResult, 1)

	s.pendingMu.Lock()
	s.pending[id] = ch
	s.pendingMu.Unlock()

	defer func() {
		s.pendingMu.Lock()
		delete(s.pending, id)
		s.pendingMu.Unlock()
	}()

	s.sendJSON(serverMessage{
		Type: "js_eval",
		ID:   id,
		Code: code,
		Vars: vars,
	})

	timer := time.NewTimer(60 * time.Second)
	defer timer.Stop()

	select {
	case res := <-ch:
		return res.val, res.err
	case <-s.ctx.Done():
		return nil, s.ctx.Err()
	case <-timer.C:
		return nil, errors.New("gox: @js eval timed out")
	}
}

func (s *wsSession) resolvePending(id string, val any, errMsg string) {
	s.pendingMu.Lock()
	ch, ok := s.pending[id]
	s.pendingMu.Unlock()
	if !ok {
		return
	}
	var err error
	if errMsg != "" {
		err = errors.New(errMsg)
	}
	ch <- jsEvalResult{val: val, err: err}
}

func (s *wsSession) failAllPending(err error) {
	s.pendingMu.Lock()
	defer s.pendingMu.Unlock()
	for id, ch := range s.pending {
		select {
		case ch <- jsEvalResult{err: err}:
		default:
		}
		delete(s.pending, id)
	}
}
