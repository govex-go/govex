package server

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	goxrouter "github.com/govex-go/govex/pkg/router"
	goxrt "github.com/govex-go/govex/pkg/runtime"
)

type counterTestComp struct {
	ctx   *goxrt.Context
	count int
	label string
}

func (c *counterTestComp) Render(w io.Writer) error {
	c.ctx.RegisterBinder("label", func(v string) { c.label = v })
	c.ctx.RegisterHandler("inc", func(_ []any) { c.count++ })
	c.ctx.RegisterHandler("ask", func(_ []any) {
		res := goxrt.EvalJS[string](c.ctx, `window.prompt("Name?")`, nil)
		if res != "" {
			c.label = res
		}
	})
	_, err := fmt.Fprintf(w, `<div><span>%s:%d</span><button data-gox-on-click="inc">+1</button></div>`, c.label, c.count)
	return err
}

func TestSSRAndClientJS(t *testing.T) {
	app := New("Test", func(ctx *goxrt.Context) goxrt.Component {
		return &counterTestComp{ctx: ctx, count: 42, label: "GoX"}
	})

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET / status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "<span>GoX:42</span>") || !strings.Contains(body, `/_gox/client.js`) || !strings.Contains(body, "html,body{margin:0;padding:0}") {
		t.Fatalf("unexpected SSR HTML: %s", body)
	}
	if strings.Contains(body, `data-gox-dev="1"`) {
		t.Fatalf("did not expect data-gox-dev attribute in production mode: %s", body)
	}

	app.DevMode = true
	recDev := httptest.NewRecorder()
	app.ServeHTTP(recDev, req)
	if !strings.Contains(recDev.Body.String(), `<div id="gox-root" data-gox-dev="1" data-gox-state="connecting">`) {
		t.Fatalf("expected data-gox-dev=\"1\" when DevMode is true, got: %s", recDev.Body.String())
	}

	reqJS := httptest.NewRequest(http.MethodGet, "/_gox/client.js", nil)
	recJS := httptest.NewRecorder()
	app.ServeHTTP(recJS, reqJS)
	if recJS.Code != http.StatusOK || !strings.Contains(recJS.Body.String(), "morphRoot") {
		t.Fatalf("unexpected /_gox/client.js response: status=%d", recJS.Code)
	}
}

// TestConnectionStateAndReconnectJitter checks the SSR root starts in the
// "connecting" state and that client.js tracks the WebSocket lifecycle on
// data-gox-state, announces it with gox:connection, and jitters its backoff.
func TestConnectionStateAndReconnectJitter(t *testing.T) {
	app := New("Test", func(ctx *goxrt.Context) goxrt.Component {
		return &counterTestComp{ctx: ctx, count: 1, label: "GoX"}
	})

	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if !strings.Contains(rec.Body.String(), `<div id="gox-root" data-gox-state="connecting">`) {
		t.Fatalf("expected SSR root with data-gox-state=\"connecting\", got: %s", rec.Body.String())
	}

	recJS := httptest.NewRecorder()
	app.ServeHTTP(recJS, httptest.NewRequest(http.MethodGet, "/_gox/client.js", nil))
	js := recJS.Body.String()
	for _, marker := range []string{
		"root.dataset.goxState = state",
		`new CustomEvent("gox:connection", { detail: { state } })`,
		`setState(isReconnect ? "reconnecting" : "connecting")`,
		`setState("connected")`,
		`if (hasConnectedOnce) setState("reconnecting")`,
		"setTimeout(connect, retryDelay / 2 + Math.random() * (retryDelay / 2))",
		"retryDelay = Math.min(retryDelay * 1.5, 4000)",
	} {
		if !strings.Contains(js, marker) {
			t.Fatalf("expected %q in /_gox/client.js", marker)
		}
	}
}

// TestPendingAttributeContract checks that client.js marks the trigger of a
// dispatched event as pending until its seq is acknowledged, clears the flag on
// acknowledgement or socket loss, and that the server echoes event seqs in acks.
func TestPendingAttributeContract(t *testing.T) {
	app := New("PendingTest", func(ctx *goxrt.Context) goxrt.Component {
		return &counterTestComp{ctx: ctx, count: 1, label: "GoX"}
	})

	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if strings.Contains(rec.Body.String(), "data-gox-pending") {
		t.Fatalf("SSR HTML must not start with pending elements: %s", rec.Body.String())
	}

	recJS := httptest.NewRecorder()
	app.ServeHTTP(recJS, httptest.NewRequest(http.MethodGet, "/_gox/client.js", nil))
	// Normalize CRLF: on Windows a checkout with core.autocrlf converts the
	// embedded client.js to CRLF, which would break the multi-line markers
	// below. (.gitattributes pins eol=lf, but normalization keeps the test
	// correct regardless of local checkout settings.)
	js := strings.ReplaceAll(recJS.Body.String(), "\r\n", "\n")
	for _, marker := range []string{
		`const pendingEls = new Map()`,
		`el.setAttribute("data-gox-pending", "1")`,
		`if (!pendingEls.delete(el)) return;`,
		`el.removeAttribute("data-gox-pending")`,
		`if (seq <= lastAck) clearPending(el);`,
		`clearPendingThroughAck();`,
		`clearAllPending();`,
		`markPending(srvTarget, seq);`,
		`markPending(form, seq);`,
		`attr.name === "data-gox-pending" && pendingEls.has(cur)`,
		"ws.onclose = async () => {\n      clearAllPending();",
		"if (isReconnect) {\n        clearAllPending();",
	} {
		if !strings.Contains(js, marker) {
			t.Fatalf("expected %q in /_gox/client.js", marker)
		}
	}
	if n := strings.Count(js, "markPending("); n < 6 {
		t.Fatalf("expected markPending on every event dispatch site, found %d calls", n)
	}

	ts := httptest.NewServer(app)
	defer ts.Close()
	conn, br := dialTestWS(t, ts.URL)
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))

	init := readTestWSMessage(t, br)
	if !strings.Contains(init.HTML, "GoX:1") {
		t.Fatalf("unexpected initial patch: %+v", init)
	}
	sendTestWSMessage(t, conn, clientMessage{Type: "event", ID: "inc", Seq: 7})
	msg := readTestWSMessage(t, br)
	if msg.Ack != 7 || !strings.Contains(msg.HTML, "GoX:2") {
		t.Fatalf("event ack = %d, html = %q; want ack 7 so client can clear data-gox-pending", msg.Ack, msg.HTML)
	}
}

func TestWebSocketLiveEventAndJSEval(t *testing.T) {
	app := New("Test", func(ctx *goxrt.Context) goxrt.Component {
		return &counterTestComp{ctx: ctx, count: 1, label: "Init"}
	})

	ts := httptest.NewServer(app)
	defer ts.Close()

	// Perform raw RFC 6455 client handshake
	conn, err := net.Dial("tcp", strings.TrimPrefix(ts.URL, "http://"))
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()

	keyBytes := make([]byte, 16)
	_, _ = rand.Read(keyBytes)
	wsKey := base64.StdEncoding.EncodeToString(keyBytes)

	fmt.Fprintf(conn, "GET /_gox/ws HTTP/1.1\r\nHost: localhost\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n\r\n", wsKey)

	br := bufio.NewReader(conn)
	statusLine, err := br.ReadString('\n')
	if err != nil || !strings.Contains(statusLine, "101") {
		t.Fatalf("expected 101 Switching Protocols, got %q (err=%v)", statusLine, err)
	}
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			t.Fatalf("read header: %v", err)
		}
		if line == "\r\n" {
			break
		}
	}

	readServerMsg := func() serverMessage {
		t.Helper()
		hdr := make([]byte, 2)
		if _, err := io.ReadFull(br, hdr); err != nil {
			t.Fatalf("read ws header: %v", err)
		}
		n := uint64(hdr[1] & 0x7F)
		if n == 126 {
			ext := make([]byte, 2)
			_, _ = io.ReadFull(br, ext)
			n = uint64(binary.BigEndian.Uint16(ext))
		}
		payload := make([]byte, n)
		if _, err := io.ReadFull(br, payload); err != nil {
			t.Fatalf("read ws payload: %v", err)
		}
		var msg serverMessage
		if err := json.Unmarshal(payload, &msg); err != nil {
			t.Fatalf("unmarshal server msg: %v", err)
		}
		return msg
	}

	sendClientMsg := func(msg clientMessage) {
		t.Helper()
		data, _ := json.Marshal(msg)
		mask := [4]byte{1, 2, 3, 4}
		var frame []byte
		frame = append(frame, 0x81) // FIN + text
		if len(data) < 126 {
			frame = append(frame, 0x80|byte(len(data)))
		} else {
			frame = append(frame, 0x80|126, byte(len(data)>>8), byte(len(data)))
		}
		frame = append(frame, mask[:]...)
		for i, b := range data {
			frame = append(frame, b^mask[i%4])
		}
		if _, err := conn.Write(frame); err != nil {
			t.Fatalf("write ws frame: %v", err)
		}
	}

	// 1. Initial patch
	msg := readServerMsg()
	if msg.Type != "patch" || !strings.Contains(msg.HTML, "Init:1") {
		t.Fatalf("unexpected initial patch: %+v", msg)
	}

	// 2. Dispatch `inc` event with bound `label`
	sendClientMsg(clientMessage{
		Type:  "event",
		ID:    "inc",
		Binds: map[string]string{"label": "Live"},
	})
	msg = readServerMsg()
	if msg.Type != "patch" || !strings.Contains(msg.HTML, "Live:2") {
		t.Fatalf("expected updated patch Live:2, got %+v", msg)
	}

	// 3. Dispatch `ask` event -> server sends js_eval -> client sends js_result -> server sends updated patch!
	sendClientMsg(clientMessage{Type: "event", ID: "ask"})
	evalMsg := readServerMsg()
	if evalMsg.Type != "js_eval" || evalMsg.ID == "" {
		t.Fatalf("expected js_eval from server, got %+v", evalMsg)
	}
	sendClientMsg(clientMessage{Type: "js_result", ID: evalMsg.ID, Value: "VexMaster"})
	patchMsg := readServerMsg()
	if patchMsg.Type != "patch" || !strings.Contains(patchMsg.HTML, "VexMaster:2") {
		t.Fatalf("expected patch VexMaster:2 after @js return, got %+v", patchMsg)
	}
}

type shrinkingHandlersComp struct {
	ctx   *goxrt.Context
	items int
}

func (c *shrinkingHandlersComp) Render(w io.Writer) error {
	c.ctx.RegisterHandler("shrink", func(_ []any) { c.items = 1 })
	for i := 1; i < c.items; i++ {
		c.ctx.RegisterHandler(fmt.Sprintf("item_%d", i), func(_ []any) {})
	}
	_, err := fmt.Fprintf(w, `<div>items:%d</div>`, c.items)
	return err
}

func dialTestWS(t *testing.T, tsURL string) (net.Conn, *bufio.Reader) {
	return dialTestWSPath(t, tsURL, "/_gox/ws")
}

func dialTestWSPath(t *testing.T, tsURL, wsPath string) (net.Conn, *bufio.Reader) {
	t.Helper()
	conn, err := net.Dial("tcp", strings.TrimPrefix(tsURL, "http://"))
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	keyBytes := make([]byte, 16)
	_, _ = rand.Read(keyBytes)
	wsKey := base64.StdEncoding.EncodeToString(keyBytes)
	fmt.Fprintf(conn, "GET %s HTTP/1.1\r\nHost: localhost\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n\r\n", wsPath, wsKey)

	br := bufio.NewReader(conn)
	statusLine, err := br.ReadString('\n')
	if err != nil || !strings.Contains(statusLine, "101") {
		t.Fatalf("expected 101 Switching Protocols, got %q (err=%v)", statusLine, err)
	}
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			t.Fatalf("read header: %v", err)
		}
		if line == "\r\n" {
			break
		}
	}
	return conn, br
}

func readTestWSMessage(t *testing.T, br *bufio.Reader) serverMessage {
	t.Helper()
	hdr := make([]byte, 2)
	if _, err := io.ReadFull(br, hdr); err != nil {
		t.Fatalf("read ws header: %v", err)
	}
	n := uint64(hdr[1] & 0x7F)
	if n == 126 {
		ext := make([]byte, 2)
		_, _ = io.ReadFull(br, ext)
		n = uint64(binary.BigEndian.Uint16(ext))
	}
	payload := make([]byte, n)
	if _, err := io.ReadFull(br, payload); err != nil {
		t.Fatalf("read ws payload: %v", err)
	}
	var msg serverMessage
	if err := json.Unmarshal(payload, &msg); err != nil {
		t.Fatalf("unmarshal server msg: %v", err)
	}
	return msg
}

func sendTestWSMessage(t *testing.T, conn net.Conn, msg clientMessage) {
	t.Helper()
	data, _ := json.Marshal(msg)
	mask := [4]byte{1, 2, 3, 4}
	var frame []byte
	frame = append(frame, 0x81)
	if len(data) < 126 {
		frame = append(frame, 0x80|byte(len(data)))
	} else {
		frame = append(frame, 0x80|126, byte(len(data)>>8), byte(len(data)))
	}
	frame = append(frame, mask[:]...)
	for i, b := range data {
		frame = append(frame, b^mask[i%4])
	}
	if _, err := conn.Write(frame); err != nil {
		t.Fatalf("write ws frame: %v", err)
	}
}

func TestWebSocketConcurrentRapidEventsNoRace(t *testing.T) {
	app := New("Test", func(ctx *goxrt.Context) goxrt.Component {
		return &counterTestComp{ctx: ctx, count: 1, label: "Init"}
	})
	ts := httptest.NewServer(app)
	defer ts.Close()

	conn, br := dialTestWS(t, ts.URL)
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))

	initMsg := readTestWSMessage(t, br)
	if !strings.Contains(initMsg.HTML, "Init:1") {
		t.Fatalf("unexpected initial HTML: %s", initMsg.HTML)
	}

	const clicks = 25
	for i := 0; i < clicks; i++ {
		sendTestWSMessage(t, conn, clientMessage{Type: "event", ID: "inc"})
	}

	var lastHTML string
	for i := 0; i < clicks; i++ {
		msg := readTestWSMessage(t, br)
		lastHTML = msg.HTML
		if strings.Contains(lastHTML, "Init:26") {
			break
		}
	}
	if !strings.Contains(lastHTML, "Init:26") {
		t.Fatalf("expected final count Init:26 after %d rapid clicks, got %q", clicks, lastHTML)
	}

	// Verify shrinking dynamic handlers are pruned on re-render over WebSocket
	var sessCtxPtr atomic.Pointer[goxrt.Context]
	shrinkApp := New("Shrink", func(ctx *goxrt.Context) goxrt.Component {
		sessCtxPtr.Store(ctx)
		return &shrinkingHandlersComp{ctx: ctx, items: 5}
	})
	ts2 := httptest.NewServer(shrinkApp)
	defer ts2.Close()

	conn2, br2 := dialTestWS(t, ts2.URL)
	defer conn2.Close()
	_ = conn2.SetReadDeadline(time.Now().Add(5 * time.Second))

	first := readTestWSMessage(t, br2)
	if !strings.Contains(first.HTML, "items:5") {
		t.Fatalf("expected items:5, got %s", first.HTML)
	}
	if got := sessCtxPtr.Load().HandlerCount(); got != 5 {
		t.Fatalf("initial HandlerCount = %d, want 5", got)
	}

	sendTestWSMessage(t, conn2, clientMessage{Type: "event", ID: "shrink"})
	second := readTestWSMessage(t, br2)
	if !strings.Contains(second.HTML, "items:1") {
		t.Fatalf("expected items:1, got %s", second.HTML)
	}
	if got := sessCtxPtr.Load().HandlerCount(); got != 1 {
		t.Fatalf("after shrink HandlerCount = %d, want 1", got)
	}
}

func TestWebSocketReconnectRecoverPreservesBinds(t *testing.T) {
	app := New("Recover", func(ctx *goxrt.Context) goxrt.Component {
		return &counterTestComp{ctx: ctx, count: 1, label: "Init"}
	})
	ts := httptest.NewServer(app)
	defer ts.Close()

	conn, br := dialTestWSPath(t, ts.URL, "/_gox/ws?recover=1")
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))

	sendTestWSMessage(t, conn, clientMessage{
		Type:  "recover",
		Binds: map[string]string{"label": "Draft Form"},
	})

	msg := readTestWSMessage(t, br)
	if msg.Type != "patch" || !strings.Contains(msg.HTML, "Draft Form:1") {
		t.Fatalf("expected first patch after recover to preserve Draft Form:1, got %+v", msg)
	}

	sendTestWSMessage(t, conn, clientMessage{
		Type:  "event",
		ID:    "inc",
		Binds: map[string]string{"label": "Draft Form"},
	})
	next := readTestWSMessage(t, br)
	if next.Type != "patch" || !strings.Contains(next.HTML, "Draft Form:2") {
		t.Fatalf("expected Draft Form:2 after event, got %+v", next)
	}
}

// hiddenBindTestComp renders its secret input (and registers that binder) only while show is
// true, the way Vex code for `@go(if show) { <input bind={secret} /> }` does.
type hiddenBindTestComp struct {
	ctx    *goxrt.Context
	show   bool
	secret string
	ticks  int
}

func (c *hiddenBindTestComp) Render(w io.Writer) error {
	c.ctx.RegisterBinder("show", func(v string) { c.show = v == "true" })
	c.ctx.RegisterHandler("tick", func(_ []any) { c.ticks++ })
	if _, err := io.WriteString(w, `<div><input type="checkbox" data-gox-bind="show" />`); err != nil {
		return err
	}
	if c.show {
		c.ctx.RegisterBinder("secret", func(v string) { c.secret = v })
		if _, err := fmt.Fprintf(w, `<input data-gox-bind="secret" value=%q />`, c.secret); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintf(w, `<p>show:%t|secret:%s|ticks:%d</p></div>`, c.show, c.secret, c.ticks)
	return err
}

func TestWebSocketRejectsBindsForHiddenInputs(t *testing.T) {
	app := New("HiddenBind", func(ctx *goxrt.Context) goxrt.Component {
		return &hiddenBindTestComp{ctx: ctx}
	})
	ts := httptest.NewServer(app)
	defer ts.Close()
	conn, br := dialTestWS(t, ts.URL)
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))

	expect := func(step, want string) {
		t.Helper()
		if msg := readTestWSMessage(t, br); !strings.Contains(msg.HTML, want) {
			t.Fatalf("%s: expected %q, got %+v", step, want, msg)
		}
	}
	expect("initial render", "show:false|secret:|ticks:0")

	// Reveal the input, type into it, then hide it again.
	sendTestWSMessage(t, conn, clientMessage{Type: "bind", Seq: 1, Binds: map[string]string{"show": "true"}})
	expect("reveal", "show:true|secret:|ticks:0")
	sendTestWSMessage(t, conn, clientMessage{Type: "bind", Seq: 2, Binds: map[string]string{"secret": "typed"}})
	expect("type while visible", "show:true|secret:typed|ticks:0")
	sendTestWSMessage(t, conn, clientMessage{Type: "bind", Seq: 3, Binds: map[string]string{"show": "false"}})
	expect("hide", "show:false|secret:typed|ticks:0")

	// Crafted payloads for the hidden input must not mutate it. A rejected bind renders the same
	// HTML (sending an ack without a patch when Seq > 0), so each is followed by a tick event.
	for i, msg := range []clientMessage{
		{Type: "bind", Seq: 4, Binds: map[string]string{"secret": "bind"}},
		{Type: "recover", Binds: map[string]string{"secret": "recover"}},
		{Type: "event", ID: "tick", Seq: 5, Binds: map[string]string{"secret": "event"}},
	} {
		sendTestWSMessage(t, conn, msg)
		if msg.Type == "bind" {
			ackMsg := readTestWSMessage(t, br)
			if ackMsg.Type != "ack" || ackMsg.Ack != msg.Seq {
				t.Fatalf("expected ack %d for rejected bind, got %+v", msg.Seq, ackMsg)
			}
		}
		if msg.Type != "event" {
			sendTestWSMessage(t, conn, clientMessage{Type: "event", ID: "tick"})
		}
		expect("crafted "+msg.Type, fmt.Sprintf("show:false|secret:typed|ticks:%d", i+1))
	}
}

func TestWebSocketReconnectRecoverRestoresRevealedBinds(t *testing.T) {
	app := New("HiddenBindRecover", func(ctx *goxrt.Context) goxrt.Component {
		return &hiddenBindTestComp{ctx: ctx}
	})
	ts := httptest.NewServer(app)
	defer ts.Close()

	// The recovered checkbox reveals the secret input, so its recovered value is applied too.
	conn, br := dialTestWSPath(t, ts.URL, "/_gox/ws?recover=1")
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	sendTestWSMessage(t, conn, clientMessage{
		Type:  "recover",
		Binds: map[string]string{"show": "true", "secret": "restored"},
	})
	if msg := readTestWSMessage(t, br); !strings.Contains(msg.HTML, "show:true|secret:restored|ticks:0") {
		t.Fatalf("expected revealed bind to be recovered, got %+v", msg)
	}

	// A recovered value for an input that stays hidden is dropped.
	conn2, br2 := dialTestWSPath(t, ts.URL, "/_gox/ws?recover=1")
	defer conn2.Close()
	_ = conn2.SetReadDeadline(time.Now().Add(5 * time.Second))
	sendTestWSMessage(t, conn2, clientMessage{
		Type:  "recover",
		Binds: map[string]string{"show": "false", "secret": "crafted"},
	})
	if msg := readTestWSMessage(t, br2); !strings.Contains(msg.HTML, "show:false|secret:|ticks:0") {
		t.Fatalf("expected hidden bind to be dropped on recover, got %+v", msg)
	}
}

func rawWSUpgradeRequest(t *testing.T, tsURL, origin string) (net.Conn, string) {
	t.Helper()
	host := strings.TrimPrefix(tsURL, "http://")
	conn, err := net.Dial("tcp", host)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	keyBytes := make([]byte, 16)
	_, _ = rand.Read(keyBytes)
	wsKey := base64.StdEncoding.EncodeToString(keyBytes)

	originHdr := ""
	if origin != "" {
		originHdr = "Origin: " + origin + "\r\n"
	}
	fmt.Fprintf(conn, "GET /_gox/ws HTTP/1.1\r\nHost: %s\r\n%sUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n\r\n", host, originHdr, wsKey)

	br := bufio.NewReader(conn)
	statusLine, err := br.ReadString('\n')
	if err != nil {
		conn.Close()
		t.Fatalf("read status: %v", err)
	}
	return conn, statusLine
}

func TestWebSocketOriginCheckBlocksCSWSH(t *testing.T) {
	app := New("Test", func(ctx *goxrt.Context) goxrt.Component {
		return &counterTestComp{ctx: ctx, count: 1, label: "Init"}
	})
	ts := httptest.NewServer(app)
	defer ts.Close()

	// Cross-origin request must be rejected with 403 Forbidden
	c1, s1 := rawWSUpgradeRequest(t, ts.URL, "https://evil.example")
	c1.Close()
	if !strings.Contains(s1, "403") {
		t.Fatalf("expected 403 Forbidden for cross-origin WebSocket, got %q", s1)
	}

	// Non-HTTP(S) Origin must be rejected with 403 Forbidden
	c2, s2 := rawWSUpgradeRequest(t, ts.URL, "javascript:alert(1)")
	c2.Close()
	if !strings.Contains(s2, "403") {
		t.Fatalf("expected 403 Forbidden for invalid scheme Origin, got %q", s2)
	}

	// Same-origin request must succeed with 101 Switching Protocols
	c3, s3 := rawWSUpgradeRequest(t, ts.URL, ts.URL)
	c3.Close()
	if !strings.Contains(s3, "101") {
		t.Fatalf("expected 101 Switching Protocols for same-origin WebSocket, got %q", s3)
	}

	// Custom CheckOrigin hook allows explicitly trusted origin
	app.CheckOrigin = func(r *http.Request) bool {
		return r.Header.Get("Origin") == "https://trusted.example"
	}
	c4, s4 := rawWSUpgradeRequest(t, ts.URL, "https://trusted.example")
	c4.Close()
	if !strings.Contains(s4, "101") {
		t.Fatalf("expected 101 Switching Protocols for custom CheckOrigin, got %q", s4)
	}
}

func TestWebSocketAllowedOrigins(t *testing.T) {
	app := New("Origins", func(ctx *goxrt.Context) goxrt.Component {
		return &counterTestComp{ctx: ctx, count: 1, label: "Origins"}
	})
	app.AllowedOrigins = []string{"https://app.example.com", "http://localhost:3000/"}
	ts := httptest.NewServer(app)
	defer ts.Close()

	tests := []struct {
		name   string
		origin string
		want   string
	}{
		{"allowlisted origin", "https://app.example.com", "101"},
		{"normalized allowlist entry", "https://APP.EXAMPLE.COM/", "101"},
		{"second allowlist entry", "http://localhost:3000", "101"},
		{"cross origin rejected", "https://evil.example", "403"},
		{"same origin not allowlisted", ts.URL, "403"},
		{"missing origin rejected", "", "403"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			conn, status := rawWSUpgradeRequest(t, ts.URL, tt.origin)
			conn.Close()
			if !strings.Contains(status, tt.want) {
				t.Fatalf("Origin %q: status = %q, want %s", tt.origin, status, tt.want)
			}
		})
	}
}

func readWSClose(t *testing.T, conn net.Conn, br *bufio.Reader, want uint16) {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	for {
		f, err := readWSTestFrame(br)
		if err != nil {
			t.Fatalf("read close frame: %v", err)
		}
		if f.opcode != 0x8 {
			continue
		}
		if len(f.payload) < 2 || binary.BigEndian.Uint16(f.payload[:2]) != want {
			t.Fatalf("close frame = %+v, want status %d", f, want)
		}
		return
	}
}

func waitWSClosed(t *testing.T, app *App, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for app.ActiveSessions() != 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := app.ActiveSessions(); got != 0 {
		t.Fatalf("WebSocket session still active after disconnect (ActiveSessions() = %d)", got)
	}
}

func TestWebSocketPerConnectionRateLimit(t *testing.T) {
	app := New("Rate", func(ctx *goxrt.Context) goxrt.Component {
		return &counterTestComp{ctx: ctx, count: 1, label: "Rate"}
	})
	app.MaxEventRate = 5
	app.EventBurst = 5
	ts := httptest.NewServer(app)
	defer ts.Close()

	conn, br := dialTestWS(t, ts.URL)
	defer conn.Close()
	_ = readTestWSMessage(t, br)

	for i := 0; i < 30; i++ {
		data, _ := json.Marshal(clientMessage{Type: "event", ID: "inc"})
		if _, err := conn.Write(wsTestClientFrame(true, 0x1, data)); err != nil {
			break
		}
	}

	readWSClose(t, conn, br, 1008)
	waitWSClosed(t, app, 3*time.Second)
}

func TestWebSocketMaxMessageBytesDisconnect(t *testing.T) {
	app := New("Size", func(ctx *goxrt.Context) goxrt.Component {
		return &counterTestComp{ctx: ctx, count: 1, label: "Size"}
	})
	app.MaxMessageBytes = 256
	ts := httptest.NewServer(app)
	defer ts.Close()

	conn, br := dialTestWS(t, ts.URL)
	defer conn.Close()
	_ = readTestWSMessage(t, br)

	frame := wsTestClientFrame(true, 0x1, bytes.Repeat([]byte{'x'}, app.MaxMessageBytes+1))
	if _, err := conn.Write(frame); err != nil {
		t.Fatal(err)
	}
	readWSClose(t, conn, br, 1009)
	waitWSClosed(t, app, 3*time.Second)
}

type authTestKey struct{}

type authTestComp struct {
	user string
}

func (c *authTestComp) Render(w io.Writer) error {
	_, err := fmt.Fprintf(w, `<div>user:%s</div>`, c.user)
	return err
}

func TestAuthMiddlewareRequestContextPropagation(t *testing.T) {
	app := New("Auth", func(ctx *goxrt.Context) goxrt.Component {
		user, _ := ctx.ReqCtx.Value(authTestKey{}).(string)
		return &authTestComp{user: user}
	})

	wrapped := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), authTestKey{}, "alice")
		app.ServeHTTP(w, r.WithContext(ctx))
	})

	// 1. SSR request sees authenticated user from ReqCtx
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	wrapped.ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), "user:alice") {
		t.Fatalf("expected SSR HTML to render user:alice, got: %s", rec.Body.String())
	}

	// 2. WebSocket session also inherits ReqCtx from auth middleware
	ts := httptest.NewServer(wrapped)
	defer ts.Close()
	conn, br := dialTestWS(t, ts.URL)
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	msg := readTestWSMessage(t, br)
	if !strings.Contains(msg.HTML, "user:alice") {
		t.Fatalf("expected WebSocket patch to render user:alice, got: %+v", msg)
	}
}

type staticTextComp struct {
	html string
}

func (c *staticTextComp) Render(w io.Writer) error {
	_, err := io.WriteString(w, c.html)
	return err
}

func TestRouterSSRStaticAndWSNavigation(t *testing.T) {
	tree := goxrouter.NewTree()
	var shellMounts atomic.Int32

	layout := goxrouter.LayoutEntry{
		Key: "Shell",
		Factory: func(ctx *goxrt.Context) goxrt.Component {
			id := shellMounts.Add(1)
			return routerLayoutTestComp{ctx: ctx, mountNum: int(id)}
		},
	}

	_ = tree.Add("/", func(_ *goxrt.Context, nav *goxrouter.Nav, _ goxrouter.Params) (goxrt.Component, bool) {
		return &staticTextComp{html: fmt.Sprintf("<p>home:%s</p>", nav.Path())}, true
	}, goxrouter.WithLayouts(layout))

	_ = tree.Add("/projects/{id}", func(_ *goxrt.Context, nav *goxrouter.Nav, p goxrouter.Params) (goxrt.Component, bool) {
		nav.SetTitle("Project " + p["id"])
		nav.Context().RegisterHandler("go_home", func(_ []any) {
			nav.Go("/")
		})
		return &staticTextComp{html: fmt.Sprintf(`<p>project:%s</p><button data-gox-on-click="go_home">Home</button>`, p["id"])}, true
	}, goxrouter.WithLayouts(layout))

	_ = tree.Redirect("/old", "/")
	tree.NotFound(func(_ *goxrt.Context, nav *goxrouter.Nav, _ goxrouter.Params) (goxrt.Component, bool) {
		nav.SetTitle("Not Found")
		return &staticTextComp{html: "<p>custom-404</p>"}, true
	}, layout)

	app := NewWithRouter("GoVex Studio", tree)
	app.Lang = "en"
	app.TitleTemplate = "%s | GoVex Studio"
	app.HeadHTML = `<link rel="icon" href="/favicon.svg" />`
	app.StaticFS = fstest.MapFS{
		"favicon.svg": &fstest.MapFile{Data: []byte(`<svg></svg>`)},
	}

	// 1. SSR static file serving
	recStatic := httptest.NewRecorder()
	app.ServeHTTP(recStatic, httptest.NewRequest(http.MethodGet, "/favicon.svg", nil))
	if recStatic.Code != http.StatusOK || !strings.Contains(recStatic.Body.String(), "<svg></svg>") {
		t.Fatalf("static asset /favicon.svg failed: status=%d body=%s", recStatic.Code, recStatic.Body.String())
	}

	// 2. SSR parameterized route with TitleTemplate, Lang, HeadHTML
	recProj := httptest.NewRecorder()
	app.ServeHTTP(recProj, httptest.NewRequest(http.MethodGet, "/projects/42", nil))
	if recProj.Code != http.StatusOK {
		t.Fatalf("GET /projects/42 status = %d, want 200", recProj.Code)
	}
	body := recProj.Body.String()
	for _, want := range []string{`<html lang="en">`, `<title>Project 42 | GoVex Studio</title>`, `<link rel="icon" href="/favicon.svg" />`, `project:42`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected %q in SSR HTML, got:\n%s", want, body)
		}
	}

	// 3. SSR redirect & 404
	recRedir := httptest.NewRecorder()
	app.ServeHTTP(recRedir, httptest.NewRequest(http.MethodGet, "/old", nil))
	if recRedir.Code != http.StatusFound || recRedir.Header().Get("Location") != "/" {
		t.Fatalf("expected 302 -> /, got status=%d loc=%q", recRedir.Code, recRedir.Header().Get("Location"))
	}

	rec404 := httptest.NewRecorder()
	app.ServeHTTP(rec404, httptest.NewRequest(http.MethodGet, "/nope", nil))
	if rec404.Code != http.StatusNotFound || !strings.Contains(rec404.Body.String(), "custom-404") {
		t.Fatalf("expected 404 with custom-404, got status=%d body=%s", rec404.Code, rec404.Body.String())
	}

	// 4. Live WS SPA navigation preserves layout mount and supports programmatic nav.Go
	shellMounts.Store(0)
	ts := httptest.NewServer(app)
	defer ts.Close()
	conn, br := dialTestWS(t, ts.URL)
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))

	initMsg := readTestWSMessage(t, br)
	if !strings.Contains(initMsg.HTML, "home:/") || !strings.Contains(initMsg.HTML, `shell="1"`) || initMsg.Nav {
		t.Fatalf("unexpected WS init patch: %+v", initMsg)
	}

	// Client-initiated navigate to /projects/alpha
	sendTestWSMessage(t, conn, clientMessage{Type: "navigate", Path: "/projects/alpha"})
	navMsg := readTestWSMessage(t, br)
	if !strings.Contains(navMsg.HTML, "project:alpha") || !strings.Contains(navMsg.HTML, `shell="1"`) || navMsg.Title != "Project alpha | GoVex Studio" || !navMsg.Nav {
		t.Fatalf("unexpected WS navigate patch: %+v", navMsg)
	}

	// Server-initiated programmatic nav.Go("/") resets document title to base title & sends url="/"
	sendTestWSMessage(t, conn, clientMessage{Type: "event", ID: "go_home", Binds: map[string]string{}})
	backMsg := readTestWSMessage(t, br)
	if !strings.Contains(backMsg.HTML, "home:/") || backMsg.URL != "/" || backMsg.Title != "GoVex Studio" || !backMsg.Nav {
		t.Fatalf("unexpected programmatic nav.Go patch: %+v", backMsg)
	}
}

func TestSharedHeadTagsStayIndependentOfPageOverrides(t *testing.T) {
	const icon = `<link rel="icon" href="/favicon.svg">`
	const shared = `<meta name="description" content="shared">`
	app := &App{HeadHTML: shared + "\n" + icon}

	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			page := fmt.Sprintf(`<meta name="description" content="page %d">`, i)
			tags := app.mergedHeadTags(goxrt.ParseHeadTags(page))
			if got := renderHead(tags, ""); got != icon+"\n"+page {
				t.Errorf("patch head = %q", got)
			}
			if got := renderHead(tags, goxHeadMarker); got != goxHeadMarker+icon+"\n"+goxHeadMarker+page {
				t.Errorf("SSR head = %q", got)
			}
		}(i)
	}
	wg.Wait()

	if got := renderHead(app.mergedHeadTags(nil), ""); got != app.HeadHTML {
		t.Fatalf("shared head changed after page overrides: %q", got)
	}
	app.HeadHTML = icon
	if got := renderHead(app.mergedHeadTags(nil), ""); got != icon {
		t.Fatalf("stale head after reconfiguration: %q", got)
	}
}

func TestPerRouteHeadMetadataSSRAndSPA(t *testing.T) {
	tree := goxrouter.NewTree()
	_ = tree.Add("/", func(_ *goxrt.Context, nav *goxrouter.Nav, _ goxrouter.Params) (goxrt.Component, bool) {
		nav.SetTitle("Home")
		nav.SetMeta("description", "home description")
		nav.SetProperty("og:title", "Home OG")
		nav.SetCanonical("https://example.com/")
		return &staticTextComp{html: "<p>home</p>"}, true
	})
	_ = tree.Add("/docs/{slug}", func(_ *goxrt.Context, nav *goxrouter.Nav, p goxrouter.Params) (goxrt.Component, bool) {
		nav.SetTitle("Docs " + p["slug"])
		nav.SetMeta("description", "docs "+p["slug"])
		nav.SetProperty("og:title", "Docs "+p["slug"]+" OG")
		nav.SetCanonical("https://example.com/docs/" + p["slug"])
		return &staticTextComp{html: "<p>docs:" + p["slug"] + "</p>"}, true
	})

	app := NewWithRouter("Example", tree)
	app.HeadHTML = `<meta name="description" content="shared description" />
<meta property="og:title" content="Shared OG" />
<link rel="icon" href="/favicon.svg" />
<link rel="canonical" href="https://example.com/" />`

	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/docs/getting-started", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`<title>Docs getting-started</title>`,
		`<meta name="description" content="docs getting-started" />`,
		`<meta property="og:title" content="Docs getting-started OG" />`,
		`<link rel="canonical" href="https://example.com/docs/getting-started" />`,
		`<link rel="icon" href="/favicon.svg" />`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("SSR missing %q in:\n%s", want, body)
		}
	}
	for _, unwanted := range []string{"shared description", "Shared OG"} {
		if strings.Contains(body, unwanted) {
			t.Fatalf("SSR still contains overridden shared tag %q in:\n%s", unwanted, body)
		}
	}

	ts := httptest.NewServer(app)
	defer ts.Close()
	conn, br := dialTestWS(t, ts.URL)
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))

	initMsg := readTestWSMessage(t, br)
	if initMsg.Head == nil || !strings.Contains(*initMsg.Head, "Home OG") {
		t.Fatalf("initial WS patch head = %v, want Home OG", initMsg.Head)
	}

	sendTestWSMessage(t, conn, clientMessage{Type: "navigate", Path: "/docs/guide"})
	navMsg := readTestWSMessage(t, br)
	if navMsg.Head == nil {
		t.Fatalf("WS navigate patch missing head: %+v", navMsg)
	}
	for _, want := range []string{
		`<meta property="og:title" content="Docs guide OG" />`,
		`<link rel="canonical" href="https://example.com/docs/guide" />`,
		`<link rel="icon" href="/favicon.svg" />`,
	} {
		if !strings.Contains(*navMsg.Head, want) {
			t.Fatalf("WS head missing %q in %q", want, *navMsg.Head)
		}
	}
	for _, unwanted := range []string{"Home OG", "shared description"} {
		if strings.Contains(*navMsg.Head, unwanted) {
			t.Fatalf("WS head still contains %q in %q", unwanted, *navMsg.Head)
		}
	}
}

func TestRouterSmoothPageTransitions(t *testing.T) {
	tree := goxrouter.NewTree()
	_ = tree.Add("/", func(ctx *goxrt.Context, nav *goxrouter.Nav, _ goxrouter.Params) (goxrt.Component, bool) {
		return &counterTestComp{ctx: ctx, count: 1, label: "Home"}, true
	})
	_ = tree.Add("/about", func(_ *goxrt.Context, nav *goxrouter.Nav, _ goxrouter.Params) (goxrt.Component, bool) {
		return &staticTextComp{html: "<p>about</p>"}, true
	})

	app := NewWithRouter("Transitions", tree)

	// 1. Default routed SSR ("none") omits View Transitions CSS and data-gox-transitions attribute
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if strings.Contains(rec.Body.String(), "::view-transition-old(root)") {
		t.Fatalf("did not expect View Transitions CSS when Transitions defaults to none")
	}
	if strings.Contains(rec.Body.String(), `data-gox-transitions=`) {
		t.Fatalf("did not expect data-gox-transitions when Transitions defaults to none")
	}

	// 2. Transitions = "fade" injects fade View Transitions CSS and data-gox-transitions="fade"
	app.Transitions = "fade"
	recFade := httptest.NewRecorder()
	app.ServeHTTP(recFade, httptest.NewRequest(http.MethodGet, "/", nil))
	if !strings.Contains(recFade.Body.String(), "::view-transition-old(root)") || !strings.Contains(recFade.Body.String(), "gox-vt-fade-in") {
		t.Fatalf("expected fade View Transitions CSS when Transitions=\"fade\"")
	}
	if !strings.Contains(recFade.Body.String(), `data-gox-transitions="fade"`) {
		t.Fatalf("expected data-gox-transitions=\"fade\" when Transitions=\"fade\"")
	}

	// 3. Transitions = "slide" injects slide View Transitions CSS and data-gox-transitions="slide"
	app.Transitions = "slide"
	recSlide := httptest.NewRecorder()
	app.ServeHTTP(recSlide, httptest.NewRequest(http.MethodGet, "/", nil))
	if !strings.Contains(recSlide.Body.String(), "gox-vt-slide-in") {
		t.Fatalf("expected slide View Transitions CSS when Transitions=\"slide\"")
	}
	if !strings.Contains(recSlide.Body.String(), `data-gox-transitions="slide"`) {
		t.Fatalf("expected data-gox-transitions=\"slide\" when Transitions=\"slide\"")
	}

	// Custom transitions use the browser API without either CSS preset.
	app.Transitions = "custom"
	recCustom := httptest.NewRecorder()
	app.ServeHTTP(recCustom, httptest.NewRequest(http.MethodGet, "/", nil))
	body := recCustom.Body.String()
	if !strings.Contains(body, `data-gox-transitions="custom"`) || strings.Contains(body, "gox-vt-") || strings.Contains(body, "::view-transition-") {
		t.Fatal("custom mode should opt in without injecting transition CSS")
	}

	// 4. Transitions = "none" disables View Transitions CSS and data attribute
	app.Transitions = "none"
	recOff := httptest.NewRecorder()
	app.ServeHTTP(recOff, httptest.NewRequest(http.MethodGet, "/", nil))
	if strings.Contains(recOff.Body.String(), "::view-transition-old(root)") || strings.Contains(recOff.Body.String(), `data-gox-transitions=`) {
		t.Fatalf("did not expect View Transitions CSS or attribute when Transitions=\"none\"")
	}

	// 5. client.js ships startViewTransition + skipTransition + data-gox-transitions support
	recJS := httptest.NewRecorder()
	app.ServeHTTP(recJS, httptest.NewRequest(http.MethodGet, "/_gox/client.js", nil))
	if !strings.Contains(recJS.Body.String(), "startViewTransition") || !strings.Contains(recJS.Body.String(), "data-gox-transitions") {
		t.Fatalf("expected startViewTransition and data-gox-transitions in /_gox/client.js")
	}

	// 6. In-page state events do not set nav=true, route changes do
	ts := httptest.NewServer(app)
	defer ts.Close()
	conn, br := dialTestWS(t, ts.URL)
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))

	initMsg := readTestWSMessage(t, br)
	if initMsg.Nav {
		t.Fatalf("expected initial patch nav=false, got true")
	}

	sendTestWSMessage(t, conn, clientMessage{Type: "event", ID: "inc", Binds: map[string]string{"label": "SameRoute"}})
	stateMsg := readTestWSMessage(t, br)
	if !strings.Contains(stateMsg.HTML, "SameRoute:2") || stateMsg.Nav {
		t.Fatalf("expected in-page update nav=false, got %+v", stateMsg)
	}

	sendTestWSMessage(t, conn, clientMessage{Type: "navigate", Path: "/about"})
	navMsg := readTestWSMessage(t, br)
	if !strings.Contains(navMsg.HTML, "<p>about</p>") || !navMsg.Nav {
		t.Fatalf("expected route transition nav=true, got %+v", navMsg)
	}
}

// TestSPANavigationAccessibility covers issue #94: SPA route changes must
// announce the new title through a visually hidden aria-live region and move
// focus to the new page content, while ordinary state patches must not.
func TestSPANavigationAccessibility(t *testing.T) {
	tree := goxrouter.NewTree()
	_ = tree.Add("/", func(ctx *goxrt.Context, nav *goxrouter.Nav, _ goxrouter.Params) (goxrt.Component, bool) {
		nav.SetTitle("Home")
		return &counterTestComp{ctx: ctx, count: 1, label: "Home"}, true
	})
	_ = tree.Add("/about", func(_ *goxrt.Context, nav *goxrouter.Nav, _ goxrouter.Params) (goxrt.Component, bool) {
		nav.SetTitle("About")
		return &staticTextComp{html: "<main><h1>About</h1><p>about</p></main>"}, true
	})

	app := NewWithRouter("A11y", tree)
	app.TitleTemplate = "%s | A11y"

	// 1. SSR shell ships the visually hidden polite live region outside
	// #gox-root (so morphing the root can never remove it), before client.js.
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	body := rec.Body.String()
	region := `<div id="gox-route-live-region" class="gox-visually-hidden" role="status" aria-live="polite" aria-atomic="true"></div>`
	if !strings.Contains(body, region) {
		t.Fatalf("expected SSR live region %q, got:\n%s", region, body)
	}
	if !strings.Contains(body, ".gox-visually-hidden{") {
		t.Fatalf("expected .gox-visually-hidden CSS in SSR shell, got:\n%s", body)
	}
	if idxRegion, idxScript := strings.Index(body, `id="gox-route-live-region"`), strings.Index(body, `<script src="/_gox/client.js">`); idxRegion == -1 || idxScript == -1 || idxRegion > idxScript {
		t.Fatalf("live region must appear before client.js script tag (region=%d script=%d)", idxRegion, idxScript)
	}
	if !strings.Contains(body, "</div>\n  "+region) {
		t.Fatalf("live region must be a sibling after #gox-root, got:\n%s", body)
	}

	// 2. client.js manages the region, announces titles, moves focus on nav
	// patches only, and honors the noFocus / focus-target opt-outs.
	recJS := httptest.NewRecorder()
	app.ServeHTTP(recJS, httptest.NewRequest(http.MethodGet, "/_gox/client.js", nil))
	js := recJS.Body.String()
	for _, marker := range []string{
		`document.getElementById("gox-route-live-region")`,
		`region.className = "gox-visually-hidden"`,
		`region.setAttribute("aria-live", "polite")`,
		`region.setAttribute("aria-atomic", "true")`,
		`(document.body || root).appendChild(region)`,
		`region.textContent = "";`,
		`region.textContent = text;`,
		"if (msg.nav) {",
		`handleRouteNavigation(msg.title);`,
		`announceRoute(text);`,
		`root.querySelector("[data-gox-focus-target]")`,
		`(target.getAttribute("data-gox-focus-target") || "").trim().toLowerCase() === "none"`,
		`root.querySelector("main") || root.querySelector("h1") || root`,
		`if (!target.hasAttribute("tabindex") && !isNaturallyFocusable(target)) {`,
		`target.setAttribute("tabindex", "-1");`,
		"target.focus({ preventScroll: true });",
		`suppressNextRouteFocus = link.hasAttribute("data-gox-no-focus");`,
		"if (suppressNextRouteFocus) {",
	} {
		if !strings.Contains(js, marker) {
			t.Fatalf("expected %q in /_gox/client.js", marker)
		}
	}
	// Focus targets must stay out of the tab order (tabindex="-1" only), so
	// skip-to-content links keep working as authored.
	if strings.Contains(js, `setAttribute("tabindex", "0")`) {
		t.Fatalf("route focus target must not enter the tab order with tabindex=\"0\"")
	}

	// 3. Server contract client.js gates on: nav=true (with the new title)
	// for route changes only, nav=false for in-page state updates.
	ts := httptest.NewServer(app)
	defer ts.Close()
	conn, br := dialTestWS(t, ts.URL)
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))

	initMsg := readTestWSMessage(t, br)
	if initMsg.Nav {
		t.Fatalf("expected initial patch nav=false, got true")
	}

	sendTestWSMessage(t, conn, clientMessage{Type: "event", ID: "inc", Binds: map[string]string{"label": "SameRoute"}})
	stateMsg := readTestWSMessage(t, br)
	if !strings.Contains(stateMsg.HTML, "SameRoute:2") || stateMsg.Nav {
		t.Fatalf("expected in-page update nav=false (no focus move/announce), got %+v", stateMsg)
	}

	sendTestWSMessage(t, conn, clientMessage{Type: "navigate", Path: "/about"})
	navMsg := readTestWSMessage(t, br)
	if !strings.Contains(navMsg.HTML, "<h1>About</h1>") || !navMsg.Nav || navMsg.Title != "About | A11y" {
		t.Fatalf("expected route transition nav=true with new title, got %+v", navMsg)
	}
}

type routerLayoutTestComp struct {
	ctx      *goxrt.Context
	mountNum int
}

func (c routerLayoutTestComp) Render(w io.Writer) error {
	if _, err := fmt.Fprintf(w, `<div shell="%d">`, c.mountNum); err != nil {
		return err
	}
	if err := goxrouter.NewOutlet(c.ctx).Render(w); err != nil {
		return err
	}
	_, err := io.WriteString(w, "</div>")
	return err
}

func TestWebSocketReadTimeoutRefreshedByPong(t *testing.T) {
	writeMaskedFrame := func(conn net.Conn, opcode byte, payload []byte) error {
		mask := [4]byte{0x11, 0x22, 0x33, 0x44}
		frame := make([]byte, 0, 6+len(payload))
		frame = append(frame, 0x80|opcode, 0x80|byte(len(payload)))
		frame = append(frame, mask[:]...)
		for i, b := range payload {
			frame = append(frame, b^mask[i%4])
		}
		_, err := conn.Write(frame)
		return err
	}

	t.Run("pong keeps idle connection alive past single timeout window", func(t *testing.T) {
		srvConn, cliConn := net.Pipe()
		defer srvConn.Close()
		defer cliConn.Close()

		ws := &wsConn{conn: srvConn, br: bufio.NewReader(srvConn)}
		ws.SetReadTimeout(80 * time.Millisecond)

		errCh := make(chan error, 1)
		go func() {
			for i := 0; i < 2; i++ {
				time.Sleep(40 * time.Millisecond)
				if err := writeMaskedFrame(cliConn, 0xA, nil); err != nil {
					errCh <- err
					return
				}
			}
			time.Sleep(40 * time.Millisecond)
			errCh <- writeMaskedFrame(cliConn, 0x1, []byte("alive"))
		}()

		got, err := ws.ReadText()
		if err != nil {
			t.Fatalf("ReadText() failed despite Pong frames: %v", err)
		}
		if string(got) != "alive" {
			t.Fatalf("ReadText() = %q, want %q", string(got), "alive")
		}
		if writeErr := <-errCh; writeErr != nil {
			t.Fatalf("client writer failed: %v", writeErr)
		}
	})

	t.Run("silent peer still hits timeout", func(t *testing.T) {
		srvConn, cliConn := net.Pipe()
		defer srvConn.Close()
		defer cliConn.Close()

		ws := &wsConn{conn: srvConn, br: bufio.NewReader(srvConn)}
		ws.SetReadTimeout(40 * time.Millisecond)

		_, err := ws.ReadText()
		var netErr net.Error
		if !errors.As(err, &netErr) || !netErr.Timeout() {
			t.Fatalf("expected net timeout error, got: %v", err)
		}
	})
}

func TestSecurityHeadersAndStyleEscaping(t *testing.T) {
	app := New("Test", func(ctx *goxrt.Context) goxrt.Component {
		return &counterTestComp{ctx: ctx, count: 1, label: "Sec"}
	})
	app.CSP = "default-src 'self'"
	app.Styles = "body{color:red;}</style><script>alert(1)</script><STYLE>"

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET / status = %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if got := rec.Header().Get("Referrer-Policy"); got != "strict-origin-when-cross-origin" {
		t.Errorf("Referrer-Policy = %q, want strict-origin-when-cross-origin", got)
	}
	if got := rec.Header().Get("Content-Security-Policy"); got != "default-src 'self'" {
		t.Errorf("Content-Security-Policy = %q", got)
	}
	body := rec.Body.String()
	if strings.Contains(strings.ToLower(body), "</style><script>") {
		t.Fatalf("unescaped </style> allowed script breakout: %s", body)
	}
	if !strings.Contains(body, `<\/style><script>`) {
		t.Fatalf("expected escaped <\\/style>, got: %s", body)
	}
}

func TestSecurityHeadersDefaultsAndOverrides(t *testing.T) {
	newApp := func() *App {
		return New("Sec", func(ctx *goxrt.Context) goxrt.Component {
			return &counterTestComp{ctx: ctx, count: 1, label: "Sec"}
		})
	}
	serve := func(app *App, target string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", target, rec.Code)
		}
		return rec
	}

	// Safe defaults on a plain HTTP request: everything except HSTS, which is
	// only sent over HTTPS.
	rec := serve(newApp(), "http://example.com/")
	for name, want := range map[string]string{
		"X-Content-Type-Options":     "nosniff",
		"X-Frame-Options":            "SAMEORIGIN",
		"Referrer-Policy":            "strict-origin-when-cross-origin",
		"Permissions-Policy":         "camera=(), microphone=(), geolocation=(), payment=()",
		"Cross-Origin-Opener-Policy": "same-origin",
		"Content-Security-Policy":    "object-src 'none'; base-uri 'self'; frame-ancestors 'self'",
		"Strict-Transport-Security":  "",
	} {
		if got := rec.Header().Get(name); got != want {
			t.Errorf("HTTP %s = %q, want %q", name, got, want)
		}
	}

	// Direct HTTPS requests also carry the default HSTS header.
	recHTTPS := serve(newApp(), "https://example.com/")
	if got := recHTTPS.Header().Get("Strict-Transport-Security"); got != "max-age=31536000; includeSubDomains" {
		t.Errorf("HTTPS Strict-Transport-Security = %q, want default", got)
	}

	// Configured values win over the defaults, and empty (or "-" for X-Frame-Options) disables a header.
	custom := newApp()
	custom.XFrameOptions = "DENY"
	custom.ReferrerPolicy = "no-referrer"
	custom.PermissionsPolicy = "camera=(self)"
	custom.CrossOriginOpenerPolicy = "same-origin-allow-popups"
	custom.CSP = "default-src 'self'"
	custom.HSTS = "max-age=60"
	custom.XContentTypeOptions = ""
	recCustom := serve(custom, "https://example.com/")
	for name, want := range map[string]string{
		"X-Content-Type-Options":     "",
		"X-Frame-Options":            "DENY",
		"Referrer-Policy":            "no-referrer",
		"Permissions-Policy":         "camera=(self)",
		"Cross-Origin-Opener-Policy": "same-origin-allow-popups",
		"Content-Security-Policy":    "default-src 'self'",
		"Strict-Transport-Security":  "max-age=60",
	} {
		if got := recCustom.Header().Get(name); got != want {
			t.Errorf("custom %s = %q, want %q", name, got, want)
		}
	}

	disabled := newApp()
	disabled.XFrameOptions = "-"
	disabled.ReferrerPolicy = ""
	disabled.PermissionsPolicy = ""
	disabled.CrossOriginOpenerPolicy = ""
	disabled.CSP = ""
	disabled.HSTS = ""
	disabled.XContentTypeOptions = ""
	recDisabled := serve(disabled, "https://example.com/")
	for _, name := range []string{
		"X-Content-Type-Options", "X-Frame-Options", "Referrer-Policy",
		"Permissions-Policy", "Cross-Origin-Opener-Policy",
		"Content-Security-Policy", "Strict-Transport-Security",
	} {
		if got := recDisabled.Header().Get(name); got != "" {
			t.Errorf("disabled %s = %q, want empty", name, got)
		}
	}

	// A header already set on the response is not overwritten.
	app := newApp()
	req := httptest.NewRequest(http.MethodGet, "https://example.com/", nil)
	recPreset := httptest.NewRecorder()
	recPreset.Header().Set("Permissions-Policy", "already-set")
	recPreset.Header().Set("X-Frame-Options", "ALLOW-FROM https://example.org")
	recPreset.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
	app.applySecurityHeaders(recPreset, req)
	for name, want := range map[string]string{
		"Permissions-Policy":      "already-set",
		"X-Frame-Options":         "ALLOW-FROM https://example.org",
		"Content-Security-Policy": "frame-ancestors 'none'",
	} {
		if got := recPreset.Header().Get(name); got != want {
			t.Errorf("preset %s overwritten: got %q, want %q", name, got, want)
		}
	}
}

type failingRenderComp struct{ err error }

func (c failingRenderComp) Render(io.Writer) error { return c.err }

func TestHandleIndexRenderErrorGatedOnDevMode(t *testing.T) {
	secretErr := errors.New("internal db credential leak")

	prodApp := New("Prod", func(*goxrt.Context) goxrt.Component {
		return failingRenderComp{err: secretErr}
	})
	prodApp.DevMode = false

	recProd := httptest.NewRecorder()
	prodApp.ServeHTTP(recProd, httptest.NewRequest(http.MethodGet, "/", nil))
	if recProd.Code != http.StatusInternalServerError {
		t.Fatalf("prod status = %d, want 500", recProd.Code)
	}
	if strings.Contains(recProd.Body.String(), secretErr.Error()) {
		t.Fatalf("prod body leaked render error: %q", recProd.Body.String())
	}

	devApp := New("Dev", func(*goxrt.Context) goxrt.Component {
		return failingRenderComp{err: secretErr}
	})
	devApp.DevMode = true

	recDev := httptest.NewRecorder()
	devApp.ServeHTTP(recDev, httptest.NewRequest(http.MethodGet, "/", nil))
	if recDev.Code != http.StatusInternalServerError {
		t.Fatalf("dev status = %d, want 500", recDev.Code)
	}
	if !strings.Contains(recDev.Body.String(), secretErr.Error()) {
		t.Fatalf("dev body = %q, want error detail %q", recDev.Body.String(), secretErr.Error())
	}
}

func TestSecurityHeadersTrustedProxyHSTS(t *testing.T) {
	const defaultSTS = "max-age=31536000; includeSubDomains"
	tests := []struct {
		name       string
		configure  func(*App)
		proto      string
		remoteAddr string
		want       string
	}{
		{name: "forwarded proto ignored by default", proto: "https", want: ""},
		{name: "TrustProxy honours forwarded https", configure: func(a *App) { a.TrustProxy = true }, proto: "https", want: defaultSTS},
		{name: "TrustProxy honours upper case proto", configure: func(a *App) { a.TrustProxy = true }, proto: "HTTPS", want: defaultSTS},
		{name: "TrustProxy uses first forwarded proto", configure: func(a *App) { a.TrustProxy = true }, proto: "https, http", want: defaultSTS},
		{name: "TrustProxy ignores forwarded http", configure: func(a *App) { a.TrustProxy = true }, proto: "http", want: ""},
		{name: "TrustProxy ignores invalid proto", configure: func(a *App) { a.TrustProxy = true }, proto: "ftp", want: ""},
		{name: "TrustedProxies CIDR match", configure: func(a *App) { a.TrustedProxies = []string{"10.0.0.0/8"} }, proto: "https", remoteAddr: "10.1.2.3:1234", want: defaultSTS},
		{name: "TrustedProxies CIDR mismatch", configure: func(a *App) { a.TrustedProxies = []string{"10.0.0.0/8"} }, proto: "https", remoteAddr: "203.0.113.9:1234", want: ""},
		{name: "TrustedProxies exact IP match", configure: func(a *App) { a.TrustedProxies = []string{"10.1.2.3"} }, proto: "https", remoteAddr: "10.1.2.3:1234", want: defaultSTS},
		{name: "TrustedProxies wildcard", configure: func(a *App) { a.TrustedProxies = []string{"*"} }, proto: "https", remoteAddr: "203.0.113.9:1234", want: defaultSTS},
		{name: "custom HSTS behind proxy", configure: func(a *App) { a.TrustProxy = true; a.HSTS = "max-age=60" }, proto: "https", want: "max-age=60"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := New("Sec", func(ctx *goxrt.Context) goxrt.Component {
				return &counterTestComp{ctx: ctx, count: 1, label: "Sec"}
			})
			if tt.configure != nil {
				tt.configure(app)
			}
			req := httptest.NewRequest(http.MethodGet, "http://internal.example/", nil)
			if tt.proto != "" {
				req.Header.Set("X-Forwarded-Proto", tt.proto)
			}
			if tt.remoteAddr != "" {
				req.RemoteAddr = tt.remoteAddr
			}
			rec := httptest.NewRecorder()
			app.ServeHTTP(rec, req)
			if got := rec.Header().Get("Strict-Transport-Security"); got != tt.want {
				t.Errorf("Strict-Transport-Security = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestWebSocketOriginBehindTrustedProxy(t *testing.T) {
	request := func(origin, forwardedHost, forwardedProto, remoteAddr string) *http.Request {
		req := httptest.NewRequest(http.MethodGet, "http://internal.example:8080/_gox/ws", nil)
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if forwardedHost != "" {
			req.Header.Set("X-Forwarded-Host", forwardedHost)
		}
		if forwardedProto != "" {
			req.Header.Set("X-Forwarded-Proto", forwardedProto)
		}
		if remoteAddr != "" {
			req.RemoteAddr = remoteAddr
		}
		return req
	}
	tests := []struct {
		name      string
		configure func(*App)
		req       *http.Request
		want      bool
	}{
		{name: "direct same origin", req: request("http://internal.example:8080", "", "", ""), want: true},
		{name: "direct cross origin", req: request("https://evil.example", "", "", ""), want: false},
		{name: "forwarded host ignored by default", req: request("https://example.com", "example.com", "https", ""), want: false},
		{name: "TrustProxy uses forwarded host", configure: func(a *App) { a.TrustProxy = true }, req: request("https://example.com", "example.com", "https", ""), want: true},
		{name: "TrustProxy forwarded host mismatch", configure: func(a *App) { a.TrustProxy = true }, req: request("https://example.com", "other.example", "https", ""), want: false},
		{name: "TrustProxy malformed forwarded host", configure: func(a *App) { a.TrustProxy = true }, req: request("https://example.com", "example.com/evil", "https", ""), want: false},
		{name: "TrustedProxies CIDR match", configure: func(a *App) { a.TrustedProxies = []string{"10.0.0.0/8"} }, req: request("https://example.com", "example.com", "https", "10.1.2.3:1234"), want: true},
		{name: "TrustedProxies CIDR mismatch", configure: func(a *App) { a.TrustedProxies = []string{"10.0.0.0/8"} }, req: request("https://example.com", "example.com", "https", "203.0.113.9:1234"), want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := New("WS", func(ctx *goxrt.Context) goxrt.Component {
				return &counterTestComp{ctx: ctx, count: 1, label: "WS"}
			})
			if tt.configure != nil {
				tt.configure(app)
			}
			if got := app.wsOriginAllowed(tt.req); got != tt.want {
				t.Errorf("wsOriginAllowed() = %v, want %v", got, tt.want)
			}
		})
	}
}

func rawWSUpgradeRequestWithForwarded(t *testing.T, tsURL, origin, forwardedHost, forwardedProto string) (net.Conn, string) {
	t.Helper()
	host := strings.TrimPrefix(tsURL, "http://")
	conn, err := net.Dial("tcp", host)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	keyBytes := make([]byte, 16)
	_, _ = rand.Read(keyBytes)
	wsKey := base64.StdEncoding.EncodeToString(keyBytes)
	fmt.Fprintf(conn, "GET /_gox/ws HTTP/1.1\r\nHost: %s\r\nOrigin: %s\r\nX-Forwarded-Host: %s\r\nX-Forwarded-Proto: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n\r\n", host, origin, forwardedHost, forwardedProto, wsKey)
	br := bufio.NewReader(conn)
	statusLine, err := br.ReadString('\n')
	if err != nil {
		conn.Close()
		t.Fatalf("read status: %v", err)
	}
	return conn, statusLine
}

func TestWebSocketUpgradeBehindTrustedProxy(t *testing.T) {
	mkApp := func(trust bool) (*App, *httptest.Server) {
		app := New("WS", func(ctx *goxrt.Context) goxrt.Component {
			return &counterTestComp{ctx: ctx, count: 1, label: "WS"}
		})
		app.TrustProxy = trust
		return app, httptest.NewServer(app)
	}

	app, ts := mkApp(true)
	conn, status := rawWSUpgradeRequestWithForwarded(t, ts.URL, "https://example.com", "example.com", "https")
	conn.Close()
	ts.Close()
	_ = app
	if !strings.Contains(status, "101") {
		t.Fatalf("trusted proxy WS status = %q, want 101", status)
	}

	_, ts2 := mkApp(false)
	conn2, status2 := rawWSUpgradeRequestWithForwarded(t, ts2.URL, "https://example.com", "example.com", "https")
	conn2.Close()
	ts2.Close()
	if !strings.Contains(status2, "403") {
		t.Fatalf("untrusted forwarded WS status = %q, want 403", status2)
	}
}

func TestWebSocketMaxSessionsLimit(t *testing.T) {
	app := New("Test", func(ctx *goxrt.Context) goxrt.Component {
		return &counterTestComp{ctx: ctx, count: 1, label: "Cap"}
	})
	app.MaxSessions = 1

	ts := httptest.NewServer(app)
	defer ts.Close()

	conn, br := dialTestWS(t, ts.URL)
	_ = readTestWSMessage(t, br)
	if got := app.ActiveSessions(); got != 1 {
		conn.Close()
		t.Fatalf("ActiveSessions() = %d, want 1", got)
	}

	req, err := http.NewRequest(http.MethodGet, ts.URL+"/_gox/ws", nil)
	if err != nil {
		conn.Close()
		t.Fatal(err)
	}
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		conn.Close()
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusServiceUnavailable {
		conn.Close()
		t.Fatalf("second WS status = %d, want 503", res.StatusCode)
	}

	conn.Close()
	deadline := time.Now().Add(2 * time.Second)
	for app.ActiveSessions() != 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := app.ActiveSessions(); got != 0 {
		t.Fatalf("ActiveSessions() after disconnect = %d, want 0", got)
	}
}

// asyncLoadTestComp renders state that is changed both by event handlers and
// by background goroutines through ctx.Update. The "slow" handler stays on the
// session worker until release is closed.
type asyncLoadTestComp struct {
	ctx     *goxrt.Context
	status  string
	count   int
	entered chan struct{}
	release chan struct{}
}

func (c *asyncLoadTestComp) Render(w io.Writer) error {
	c.ctx.RegisterHandler("slow", func(_ []any) {
		close(c.entered)
		c.count++
		<-c.release
	})
	_, err := fmt.Fprintf(w, `<div><p>%s</p><span>count:%d</span><button data-gox-on-click="slow">+1</button></div>`, c.status, c.count)
	return err
}

func TestWebSocketBackgroundUpdatePushesPatch(t *testing.T) {
	compCh := make(chan *asyncLoadTestComp, 1)
	app := New("Test", func(ctx *goxrt.Context) goxrt.Component {
		c := &asyncLoadTestComp{ctx: ctx, status: "loading", entered: make(chan struct{}), release: make(chan struct{})}
		compCh <- c
		return c
	})
	ts := httptest.NewServer(app)
	defer ts.Close()

	conn, br := dialTestWS(t, ts.URL)
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))

	comp := <-compCh
	if initMsg := readTestWSMessage(t, br); !strings.Contains(initMsg.HTML, "<p>loading</p>") {
		t.Fatalf("unexpected initial HTML: %s", initMsg.HTML)
	}

	// A background "data load" publishes its result through ctx.Update.
	loaded := make(chan bool, 1)
	go func() {
		loaded <- comp.ctx.Update(func() { comp.status = "loaded" })
	}()
	if msg := readTestWSMessage(t, br); msg.Type != "patch" || !strings.Contains(msg.HTML, "<p>loaded</p>") {
		t.Fatalf("expected a patch with the background state, got type=%q html=%s", msg.Type, msg.HTML)
	}
	if !<-loaded {
		t.Fatal("Update on a live session returned false")
	}

	// While an event handler is still running on the session worker, a
	// background Update must wait for it instead of writing count concurrently
	// (a concurrent write is reported by go test -race).
	sendTestWSMessage(t, conn, clientMessage{Type: "event", ID: "slow"})
	select {
	case <-comp.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("slow handler did not start")
	}
	if !comp.ctx.Update(func() { comp.count += 10 }) {
		t.Fatal("Update on a live session returned false")
	}
	close(comp.release)

	var lastHTML string
	for i := 0; i < 3 && !strings.Contains(lastHTML, "count:11"); i++ {
		lastHTML = readTestWSMessage(t, br).HTML
	}
	if !strings.Contains(lastHTML, "count:11") {
		t.Fatalf("expected count:11 after the handler and the background update, got %s", lastHTML)
	}
}

func TestWebSocketUpdateAfterDisconnectReturnsFalse(t *testing.T) {
	ctxCh := make(chan *goxrt.Context, 1)
	app := New("Test", func(ctx *goxrt.Context) goxrt.Component {
		ctxCh <- ctx
		return &counterTestComp{ctx: ctx, count: 1, label: "GoX"}
	})
	ts := httptest.NewServer(app)
	defer ts.Close()

	conn, br := dialTestWS(t, ts.URL)
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	sessCtx := <-ctxCh
	_ = readTestWSMessage(t, br)

	// Hold the session worker inside one update, then queue more behind it.
	started := make(chan struct{})
	release := make(chan struct{})
	releaseWorker := func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}
	defer releaseWorker()
	if !sessCtx.Update(func() { close(started); <-release }) {
		t.Fatal("Update on a live session returned false")
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("session worker did not run the queued update")
	}
	var lateRuns atomic.Int32
	for i := 0; i < wsEventQueueSize+1; i++ {
		if !sessCtx.Update(func() { lateRuns.Add(1) }) {
			t.Fatalf("Update %d on a live session returned false", i)
		}
	}

	_ = conn.Close()
	select {
	case <-sessCtx.ReqCtx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("ReqCtx was not cancelled after the tab disconnected")
	}

	closed := make(chan bool, 1)
	go func() {
		closed <- sessCtx.Update(func() { lateRuns.Add(1) })
	}()
	select {
	case ok := <-closed:
		if ok {
			t.Fatal("Update returned true after the session closed")
		}
	case <-time.After(time.Second):
		t.Fatal("Update blocked after the session closed")
	}

	// Let the worker leave the held update: the callbacks still queued behind it
	// are dropped because the session has ended.
	releaseWorker()
	time.Sleep(100 * time.Millisecond)
	if got := lateRuns.Load(); got != 0 {
		t.Fatalf("%d update callbacks ran after the session closed, want 0", got)
	}
}

func TestWSSessionUpdateQueueLimitAndCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sess := &wsSession{ctx: ctx, rtCtx: goxrt.NewContext(), updNotify: make(chan struct{}, 1)}
	var dirty int
	sess.rtCtx.OnDirty = func() { dirty++ }

	runs := 0
	for i := 0; i < wsUpdateQueueLimit; i++ {
		if !sess.queueUpdate(func() { runs++ }) {
			t.Fatalf("queueUpdate %d below the limit returned false", i)
		}
	}
	if sess.queueUpdate(func() { runs++ }) {
		t.Fatal("queueUpdate over the limit returned true")
	}
	select {
	case <-sess.updNotify:
	default:
		t.Fatal("queueUpdate did not wake the session worker")
	}

	sess.runPendingUpdates()
	if runs != wsUpdateQueueLimit {
		t.Fatalf("runPendingUpdates ran %d callbacks, want %d", runs, wsUpdateQueueLimit)
	}
	if dirty != 1 {
		t.Fatalf("runPendingUpdates pushed %d renders, want 1", dirty)
	}
	if !sess.queueUpdate(func() { runs++ }) {
		t.Fatal("queueUpdate returned false after the queue drained")
	}

	cancel()
	sess.runPendingUpdates()
	if runs != wsUpdateQueueLimit {
		t.Fatalf("a queued callback ran after the session context was cancelled")
	}
	if sess.queueUpdate(func() { runs++ }) {
		t.Fatal("queueUpdate returned true after the session context was cancelled")
	}
}

// floodUpdateTestComp queues many ctx.Update callbacks from an event handler,
// which runs on the session worker that also runs those callbacks.
type floodUpdateTestComp struct {
	ctx     *goxrt.Context
	count   int
	results chan []bool
}

func (c *floodUpdateTestComp) Render(w io.Writer) error {
	c.ctx.RegisterHandler("flood", func(_ []any) {
		results := make([]bool, 0, wsEventQueueSize+2)
		for i := 0; i < wsEventQueueSize+1; i++ {
			results = append(results, c.ctx.Update(func() { c.count++ }))
		}
		// An Update issued from inside another Update's fn must not block either.
		results = append(results, c.ctx.Update(func() {
			c.ctx.Update(func() { c.count++ })
		}))
		c.results <- results
	})
	_, err := fmt.Fprintf(w, `<div><span>count:%d</span><button data-gox-on-click="flood">flood</button></div>`, c.count)
	return err
}

func TestWebSocketUpdateFromSessionWorkerDoesNotBlock(t *testing.T) {
	compCh := make(chan *floodUpdateTestComp, 1)
	app := New("Test", func(ctx *goxrt.Context) goxrt.Component {
		c := &floodUpdateTestComp{ctx: ctx, results: make(chan []bool, 1)}
		compCh <- c
		return c
	})
	ts := httptest.NewServer(app)
	defer ts.Close()

	conn, br := dialTestWS(t, ts.URL)
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	comp := <-compCh
	_ = readTestWSMessage(t, br)

	sendTestWSMessage(t, conn, clientMessage{Type: "event", ID: "flood"})
	var results []bool
	select {
	case results = <-comp.results:
	case <-time.After(2 * time.Second):
		t.Fatalf("event handler calling ctx.Update %d times on the session worker did not return", wsEventQueueSize+2)
	}
	for i, ok := range results {
		if !ok {
			t.Fatalf("Update %d from the session worker returned false", i)
		}
	}

	want := fmt.Sprintf("count:%d", wsEventQueueSize+2)
	var lastHTML string
	for i := 0; i < 5 && !strings.Contains(lastHTML, want); i++ {
		lastHTML = readTestWSMessage(t, br).HTML
	}
	if !strings.Contains(lastHTML, want) {
		t.Fatalf("expected %s after all queued updates ran, got %s", want, lastHTML)
	}
}

// ssrUpdateTestComp calls ctx.Update while rendering, standing in for a
// background goroutine that finishes during server-side rendering.
type ssrUpdateTestComp struct {
	ctx *goxrt.Context
	ran bool
}

func (c *ssrUpdateTestComp) Render(w io.Writer) error {
	ok := c.ctx.Update(func() { c.ran = true })
	_, err := fmt.Fprintf(w, `<p>update:%t ran:%t</p>`, ok, c.ran)
	return err
}

func TestSSRRefusesUpdate(t *testing.T) {
	app := New("Test", func(ctx *goxrt.Context) goxrt.Component {
		return &ssrUpdateTestComp{ctx: ctx}
	})
	ts := httptest.NewServer(app)
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if !strings.Contains(string(body), "<p>update:false ran:false</p>") {
		t.Fatalf("SSR should refuse ctx.Update without running fn, got: %s", body)
	}
}

func TestWebSocketRejectsUnmaskedClientFrame(t *testing.T) {
	srvConn, cliConn := net.Pipe()
	defer srvConn.Close()
	defer cliConn.Close()

	ws := &wsConn{conn: srvConn, br: bufio.NewReader(srvConn)}
	go func() {
		buf := make([]byte, 16)
		_, _ = cliConn.Read(buf)
	}()
	go func() {
		_, _ = cliConn.Write([]byte{0x81, 0x02, 'h', 'i'})
	}()

	_, err := ws.ReadText()
	if err == nil || !strings.Contains(err.Error(), "unmasked") {
		t.Fatalf("expected unmasked client frame error, got: %v", err)
	}
}

type liveInputTestComp struct {
	ctx    *goxrt.Context
	search string
	cat    string
}

func (c *liveInputTestComp) Render(w io.Writer) error {
	c.ctx.RegisterBinder("search", func(v string) { c.search = v })
	evtID := c.ctx.NextEventID()
	c.ctx.RegisterHandler(evtID, func(args []any) {
		if len(args) > 0 {
			if s, ok := args[0].(string); ok {
				c.cat = s
			}
		}
	})
	_, err := fmt.Fprintf(w, `<div><input data-gox-bind="search" data-gox-live="150" value=%q /><select data-gox-on-change=%q value=%q></select><p>match:%s|cat:%s</p></div>`,
		c.search, evtID, c.cat, c.search, c.cat)
	return err
}

func TestLiveBindInputChangeAndCoalescing(t *testing.T) {
	app := New("LiveTest", func(ctx *goxrt.Context) goxrt.Component {
		return &liveInputTestComp{ctx: ctx}
	})

	// 1. client.js includes live input/change listeners and focused-element guard markers
	recJS := httptest.NewRecorder()
	app.ServeHTTP(recJS, httptest.NewRequest(http.MethodGet, "/_gox/client.js", nil))
	js := recJS.Body.String()
	for _, marker := range []string{
		"data-gox-live",
		"data-gox-on-input",
		"data-gox-on-change",
		"document.activeElement",
		"lastAck",
		"debounceTimers",
	} {
		if !strings.Contains(js, marker) {
			t.Fatalf("expected %q in /_gox/client.js", marker)
		}
	}

	ts := httptest.NewServer(app)
	defer ts.Close()
	conn, br := dialTestWS(t, ts.URL)
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))

	initMsg := readTestWSMessage(t, br)
	if !strings.Contains(initMsg.HTML, "match:|cat:") {
		t.Fatalf("unexpected initial render: %+v", initMsg)
	}

	// 2. Live "bind" message updates bound field immediately and echoes Ack
	sendTestWSMessage(t, conn, clientMessage{
		Type:  "bind",
		Seq:   1,
		Binds: map[string]string{"search": "aurora"},
	})
	bindMsg := readTestWSMessage(t, br)
	if bindMsg.Ack != 1 || !strings.Contains(bindMsg.HTML, "match:aurora|cat:") {
		t.Fatalf("unexpected live bind patch: %+v", bindMsg)
	}

	// 3. "event" with Value passes args[0] to onChange/onInput handler and echoes Ack
	sendTestWSMessage(t, conn, clientMessage{
		Type:  "event",
		ID:    "evt_1",
		Seq:   2,
		Value: "backend",
		Binds: map[string]string{"search": "aurora"},
	})
	evtMsg := readTestWSMessage(t, br)
	if evtMsg.Ack != 2 || !strings.Contains(evtMsg.HTML, "match:aurora|cat:backend") {
		t.Fatalf("unexpected event Value patch: %+v", evtMsg)
	}

	// 4. Burst exceeding wsEventQueueSize (64) coalesces binds and preserves the final value + Ack
	const totalBurst = 90
	const finalSeq = uint64(10 + totalBurst - 1)
	for i := 0; i < totalBurst; i++ {
		seq := uint64(10 + i)
		sendTestWSMessage(t, conn, clientMessage{
			Type:  "bind",
			Seq:   seq,
			Binds: map[string]string{"search": fmt.Sprintf("q%d", i+1)},
		})
	}

	deadline := time.Now().Add(5 * time.Second)
	var latest serverMessage
	for time.Now().Before(deadline) {
		msg := readTestWSMessage(t, br)
		latest = msg
		if strings.Contains(msg.HTML, fmt.Sprintf("match:q%d|cat:backend", totalBurst)) && msg.Ack == finalSeq {
			return
		}
	}
	t.Fatalf("burst did not settle on final value q%d with ack %d; latest=%+v", totalBurst, finalSeq, latest)
}

type keyFocusTestComp struct {
	ctx     *goxrt.Context
	draft   string
	lastKey string
	focused bool
}

func (c *keyFocusTestComp) Render(w io.Writer) error {
	c.ctx.RegisterBinder("draft", func(v string) { c.draft = v })
	keyID := c.ctx.NextEventID()
	c.ctx.RegisterHandler(keyID, func(args []any) {
		c.lastKey = ""
		if len(args) > 0 {
			if s, ok := args[0].(string); ok {
				c.lastKey = s
			}
		}
	})
	focusID := c.ctx.NextEventID()
	c.ctx.RegisterHandler(focusID, func(_ []any) { c.focused = true })
	blurID := c.ctx.NextEventID()
	c.ctx.RegisterHandler(blurID, func(_ []any) { c.focused = false })
	_, err := fmt.Fprintf(w, `<div><input data-gox-bind="draft" value=%q data-gox-on-keydown=%q data-gox-on-focus=%q data-gox-on-blur=%q /><p>key:%s|draft:%s|focused:%t</p></div>`,
		c.draft, keyID, focusID, blurID, c.lastKey, c.draft, c.focused)
	return err
}

func TestKeyAndFocusEvents(t *testing.T) {
	app := New("KeyFocusTest", func(ctx *goxrt.Context) goxrt.Component {
		return &keyFocusTestComp{ctx: ctx}
	})

	// 1. client.js delegates key and focus events (focus/blur do not bubble, so focusin/focusout)
	recJS := httptest.NewRecorder()
	app.ServeHTTP(recJS, httptest.NewRequest(http.MethodGet, "/_gox/client.js", nil))
	js := recJS.Body.String()
	for _, marker := range []string{
		`delegateEvent("keydown", "keydown", true)`,
		`delegateEvent("keyup", "keyup", true)`,
		`delegateEvent("focusin", "focus", false)`,
		`delegateEvent("focusout", "blur", false)`,
		"if (withKey && e.isComposing) return;",
		"clearAllDebounces();",
		"payload.value = e.key",
	} {
		if !strings.Contains(js, marker) {
			t.Fatalf("expected %q in /_gox/client.js", marker)
		}
	}

	ts := httptest.NewServer(app)
	defer ts.Close()
	conn, br := dialTestWS(t, ts.URL)
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))

	initMsg := readTestWSMessage(t, br)
	if !strings.Contains(initMsg.HTML, "key:|draft:|focused:false") {
		t.Fatalf("unexpected initial render: %+v", initMsg)
	}
	const keyEventID, focusEventID, blurEventID = "evt_1", "evt_2", "evt_3"

	// 2. focus event runs the onFocus handler
	sendTestWSMessage(t, conn, clientMessage{Type: "event", ID: focusEventID, Seq: 1})
	if msg := readTestWSMessage(t, br); msg.Ack != 1 || !strings.Contains(msg.HTML, "focused:true") {
		t.Fatalf("unexpected focus patch: %+v", msg)
	}

	// 3. keydown passes ev.key to the handler and applies buffered binds first
	sendTestWSMessage(t, conn, clientMessage{
		Type:  "event",
		ID:    keyEventID,
		Seq:   2,
		Value: "Enter",
		Binds: map[string]string{"draft": "ship it"},
	})
	if msg := readTestWSMessage(t, br); msg.Ack != 2 || !strings.Contains(msg.HTML, "key:Enter|draft:ship it|focused:true") {
		t.Fatalf("unexpected keydown patch: %+v", msg)
	}

	// 4. blur event runs the onBlur handler
	sendTestWSMessage(t, conn, clientMessage{Type: "event", ID: blurEventID, Seq: 3})
	if msg := readTestWSMessage(t, br); msg.Ack != 3 || !strings.Contains(msg.HTML, "focused:false") {
		t.Fatalf("unexpected blur patch: %+v", msg)
	}
}

type testCtxKey string

type statusWrapperWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWrapperWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWrapperWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func TestMiddlewareContextAndRouteGuards(t *testing.T) {
	const userKey testCtxKey = "user"

	tree := goxrouter.NewTree()
	_ = tree.Add("/", func(_ *goxrt.Context, _ *goxrouter.Nav, _ goxrouter.Params) (goxrt.Component, bool) {
		return &staticTextComp{html: "<p>home</p>"}, true
	})
	_ = tree.Add("/login", func(_ *goxrt.Context, _ *goxrouter.Nav, _ goxrouter.Params) (goxrt.Component, bool) {
		return &staticTextComp{html: "<p>login</p>"}, true
	})
	requireUser := func(ctx context.Context) (string, bool) {
		u, _ := ctx.Value(userKey).(string)
		if u == "" {
			return "/login", false
		}
		return "", true
	}
	_ = tree.Add("/dashboard", func(ctx *goxrt.Context, _ *goxrouter.Nav, _ goxrouter.Params) (goxrt.Component, bool) {
		u, _ := ctx.ReqCtx.Value(userKey).(string)
		return &staticTextComp{html: fmt.Sprintf("<p>dashboard:%s</p>", u)}, true
	}, goxrouter.WithGuards(requireUser))

	app := NewWithRouter("MW", tree)
	app.StaticFS = fstest.MapFS{
		"app.txt": &fstest.MapFile{Data: []byte("static-ok")},
	}

	var order []string
	var lastStatus atomic.Int32
	app.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			order = append(order, "mw1")
			sw := &statusWrapperWriter{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(sw, r)
			lastStatus.Store(int32(sw.status))
		})
	})
	app.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			order = append(order, "mw2")
			w.Header().Set("X-Middleware", "applied")
			if u := r.Header.Get("X-User"); u != "" {
				r = r.WithContext(context.WithValue(r.Context(), userKey, u))
			}
			next.ServeHTTP(w, r)
		})
	})

	// 1. Static asset runs through middleware chain in registration order
	recStatic := httptest.NewRecorder()
	app.ServeHTTP(recStatic, httptest.NewRequest(http.MethodGet, "/app.txt", nil))
	if recStatic.Code != http.StatusOK || recStatic.Body.String() != "static-ok" || recStatic.Header().Get("X-Middleware") != "applied" {
		t.Fatalf("static with middleware failed: code=%d hdr=%q body=%q", recStatic.Code, recStatic.Header().Get("X-Middleware"), recStatic.Body.String())
	}
	if strings.Join(order, ",") != "mw1,mw2" {
		t.Fatalf("middleware execution order = %v, want [mw1 mw2]", order)
	}

	// 2. Guarded SSR route redirects when middleware did not populate user context
	recUnauth := httptest.NewRecorder()
	app.ServeHTTP(recUnauth, httptest.NewRequest(http.MethodGet, "/dashboard", nil))
	if recUnauth.Code != http.StatusFound || recUnauth.Header().Get("Location") != "/login" {
		t.Fatalf("unauthenticated /dashboard: code=%d location=%q", recUnauth.Code, recUnauth.Header().Get("Location"))
	}
	if got := lastStatus.Load(); got != http.StatusFound {
		t.Fatalf("wrapped ResponseWriter status = %d, want 302", got)
	}

	// 3. Guarded SSR route succeeds when middleware populates r.Context()
	reqAuth := httptest.NewRequest(http.MethodGet, "/dashboard", nil)
	reqAuth.Header.Set("X-User", "alice")
	recAuth := httptest.NewRecorder()
	app.ServeHTTP(recAuth, reqAuth)
	if recAuth.Code != http.StatusOK || !strings.Contains(recAuth.Body.String(), "<p>dashboard:alice</p>") {
		t.Fatalf("authenticated /dashboard: code=%d body=%s", recAuth.Code, recAuth.Body.String())
	}

	// 4. WebSocket route guard receives middleware context and Hijack works through ResponseWriter wrapper
	ts := httptest.NewServer(app)
	defer ts.Close()

	dialWithUser := func(wsPath, user string) (net.Conn, *bufio.Reader) {
		t.Helper()
		conn, err := net.Dial("tcp", strings.TrimPrefix(ts.URL, "http://"))
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		keyBytes := make([]byte, 16)
		_, _ = rand.Read(keyBytes)
		wsKey := base64.StdEncoding.EncodeToString(keyBytes)
		extra := ""
		if user != "" {
			extra = fmt.Sprintf("X-User: %s\r\n", user)
		}
		fmt.Fprintf(conn, "GET %s HTTP/1.1\r\nHost: localhost\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n%s\r\n", wsPath, wsKey, extra)
		br := bufio.NewReader(conn)
		statusLine, err := br.ReadString('\n')
		if err != nil || !strings.Contains(statusLine, "101") {
			conn.Close()
			t.Fatalf("expected 101 Switching Protocols, got %q (err=%v)", statusLine, err)
		}
		for {
			line, err := br.ReadString('\n')
			if err != nil {
				conn.Close()
				t.Fatalf("read header: %v", err)
			}
			if line == "\r\n" {
				break
			}
		}
		return conn, br
	}

	connUnauth, brUnauth := dialWithUser("/_gox/ws?path=/dashboard", "")
	defer connUnauth.Close()
	msgUnauth := readTestWSMessage(t, brUnauth)
	if !strings.Contains(msgUnauth.HTML, "<p>login</p>") || msgUnauth.URL != "/login" {
		t.Fatalf("expected unauthenticated WS guard redirect to /login, got %+v", msgUnauth)
	}

	connAuth, brAuth := dialWithUser("/_gox/ws?path=/dashboard", "alice")
	defer connAuth.Close()
	msgAuth := readTestWSMessage(t, brAuth)
	if !strings.Contains(msgAuth.HTML, "<p>dashboard:alice</p>") {
		t.Fatalf("expected authenticated WS dashboard:alice, got %+v", msgAuth)
	}
}

func TestCustomHandleAndHandleFunc(t *testing.T) {
	app := New("CustomHandlers", func(ctx *goxrt.Context) goxrt.Component {
		return &counterTestComp{ctx: ctx, count: 1, label: "GoVex"}
	})
	app.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Wrapped", "1")
			next.ServeHTTP(w, r)
		})
	})
	app.Handle("/webhooks/ping", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	app.HandleFunc("/api/health", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "healthy")
	})

	// Custom Handle endpoint
	recHook := httptest.NewRecorder()
	app.ServeHTTP(recHook, httptest.NewRequest(http.MethodPost, "/webhooks/ping", nil))
	if recHook.Code != http.StatusOK || recHook.Body.String() != `{"ok":true}` || recHook.Header().Get("X-Wrapped") != "1" {
		t.Fatalf("custom Handle failed: code=%d hdr=%q body=%q", recHook.Code, recHook.Header().Get("X-Wrapped"), recHook.Body.String())
	}

	// Custom HandleFunc endpoint
	recHealth := httptest.NewRecorder()
	app.ServeHTTP(recHealth, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	if recHealth.Code != http.StatusOK || recHealth.Body.String() != "healthy" || recHealth.Header().Get("X-Wrapped") != "1" {
		t.Fatalf("custom HandleFunc failed: code=%d hdr=%q body=%q", recHealth.Code, recHealth.Header().Get("X-Wrapped"), recHealth.Body.String())
	}

	// GoVex SSR and client.js routes continue serving cleanly
	recRoot := httptest.NewRecorder()
	app.ServeHTTP(recRoot, httptest.NewRequest(http.MethodGet, "/", nil))
	if recRoot.Code != http.StatusOK || !strings.Contains(recRoot.Body.String(), "<span>GoVex:1</span>") {
		t.Fatalf("SSR / failed alongside custom handlers: code=%d body=%s", recRoot.Code, recRoot.Body.String())
	}

	recJS := httptest.NewRecorder()
	app.ServeHTTP(recJS, httptest.NewRequest(http.MethodGet, "/_gox/client.js", nil))
	if recJS.Code != http.StatusOK || !strings.Contains(recJS.Body.String(), "morphRoot") {
		t.Fatalf("/_gox/client.js failed alongside custom handlers: code=%d", recJS.Code)
	}
}

func gunzipTestBody(t *testing.T, data []byte) []byte {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("gzip.NewReader: %v", err)
	}
	defer zr.Close()
	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatalf("read gzip body: %v", err)
	}
	return out
}

func varyHasAcceptEncoding(h http.Header) bool {
	for _, v := range h.Values("Vary") {
		for _, part := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(part), "Accept-Encoding") {
				return true
			}
		}
	}
	return false
}

func TestClientJSETagAndGzip(t *testing.T) {
	app := New("Test", func(ctx *goxrt.Context) goxrt.Component {
		return &counterTestComp{ctx: ctx}
	})
	get := func(method string, hdr map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/_gox/client.js", nil)
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		return rec
	}

	plain := get(http.MethodGet, nil)
	etag := plain.Header().Get("ETag")
	if plain.Code != http.StatusOK || !bytes.Equal(plain.Body.Bytes(), clientJS) {
		t.Fatalf("plain client.js: status=%d len=%d", plain.Code, plain.Body.Len())
	}
	if len(etag) < 3 || !strings.HasPrefix(etag, `"`) || !strings.HasSuffix(etag, `"`) {
		t.Fatalf("expected a quoted strong ETag, got %q", etag)
	}
	if ce := plain.Header().Get("Content-Encoding"); ce != "" {
		t.Fatalf("unexpected Content-Encoding %q without Accept-Encoding", ce)
	}
	if !varyHasAcceptEncoding(plain.Header()) {
		t.Fatalf("expected Vary: Accept-Encoding, got %q", plain.Header().Values("Vary"))
	}
	if cc := plain.Header().Get("Cache-Control"); cc != "no-cache" {
		t.Fatalf("Cache-Control = %q, want no-cache", cc)
	}
	if again := get(http.MethodGet, nil).Header().Get("ETag"); again != etag {
		t.Fatalf("ETag not stable: %q vs %q", etag, again)
	}

	for _, inm := range []string{etag, "W/" + etag, `"other", ` + etag, "*"} {
		rec := get(http.MethodGet, map[string]string{"If-None-Match": inm})
		if rec.Code != http.StatusNotModified || rec.Body.Len() != 0 {
			t.Fatalf("If-None-Match %q: status=%d len=%d, want 304 with empty body", inm, rec.Code, rec.Body.Len())
		}
		if rec.Header().Get("ETag") != etag {
			t.Fatalf("If-None-Match %q: 304 ETag = %q, want %q", inm, rec.Header().Get("ETag"), etag)
		}
	}
	for _, inm := range []string{`"other"`, `""`, strings.Trim(etag, `"`)} {
		if rec := get(http.MethodGet, map[string]string{"If-None-Match": inm}); rec.Code != http.StatusOK {
			t.Fatalf("If-None-Match %q: status=%d, want 200", inm, rec.Code)
		}
	}

	gz := get(http.MethodGet, map[string]string{"Accept-Encoding": "gzip"})
	gzTag := gz.Header().Get("ETag")
	if gz.Code != http.StatusOK || gz.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("gzip client.js: status=%d Content-Encoding=%q", gz.Code, gz.Header().Get("Content-Encoding"))
	}
	if gz.Body.Len() >= len(clientJS) {
		t.Fatalf("gzip body (%d bytes) not smaller than client.js (%d bytes)", gz.Body.Len(), len(clientJS))
	}
	if !bytes.Equal(gunzipTestBody(t, gz.Body.Bytes()), clientJS) {
		t.Fatalf("gunzipped client.js does not match the embedded file")
	}
	if !varyHasAcceptEncoding(gz.Header()) {
		t.Fatalf("expected Vary: Accept-Encoding on gzip response")
	}
	if gzTag == "" || gzTag == etag {
		t.Fatalf("gzip ETag %q must differ from identity ETag %q", gzTag, etag)
	}
	if rec := get(http.MethodGet, map[string]string{"Accept-Encoding": "gzip", "If-None-Match": gzTag}); rec.Code != http.StatusNotModified {
		t.Fatalf("gzip If-None-Match: status=%d, want 304", rec.Code)
	}

	head := get(http.MethodHead, map[string]string{"Accept-Encoding": "gzip"})
	if head.Code != http.StatusOK || head.Body.Len() != 0 || head.Header().Get("ETag") != gzTag {
		t.Fatalf("HEAD client.js: status=%d len=%d etag=%q", head.Code, head.Body.Len(), head.Header().Get("ETag"))
	}

	for ae, want := range map[string]bool{
		"gzip":                true,
		"GZIP":                true,
		"x-gzip":              true,
		"deflate, gzip;q=0.5": true,
		"br , gzip ; q=1.0":   true,
		"*":                   true,
		"gzip;q=0":            false,
		"gzip;q=0.000":        false,
		"gzip;q=0, *":         false,
		"*;q=0":               false,
		"identity":            false,
		"br, deflate":         false,
		"gzipfoo":             false,
		"gzip;q=abc":          false,
		"gzip;q=NaN, *":       false,
		"gzip;q=Inf, *":       false,
		"":                    false,
	} {
		rec := get(http.MethodGet, map[string]string{"Accept-Encoding": ae})
		got := rec.Header().Get("Content-Encoding") == "gzip"
		if got != want {
			t.Fatalf("Accept-Encoding %q: gzip=%v, want %v", ae, got, want)
		}
		if !varyHasAcceptEncoding(rec.Header()) {
			t.Fatalf("Accept-Encoding %q: missing Vary: Accept-Encoding", ae)
		}
	}

	appMW := New("TestMW", func(ctx *goxrt.Context) goxrt.Component {
		return &counterTestComp{ctx: ctx}
	})
	appMW.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Encoding", "br")
			next.ServeHTTP(w, r)
		})
	})
	mwReq := httptest.NewRequest(http.MethodGet, "/_gox/client.js", nil)
	mwReq.Header.Set("Accept-Encoding", "gzip, br")
	mwRec := httptest.NewRecorder()
	appMW.ServeHTTP(mwRec, mwReq)
	if mwRec.Code != http.StatusOK || mwRec.Header().Get("Content-Encoding") != "br" || mwRec.Header().Get("ETag") != etag || !bytes.Equal(mwRec.Body.Bytes(), clientJS) {
		t.Fatalf("pre-encoded client.js: status=%d ce=%q etag=%q len=%d", mwRec.Code, mwRec.Header().Get("Content-Encoding"), mwRec.Header().Get("ETag"), mwRec.Body.Len())
	}
}

func TestSSRGzipAndUnaffectedRoutes(t *testing.T) {
	app := New("Test", func(ctx *goxrt.Context) goxrt.Component {
		return &counterTestComp{ctx: ctx, count: 7, label: "Zip"}
	})
	app.StaticFS = fstest.MapFS{
		"robots.txt": &fstest.MapFile{Data: []byte("User-agent: *\n")},
	}

	plainRec := httptest.NewRecorder()
	app.ServeHTTP(plainRec, httptest.NewRequest(http.MethodGet, "/", nil))
	if plainRec.Header().Get("Content-Encoding") != "" || !strings.Contains(plainRec.Body.String(), "<span>Zip:7</span>") {
		t.Fatalf("plain SSR: Content-Encoding=%q body=%s", plainRec.Header().Get("Content-Encoding"), plainRec.Body.String())
	}
	if !varyHasAcceptEncoding(plainRec.Header()) {
		t.Fatalf("plain SSR: expected Vary: Accept-Encoding")
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Accept-Encoding", "gzip, deflate, br")
	gzRec := httptest.NewRecorder()
	app.ServeHTTP(gzRec, req)
	if gzRec.Code != http.StatusOK || gzRec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("gzip SSR: status=%d Content-Encoding=%q", gzRec.Code, gzRec.Header().Get("Content-Encoding"))
	}
	if !varyHasAcceptEncoding(gzRec.Header()) || gzRec.Header().Get("Content-Type") != "text/html; charset=utf-8" {
		t.Fatalf("gzip SSR headers: %v", gzRec.Header())
	}
	if got := string(gunzipTestBody(t, gzRec.Body.Bytes())); got != plainRec.Body.String() {
		t.Fatalf("gunzipped SSR differs from plain SSR:\n%s\n---\n%s", got, plainRec.Body.String())
	}

	// Tiny static files that gzip would not shrink are served uncompressed.
	staticReq := httptest.NewRequest(http.MethodGet, "/robots.txt", nil)
	staticReq.Header.Set("Accept-Encoding", "gzip")
	staticRec := httptest.NewRecorder()
	app.ServeHTTP(staticRec, staticReq)
	if staticRec.Code != http.StatusOK || staticRec.Header().Get("Content-Encoding") != "" || staticRec.Body.String() != "User-agent: *\n" {
		t.Fatalf("static file changed: status=%d Content-Encoding=%q body=%q", staticRec.Code, staticRec.Header().Get("Content-Encoding"), staticRec.Body.String())
	}

	// Real HTTP round trips: Go's transport asks for gzip and transparently decodes it.
	ts := httptest.NewServer(app)
	defer ts.Close()
	for _, p := range []string{"/", "/_gox/client.js"} {
		resp, err := http.Get(ts.URL + p)
		if err != nil {
			t.Fatalf("GET %s: %v", p, err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || !resp.Uncompressed {
			t.Fatalf("GET %s: status=%d uncompressed=%v", p, resp.StatusCode, resp.Uncompressed)
		}
		if p == "/" && !strings.Contains(string(body), "<span>Zip:7</span>") {
			t.Fatalf("GET / over HTTP: unexpected body %s", body)
		}
		if p == "/_gox/client.js" && !bytes.Equal(body, clientJS) {
			t.Fatalf("GET /_gox/client.js over HTTP: body mismatch")
		}
	}

	// WebSocket upgrade with Accept-Encoding: gzip still switches protocols uncompressed.
	conn, err := net.Dial("tcp", strings.TrimPrefix(ts.URL, "http://"))
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	fmt.Fprintf(conn, "GET /_gox/ws HTTP/1.1\r\nHost: %s\r\nAccept-Encoding: gzip\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Version: 13\r\n\r\n", strings.TrimPrefix(ts.URL, "http://"))
	br := bufio.NewReader(conn)
	status, _ := br.ReadString('\n')
	if !strings.Contains(status, "101") {
		t.Fatalf("WebSocket upgrade with Accept-Encoding: gzip: got %q", status)
	}
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			t.Fatalf("read header: %v", err)
		}
		if line == "\r\n" {
			break
		}
		if strings.HasPrefix(strings.ToLower(line), "content-encoding:") {
			t.Fatalf("WebSocket upgrade must not set Content-Encoding: %q", line)
		}
	}
	msg := readTestWSMessage(t, br)
	if msg.Type == "" {
		t.Fatalf("expected a readable WebSocket frame after upgrade, got %+v", msg)
	}
}

type morphInvariantTestComp struct{ ctx *goxrt.Context }

func (c *morphInvariantTestComp) Render(w io.Writer) error {
	_, err := fmt.Fprint(w, `<div>morph</div>`)
	return err
}

// TestMorphingEdgeCaseInvariants locks the client-script contracts that the DOM
// morphing edge cases (#6) rely on: keyed list morphing, focus/selection
// restoration for replaced controls, and <option selected> sync for bound
// selects whose selection is rendered on the options instead of the select.
func TestMorphingEdgeCaseInvariants(t *testing.T) {
	app := New("MorphInvTest", func(ctx *goxrt.Context) goxrt.Component {
		return &morphInvariantTestComp{ctx: ctx}
	})

	recJS := httptest.NewRecorder()
	app.ServeHTTP(recJS, httptest.NewRequest(http.MethodGet, "/_gox/client.js", nil))
	if recJS.Code != http.StatusOK {
		t.Fatalf("/_gox/client.js: status=%d", recJS.Code)
	}
	js := recJS.Body.String()
	for _, marker := range []string{
		"morphRoot",
		// keyed morphing: list inserts/removals/reorders reuse live nodes
		"data-gox-key",
		"morphKeyedChildren",
		"insertBefore",
		// a replaced focused control regains focus plus its caret/selection
		"restoreFocus",
		// select sync honours <option selected> on bound selects
		"expectedSelectValue",
		// patch nodes are parsed via <template> so SVG children keep their
		// SVG namespace and case-correct attributes (viewBox, ...)
		"SVG namespace",
	} {
		if !strings.Contains(js, marker) {
			t.Fatalf("expected %q in /_gox/client.js", marker)
		}
	}
}

type keyedReorderTestComp struct {
	ctx     *goxrt.Context
	flipped bool
}

func (c *keyedReorderTestComp) Render(w io.Writer) error {
	flipID := c.ctx.NextEventID()
	c.ctx.RegisterHandler(flipID, func(_ []any) { c.flipped = !c.flipped })
	first, second := `<li data-gox-key="a">first</li>`, `<li data-gox-key="b">second</li>`
	if c.flipped {
		first, second = second, first
	}
	_, err := fmt.Fprintf(w, `<ul><button data-gox-on-click=%q>flip</button>%s%s</ul>`, flipID, first, second)
	return err
}

// TestKeyedPatchReorderEmitsKeysInOrder verifies the server side of keyed
// morphing: patches must carry data-gox-key through untouched and in the new
// order, so the client can move the live DOM nodes instead of recreating them.
func TestKeyedPatchReorderEmitsKeysInOrder(t *testing.T) {
	app := New("KeyedReorderTest", func(ctx *goxrt.Context) goxrt.Component {
		return &keyedReorderTestComp{ctx: ctx}
	})

	ts := httptest.NewServer(app)
	defer ts.Close()
	conn, br := dialTestWS(t, ts.URL)
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))

	init := readTestWSMessage(t, br)
	if !strings.Contains(init.HTML, `data-gox-key="a"`) || !strings.Contains(init.HTML, `data-gox-key="b"`) {
		t.Fatalf("expected data-gox-key attributes in the initial patch: %s", init.HTML)
	}
	if strings.Index(init.HTML, `data-gox-key="a"`) > strings.Index(init.HTML, `data-gox-key="b"`) {
		t.Fatalf("expected a before b in the initial patch: %s", init.HTML)
	}

	sendTestWSMessage(t, conn, clientMessage{Type: "event", ID: "evt_1", Seq: 1})
	flipped := readTestWSMessage(t, br)
	if strings.Index(flipped.HTML, `data-gox-key="a"`) < strings.Index(flipped.HTML, `data-gox-key="b"`) {
		t.Fatalf("expected b before a in the reorder patch: %s", flipped.HTML)
	}
}

type staleEventListComp struct {
	ctx   *goxrt.Context
	items []string
}

func (c *staleEventListComp) Render(w io.Writer) error {
	if _, err := io.WriteString(w, "<ul>"); err != nil {
		return err
	}
	for i := range c.items {
		item := c.items[i]
		id := c.ctx.NextEventID()
		c.ctx.RegisterHandler(id, func(_ []any) {
			for j, v := range c.items {
				if v == item {
					c.items = append(c.items[:j], c.items[j+1:]...)
					break
				}
			}
		})
		if _, err := fmt.Fprintf(w, `<li data-gox-key=%q><button data-gox-on-click=%q>%s</button></li>`, item, id, item); err != nil {
			return err
		}
	}
	noopID := c.ctx.NextEventID()
	c.ctx.RegisterHandler(noopID, func(_ []any) {})
	_, err := fmt.Fprintf(w, `</ul><button data-gox-on-click=%q>noop</button>`, noopID)
	return err
}

// TestStaleEventIDIgnoredAndNoOpAcks verifies two protocol invariants:
//  1. Double-clicking an item (sending its render-1 evt_1 twice) only removes
//     that item once; the stale second evt_1 does not hit the next item and
//     still returns an ack so pending UI state clears.
//  2. A handler that leaves HTML unchanged still sends an ack message.
func TestStaleEventIDIgnoredAndNoOpAcks(t *testing.T) {
	app := New("StaleEventTest", func(ctx *goxrt.Context) goxrt.Component {
		return &staleEventListComp{ctx: ctx, items: []string{"A", "B", "C"}}
	})

	ts := httptest.NewServer(app)
	defer ts.Close()
	conn, br := dialTestWS(t, ts.URL)
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))

	init := readTestWSMessage(t, br)
	if !strings.Contains(init.HTML, `data-gox-on-click="evt_1">A`) {
		t.Fatalf("unexpected initial HTML: %s", init.HTML)
	}

	// Simulate rapid double-click on "A" before the first patch reaches the browser.
	sendTestWSMessage(t, conn, clientMessage{Type: "event", ID: "evt_1", Gen: init.Gen, Seq: 1})
	sendTestWSMessage(t, conn, clientMessage{Type: "event", ID: "evt_1", Gen: init.Gen, Seq: 2})

	first := readTestWSMessage(t, br)
	if first.Type != "patch" || first.Ack != 1 || strings.Contains(first.HTML, ">A<") || !strings.Contains(first.HTML, ">B<") {
		t.Fatalf("expected patch ack=1 removing only A, got %+v", first)
	}

	second := readTestWSMessage(t, br)
	if second.Type != "ack" || second.Ack != 2 {
		t.Fatalf("expected ack=2 for stale evt_1 without removing B, got %+v", second)
	}

	// B and C are left, so the noop button is evt_3. The page stays the same, so it sends only an ack.
	sendTestWSMessage(t, conn, clientMessage{Type: "event", ID: "evt_3", Gen: first.Gen, Seq: 3})
	noop := readTestWSMessage(t, br)
	if noop.Type != "ack" || noop.Ack != 3 {
		t.Fatalf("expected ack=3 for no-op handler, got %+v", noop)
	}
}

// TestAckRecordedAfterDispatchCompletes verifies that an event's seq is not
// acked before its Dispatch handler returns, even if another goroutine triggers
// MarkDirty while Dispatch is running.
func TestAckRecordedAfterDispatchCompletes(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})

	app := New("AckOrderTest", func(ctx *goxrt.Context) goxrt.Component {
		return &ackOrderComp{ctx: ctx, entered: entered, release: release}
	})

	ts := httptest.NewServer(app)
	defer ts.Close()
	conn, br := dialTestWS(t, ts.URL)
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))

	_ = readTestWSMessage(t, br) // initial patch

	sendTestWSMessage(t, conn, clientMessage{Type: "event", ID: "evt_1", Seq: 9})
	<-entered
	close(release)

	msg := readTestWSMessage(t, br)
	if msg.Type != "patch" || msg.Ack != 9 || !strings.Contains(msg.HTML, "done:true") {
		t.Fatalf("expected patch with ack=9 after Dispatch completed, got %+v", msg)
	}
}

type ackOrderComp struct {
	ctx     *goxrt.Context
	entered chan struct{}
	release chan struct{}
	done    bool
}

func (c *ackOrderComp) Render(w io.Writer) error {
	id := c.ctx.NextEventID()
	c.ctx.RegisterHandler(id, func(_ []any) {
		close(c.entered)
		<-c.release
		c.done = true
	})
	_, err := fmt.Fprintf(w, `<button data-gox-on-click=%q>done:%t</button>`, id, c.done)
	return err
}

func TestStaticETagCacheControlAndGzip(t *testing.T) {
	css := []byte(strings.Repeat(".card { color: #333; padding: 4px 8px; }\n", 64))
	png := bytes.Repeat([]byte{0x89, 'P', 'N', 'G', 0, 0, 0, 0}, 256)

	newApp := func() *App {
		return New("Test", func(ctx *goxrt.Context) goxrt.Component {
			return &counterTestComp{ctx: ctx}
		})
	}
	writeDir := func(t *testing.T) string {
		t.Helper()
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "css"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "css", "site.css"), css, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "logo.png"), png, 0o644); err != nil {
			t.Fatal(err)
		}
		return dir
	}

	cases := []struct {
		name  string
		setup func(t *testing.T, app *App)
	}{
		{"StaticFS", func(t *testing.T, app *App) {
			app.StaticFS = fstest.MapFS{
				"css/site.css": &fstest.MapFile{Data: css},
				"logo.png":     &fstest.MapFile{Data: png},
			}
		}},
		{"StaticDir", func(t *testing.T, app *App) {
			app.StaticDir = writeDir(t)
		}},
		{"StaticDirDevMode", func(t *testing.T, app *App) {
			app.StaticDir = writeDir(t)
			app.DevMode = true
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app := newApp()
			tc.setup(t, app)
			get := func(method, p string, hdr map[string]string) *httptest.ResponseRecorder {
				req := httptest.NewRequest(method, p, nil)
				for k, v := range hdr {
					req.Header.Set(k, v)
				}
				rec := httptest.NewRecorder()
				app.ServeHTTP(rec, req)
				return rec
			}

			plain := get(http.MethodGet, "/css/site.css", nil)
			etag := plain.Header().Get("ETag")
			if plain.Code != http.StatusOK || !bytes.Equal(plain.Body.Bytes(), css) {
				t.Fatalf("plain css: status=%d len=%d", plain.Code, plain.Body.Len())
			}
			if len(etag) < 3 || !strings.HasPrefix(etag, `"`) || !strings.HasSuffix(etag, `"`) {
				t.Fatalf("expected a quoted strong ETag, got %q", etag)
			}
			if ce := plain.Header().Get("Content-Encoding"); ce != "" {
				t.Fatalf("unexpected Content-Encoding %q without Accept-Encoding", ce)
			}
			if !strings.HasPrefix(plain.Header().Get("Content-Type"), "text/css") {
				t.Fatalf("Content-Type = %q, want text/css", plain.Header().Get("Content-Type"))
			}
			if cc := plain.Header().Get("Cache-Control"); cc != "no-cache" {
				t.Fatalf("Cache-Control = %q, want no-cache", cc)
			}
			if !varyHasAcceptEncoding(plain.Header()) {
				t.Fatalf("expected Vary: Accept-Encoding, got %q", plain.Header().Values("Vary"))
			}
			if again := get(http.MethodGet, "/css/site.css", nil).Header().Get("ETag"); again != etag {
				t.Fatalf("ETag not stable: %q vs %q", etag, again)
			}
			if rec := get(http.MethodGet, "/css/site.css", map[string]string{"If-None-Match": etag}); rec.Code != http.StatusNotModified || rec.Body.Len() != 0 {
				t.Fatalf("If-None-Match: status=%d len=%d, want 304 with empty body", rec.Code, rec.Body.Len())
			}
			if rec := get(http.MethodGet, "/css/site.css", map[string]string{"If-None-Match": `"other"`}); rec.Code != http.StatusOK {
				t.Fatalf("If-None-Match other: status=%d, want 200", rec.Code)
			}

			gz := get(http.MethodGet, "/css/site.css", map[string]string{"Accept-Encoding": "gzip"})
			gzTag := gz.Header().Get("ETag")
			if gz.Code != http.StatusOK || gz.Header().Get("Content-Encoding") != "gzip" {
				t.Fatalf("gzip css: status=%d Content-Encoding=%q", gz.Code, gz.Header().Get("Content-Encoding"))
			}
			if gz.Body.Len() >= len(css) || !bytes.Equal(gunzipTestBody(t, gz.Body.Bytes()), css) {
				t.Fatalf("gzip css body: len=%d (identity %d) or content mismatch", gz.Body.Len(), len(css))
			}
			if !strings.HasPrefix(gz.Header().Get("Content-Type"), "text/css") || !varyHasAcceptEncoding(gz.Header()) {
				t.Fatalf("gzip css headers: %v", gz.Header())
			}
			if gzTag == "" || gzTag == etag {
				t.Fatalf("gzip ETag %q must differ from identity ETag %q", gzTag, etag)
			}
			if rec := get(http.MethodGet, "/css/site.css", map[string]string{"Accept-Encoding": "gzip", "If-None-Match": gzTag}); rec.Code != http.StatusNotModified || rec.Body.Len() != 0 {
				t.Fatalf("gzip If-None-Match: status=%d len=%d, want 304", rec.Code, rec.Body.Len())
			}
			head := get(http.MethodHead, "/css/site.css", map[string]string{"Accept-Encoding": "gzip"})
			if head.Code != http.StatusOK || head.Body.Len() != 0 || head.Header().Get("ETag") != gzTag {
				t.Fatalf("HEAD css: status=%d len=%d etag=%q", head.Code, head.Body.Len(), head.Header().Get("ETag"))
			}

			// Range requests are never gzipped and still return the requested identity bytes.
			rng := get(http.MethodGet, "/css/site.css", map[string]string{"Accept-Encoding": "gzip", "Range": "bytes=0-9"})
			if rng.Code != http.StatusPartialContent || rng.Header().Get("Content-Encoding") != "" || !bytes.Equal(rng.Body.Bytes(), css[:10]) {
				t.Fatalf("Range css: status=%d ce=%q body=%q", rng.Code, rng.Header().Get("Content-Encoding"), rng.Body.String())
			}

			// Binary assets get an ETag but are never gzipped.
			bin := get(http.MethodGet, "/logo.png", map[string]string{"Accept-Encoding": "gzip"})
			binTag := bin.Header().Get("ETag")
			if bin.Code != http.StatusOK || bin.Header().Get("Content-Encoding") != "" || !bytes.Equal(bin.Body.Bytes(), png) {
				t.Fatalf("png: status=%d ce=%q len=%d", bin.Code, bin.Header().Get("Content-Encoding"), bin.Body.Len())
			}
			if binTag == "" || binTag == etag || bin.Header().Get("Cache-Control") != "no-cache" {
				t.Fatalf("png headers: etag=%q cache-control=%q", binTag, bin.Header().Get("Cache-Control"))
			}
			if rec := get(http.MethodGet, "/logo.png", map[string]string{"If-None-Match": binTag}); rec.Code != http.StatusNotModified {
				t.Fatalf("png If-None-Match: status=%d, want 304", rec.Code)
			}

			if app.StaticDir != "" {
				if plain.Header().Get("Last-Modified") == "" {
					t.Fatalf("expected Last-Modified for disk-served file")
				}
				// Rewriting a file on disk changes its ETag and gzip body.
				updated := append(append([]byte{}, css...), "body { margin: 0; }\n"...)
				full := filepath.Join(app.StaticDir, "css", "site.css")
				if err := os.WriteFile(full, updated, 0o644); err != nil {
					t.Fatal(err)
				}
				later := time.Now().Add(time.Hour)
				if err := os.Chtimes(full, later, later); err != nil {
					t.Fatal(err)
				}
				rec := get(http.MethodGet, "/css/site.css", map[string]string{"Accept-Encoding": "gzip", "If-None-Match": gzTag})
				if rec.Code != http.StatusOK || rec.Header().Get("ETag") == gzTag || !bytes.Equal(gunzipTestBody(t, rec.Body.Bytes()), updated) {
					t.Fatalf("updated css: status=%d etag=%q (old %q)", rec.Code, rec.Header().Get("ETag"), gzTag)
				}
			}
		})
	}

	// A Cache-Control chosen by middleware is left alone.
	app := newApp()
	app.StaticFS = fstest.MapFS{"css/site.css": &fstest.MapFile{Data: css}}
	app.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "public, max-age=60")
			next.ServeHTTP(w, r)
		})
	})
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/css/site.css", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "public, max-age=60" || rec.Header().Get("ETag") == "" {
		t.Fatalf("middleware Cache-Control: status=%d cc=%q etag=%q", rec.Code, rec.Header().Get("Cache-Control"), rec.Header().Get("ETag"))
	}
}

// countingFS wraps an fs.FS and counts opens and bytes read through it.
type countingFS struct {
	fsys  fs.FS
	opens atomic.Int64
	read  atomic.Int64
}

func (c *countingFS) Open(name string) (fs.File, error) {
	f, err := c.fsys.Open(name)
	if err != nil {
		return nil, err
	}
	c.opens.Add(1)
	return &countingFile{File: f, c: c}, nil
}

func (c *countingFS) Stat(name string) (fs.FileInfo, error) { return fs.Stat(c.fsys, name) }

type countingFile struct {
	fs.File
	c *countingFS
}

func (f *countingFile) Read(p []byte) (int, error) {
	n, err := f.File.Read(p)
	f.c.read.Add(int64(n))
	return n, err
}

func (f *countingFile) Seek(offset int64, whence int) (int64, error) {
	return f.File.(io.Seeker).Seek(offset, whence)
}

func TestStaticLargeFilesNotReadUpFront(t *testing.T) {
	mtime := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	big := bytes.Repeat([]byte{0, 1, 2, 3, 4, 5, 6, 7}, (maxStaticHashSize+4096)/8)
	cfs := &countingFS{fsys: fstest.MapFS{
		"video.bin":     &fstest.MapFile{Data: big, ModTime: mtime},
		"bundle.js":     &fstest.MapFile{Data: big, ModTime: mtime},
		"embedded.bin":  &fstest.MapFile{Data: big},
		"small-mod.png": &fstest.MapFile{Data: big[:1024], ModTime: mtime},
	}}
	app := New("Test", func(ctx *goxrt.Context) goxrt.Component {
		return &counterTestComp{ctx: ctx}
	})
	app.StaticFS = cfs
	get := func(p string, hdr map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, p, nil)
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		return rec
	}
	const limit = 64 << 10 // far below the file sizes

	for _, p := range []string{"/video.bin", "/bundle.js", "/embedded.bin"} {
		cfs.read.Store(0)
		rec := get(p, map[string]string{"Range": "bytes=0-9", "Accept-Encoding": "gzip"})
		if rec.Code != http.StatusPartialContent || !bytes.Equal(rec.Body.Bytes(), big[:10]) || rec.Header().Get("Content-Encoding") != "" {
			t.Fatalf("%s Range: status=%d ce=%q body=%v", p, rec.Code, rec.Header().Get("Content-Encoding"), rec.Body.Bytes())
		}
		if n := cfs.read.Load(); n > limit {
			t.Fatalf("%s: first Range request read %d bytes, want <= %d", p, n, limit)
		}
		if rec.Header().Get("Cache-Control") != "no-cache" {
			t.Fatalf("%s: Cache-Control = %q", p, rec.Header().Get("Cache-Control"))
		}
		etag := rec.Header().Get("ETag")
		if p == "/embedded.bin" {
			// No modification time and too large to hash: served as before, without an ETag.
			if etag != "" {
				t.Fatalf("%s: unexpected ETag %q", p, etag)
			}
			continue
		}
		if !strings.HasPrefix(etag, `W/"`) {
			t.Fatalf("%s: ETag = %q, want weak size/mtime ETag", p, etag)
		}
		cfs.read.Store(0)
		if rec := get(p, map[string]string{"If-None-Match": etag}); rec.Code != http.StatusNotModified || rec.Body.Len() != 0 {
			t.Fatalf("%s If-None-Match: status=%d len=%d, want 304", p, rec.Code, rec.Body.Len())
		}
		if n := cfs.read.Load(); n > limit {
			t.Fatalf("%s: revalidation read %d bytes", p, n)
		}
	}

	// Small binaries with a modification time are not read up front either.
	cfs.read.Store(0)
	rec := get("/small-mod.png", map[string]string{"Range": "bytes=0-9"})
	if rec.Code != http.StatusPartialContent || !strings.HasPrefix(rec.Header().Get("ETag"), `W/"`) || cfs.read.Load() > 1024 {
		t.Fatalf("small png: status=%d etag=%q read=%d", rec.Code, rec.Header().Get("ETag"), cfs.read.Load())
	}
	if cnt := countCacheEntries(app); cnt != 0 {
		t.Fatalf("expected no cached assets for files not read up front, got %d", cnt)
	}
}

func countCacheEntries(app *App) int {
	n := 0
	app.staticCache.Range(func(any, any) bool { n++; return true })
	return n
}

func TestStaticConcurrentFirstRequestsBuildOnce(t *testing.T) {
	css := []byte(strings.Repeat(".card { color: #333; padding: 4px 8px; }\n", 16384))
	cfs := &countingFS{fsys: fstest.MapFS{"site.css": &fstest.MapFile{Data: css}}}
	app := New("Test", func(ctx *goxrt.Context) goxrt.Component {
		return &counterTestComp{ctx: ctx}
	})
	app.StaticFS = cfs

	const n = 16
	var wg sync.WaitGroup
	start := make(chan struct{})
	tags := make([]string, n)
	codes := make([]string, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			req := httptest.NewRequest(http.MethodGet, "/site.css", nil)
			req.Header.Set("Accept-Encoding", "gzip")
			rec := httptest.NewRecorder()
			app.ServeHTTP(rec, req)
			tags[i] = rec.Header().Get("ETag")
			codes[i] = fmt.Sprintf("%d/%s", rec.Code, rec.Header().Get("Content-Encoding"))
		}(i)
	}
	close(start)
	wg.Wait()
	for i := range tags {
		if codes[i] != "200/gzip" || tags[i] != tags[0] || tags[0] == "" {
			t.Fatalf("request %d: %s etag=%q (first %q)", i, codes[i], tags[i], tags[0])
		}
	}
	// The gzip responses are served from memory, so the only open is the shared build.
	if got := cfs.opens.Load(); got != 1 {
		t.Fatalf("file opened %d times for %d concurrent first requests, want 1", got, n)
	}
	if got := cfs.read.Load(); got != int64(len(css)) {
		t.Fatalf("read %d bytes, want %d (one build)", got, len(css))
	}
}

func TestStaticMiddlewareETagAndContentTypeKept(t *testing.T) {
	css := []byte(strings.Repeat(".card { color: #333; padding: 4px 8px; }\n", 64))
	newApp := func(set map[string]string) *App {
		app := New("Test", func(ctx *goxrt.Context) goxrt.Component {
			return &counterTestComp{ctx: ctx}
		})
		app.StaticFS = fstest.MapFS{"site.css": &fstest.MapFile{Data: css}}
		app.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				for k, v := range set {
					w.Header().Set(k, v)
				}
				next.ServeHTTP(w, r)
			})
		})
		return app
	}
	get := func(app *App, hdr map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/site.css", nil)
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		return rec
	}

	// A middleware ETag is kept, describes the identity body and still revalidates.
	t.Run("ETag", func(t *testing.T) {
		app := newApp(map[string]string{"ETag": `"mw-1"`})
		rec := get(app, map[string]string{"Accept-Encoding": "gzip"})
		if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"mw-1"` || rec.Header().Get("Content-Encoding") != "" || !bytes.Equal(rec.Body.Bytes(), css) {
			t.Fatalf("middleware ETag: status=%d etag=%q ce=%q", rec.Code, rec.Header().Get("ETag"), rec.Header().Get("Content-Encoding"))
		}
		if rec := get(app, map[string]string{"If-None-Match": `"mw-1"`}); rec.Code != http.StatusNotModified {
			t.Fatalf("middleware ETag If-None-Match: status=%d, want 304", rec.Code)
		}
	})

	// A middleware Content-Type is kept on the gzip path.
	t.Run("ContentType", func(t *testing.T) {
		app := newApp(map[string]string{"Content-Type": "text/css"})
		rec := get(app, map[string]string{"Accept-Encoding": "gzip"})
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Encoding") != "gzip" || rec.Header().Get("Content-Type") != "text/css" {
			t.Fatalf("middleware Content-Type: status=%d ce=%q ctype=%q", rec.Code, rec.Header().Get("Content-Encoding"), rec.Header().Get("Content-Type"))
		}
		if !bytes.Equal(gunzipTestBody(t, rec.Body.Bytes()), css) {
			t.Fatalf("middleware Content-Type: gzip body mismatch")
		}
	})
}

type rapidClickCounterComp struct {
	ctx   *goxrt.Context
	count int
}

func (c *rapidClickCounterComp) Render(w io.Writer) error {
	id := c.ctx.NextEventID()
	c.ctx.RegisterHandler(id, func(_ []any) { c.count++ })
	_, err := fmt.Fprintf(w, `<button data-gox-on-click=%q>Add one</button><span>count:%d</span>`, id, c.count)
	return err
}

// TestRapidClicksAcrossGenerationsPreserveAllClicks verifies Issue #140:
// sending 10 rapid clicks with the initial generation before patches reach
// the browser must execute all 10 clicks instead of dropping clicks 2..10.
func TestRapidClicksAcrossGenerationsPreserveAllClicks(t *testing.T) {
	app := New("RapidClickTest", func(ctx *goxrt.Context) goxrt.Component {
		return &rapidClickCounterComp{ctx: ctx}
	})

	ts := httptest.NewServer(app)
	defer ts.Close()
	conn, br := dialTestWS(t, ts.URL)
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))

	init := readTestWSMessage(t, br)
	if !strings.Contains(init.HTML, "count:0") {
		t.Fatalf("unexpected initial HTML: %s", init.HTML)
	}

	const clicks = 10
	for i := 1; i <= clicks; i++ {
		sendTestWSMessage(t, conn, clientMessage{
			Type: "event",
			ID:   "evt_1",
			Gen:  init.Gen,
			Seq:  uint64(i),
		})
	}

	var last serverMessage
	for last.Ack < clicks {
		last = readTestWSMessage(t, br)
	}
	if !strings.Contains(last.HTML, fmt.Sprintf("count:%d", clicks)) {
		t.Fatalf("expected count:%d after %d rapid clicks, got %+v", clicks, clicks, last)
	}
}

// TestSSRMountSkipsRedundantInitialPatch verifies Issue #142:
//  1. When the browser connects with the matching data-gox-ssr digest, the
//     server sends a compact "mount" frame (no HTML) instead of re-sending
//     the full SSR page over WebSocket.
//  2. The first interactive click after "mount" sends a full-baseline patch
//     (Keep == nil) so partial patches work cleanly on all subsequent clicks.
//  3. A mismatched ssr digest falls back to sending the full initial patch.
func TestSSRMountSkipsRedundantInitialPatch(t *testing.T) {
	app := New("SSRMountTest", func(ctx *goxrt.Context) goxrt.Component {
		return &rapidClickCounterComp{ctx: ctx}
	})

	ts := httptest.NewServer(app)
	defer ts.Close()

	res, err := http.Get(ts.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	ssrBytes, _ := io.ReadAll(res.Body)
	res.Body.Close()
	ssrHTML := string(ssrBytes)
	const marker = `<meta name="gox-ssr" content="`
	idx := strings.Index(ssrHTML, marker)
	if idx < 0 {
		t.Fatalf("expected %s in SSR HTML:\n%s", marker, ssrHTML)
	}
	rest := ssrHTML[idx+len(marker):]
	end := strings.IndexByte(rest, '"')
	if end <= 0 {
		t.Fatalf("invalid data-gox-ssr attribute in SSR HTML")
	}
	digest := rest[:end]

	// 1. Matching SSR digest skips initial HTML transfer.
	conn, br := dialTestWSPath(t, ts.URL, "/_gox/ws?partial=1&ssr="+digest)
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))

	mountMsg := readTestWSMessage(t, br)
	if mountMsg.Type != "mount" || mountMsg.Gen != 1 || mountMsg.HTML != "" {
		t.Fatalf("expected compact mount frame without HTML, got %+v", mountMsg)
	}

	// First click establishes full baseline (Keep == nil).
	sendTestWSMessage(t, conn, clientMessage{Type: "event", ID: "evt_1", Gen: mountMsg.Gen, Seq: 1})
	p1 := readTestWSMessage(t, br)
	if p1.Type != "patch" || p1.Keep != nil || !strings.Contains(p1.HTML, "count:1") {
		t.Fatalf("expected full baseline patch after mount, got %+v", p1)
	}

	// Second click uses partial diffing (Keep != nil).
	sendTestWSMessage(t, conn, clientMessage{Type: "event", ID: "evt_1", Gen: p1.Gen, Seq: 2})
	p2 := readTestWSMessage(t, br)
	if p2.Type != "patch" || p2.Keep == nil || p2.HTML != "2" {
		t.Fatalf("expected partial patch on second click, got %+v", p2)
	}

	// 2. Mismatched SSR digest falls back to full initial patch.
	conn2, br2 := dialTestWSPath(t, ts.URL, "/_gox/ws?partial=1&ssr=mismatch")
	defer conn2.Close()
	_ = conn2.SetReadDeadline(time.Now().Add(5 * time.Second))

	fallback := readTestWSMessage(t, br2)
	if fallback.Type != "patch" || !strings.Contains(fallback.HTML, "count:0") {
		t.Fatalf("expected full initial patch on SSR mismatch, got %+v", fallback)
	}
}

func TestApplyHeadReconcilesWithoutClearingExistingStylesheets(t *testing.T) {
	app := New("HeadReconcileTest", func(ctx *goxrt.Context) goxrt.Component {
		return &rapidClickCounterComp{ctx: ctx}
	})

	recJS := httptest.NewRecorder()
	app.ServeHTTP(recJS, httptest.NewRequest(http.MethodGet, "/_gox/client.js", nil))
	if recJS.Code != http.StatusOK {
		t.Fatalf("unexpected /_gox/client.js status: %d", recJS.Code)
	}
	js := recJS.Body.String()

	if strings.Contains(js, "function clearManagedHead()") {
		t.Fatalf("client.js should reconcile managed head tags instead of calling clearManagedHead()")
	}
	for _, marker := range []string{
		"function applyHead(html)",
		"next.outerHTML",
		"byHTML.get(el.outerHTML)",
		"if (!entry.keep)",
	} {
		if !strings.Contains(js, marker) {
			t.Fatalf("expected %q in /_gox/client.js", marker)
		}
	}
}

func TestHandleEventSkipsStaleBindsAfterCoalescedBind(t *testing.T) {
	app := New("StaleBindTest", func(ctx *goxrt.Context) goxrt.Component {
		return &rapidClickCounterComp{ctx: ctx}
	})
	rtCtx := goxrt.NewContext()
	currentVal := "new"
	rtCtx.RegisterBinder("bind_1", func(v string) {
		currentVal = v
	})

	sess := &wsSession{
		app:              app,
		ws:               &wsConn{conn: &discardConn{}},
		rtCtx:            rtCtx,
		workerAppliedSeq: 10,
		gen:              1,
	}

	// Older event (seq 9) must not overwrite newer coalesced bind (seq 10).
	sess.handleEvent(clientMessage{
		Type:  "event",
		ID:    "evt_missing",
		Gen:   1,
		Seq:   9,
		Binds: map[string]string{"bind_1": "stale"},
	})
	if currentVal != "new" {
		t.Fatalf("stale event seq 9 overwrote bound value: got %q, want %q", currentVal, "new")
	}

	// Newer event (seq 11) updates the bound value.
	sess.handleEvent(clientMessage{
		Type:  "event",
		ID:    "evt_missing",
		Gen:   1,
		Seq:   11,
		Binds: map[string]string{"bind_1": "fresh"},
	})
	if currentVal != "fresh" {
		t.Fatalf("newer event seq 11 did not update bound value: got %q, want %q", currentVal, "fresh")
	}
}

func TestClientJSBatchesRouteFocusAndSkipsDuplicateHead(t *testing.T) {
	app := New("BatchTest", func(ctx *goxrt.Context) goxrt.Component {
		return &rapidClickCounterComp{ctx: ctx}
	})

	recJS := httptest.NewRecorder()
	app.ServeHTTP(recJS, httptest.NewRequest(http.MethodGet, "/_gox/client.js", nil))
	if recJS.Code != http.StatusOK {
		t.Fatalf("unexpected /_gox/client.js status: %d", recJS.Code)
	}
	js := recJS.Body.String()
	for _, marker := range []string{
		"if (html === lastAppliedHead) return;",
		"requestAnimationFrame(finish)",
		"target.focus({ preventScroll: true })",
		"if (styleEl.textContent !== msg.css)",
	} {
		if !strings.Contains(js, marker) {
			t.Fatalf("expected %q in /_gox/client.js", marker)
		}
	}
}

func TestClientJSPreservesUnsentCheckedState(t *testing.T) {
	app := New("CheckedTest", func(ctx *goxrt.Context) goxrt.Component {
		return &rapidClickCounterComp{ctx: ctx}
	})

	recJS := httptest.NewRecorder()
	app.ServeHTTP(recJS, httptest.NewRequest(http.MethodGet, "/_gox/client.js", nil))
	if recJS.Code != http.StatusOK {
		t.Fatalf("unexpected /_gox/client.js status: %d", recJS.Code)
	}
	js := recJS.Body.String()
	for _, marker := range []string{
		"const isCheckedControl =",
		"cur.__goxServerChecked !== undefined",
		"cur.__goxServerChecked = nextChecked;",
	} {
		if !strings.Contains(js, marker) {
			t.Fatalf("expected %q in /_gox/client.js", marker)
		}
	}
}

func TestNewFromConfig(t *testing.T) {
	tree := goxrouter.NewTree()
	fsys := fstest.MapFS{"hello.txt": {Data: []byte("ok")}}
	cfg := Manifest{
		Lang:          "fr",
		Title:         "MyApp",
		TitleTemplate: "%s | MyApp",
		Static:        "./public",
		Transitions:   "fade",
		HeadHTML:      `<meta name="theme-color" content="#000" />`,
	}

	app := NewFromConfig(cfg, tree, fsys)
	if app.Lang != "fr" || app.Title != "MyApp" || app.TitleTemplate != "%s | MyApp" || app.Transitions != "fade" || app.HeadHTML != cfg.HeadHTML || app.StaticFS == nil {
		t.Fatalf("unexpected App fields from NewFromConfig: %+v", app)
	}

	appDir := NewFromConfig(cfg, tree)
	if appDir.StaticDir != "./public" {
		t.Fatalf("expected StaticDir=./public when no staticFS is provided, got %q", appDir.StaticDir)
	}
}
