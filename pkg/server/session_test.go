package server

import (
	"bufio"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/newoxanamerym/GoVex/pkg/flow"
	goxrt "github.com/newoxanamerym/GoVex/pkg/runtime"
)

// panicTestComp registers its handlers under fixed IDs so a test can send events
// without reading them out of the HTML.
type panicTestComp struct {
	ctx         *goxrt.Context
	count       int
	renderFails bool
}

func (c *panicTestComp) Render(w io.Writer) error {
	c.ctx.RegisterHandler("inc", func([]any) { c.count++ })
	c.ctx.RegisterHandler("boom", func([]any) {
		c.count += 10
		panic("handler failed")
	})
	c.ctx.RegisterHandler("update", func([]any) {
		c.ctx.Update(func() { panic("update failed") })
		c.ctx.Update(func() { c.count += 100 })
	})
	c.ctx.RegisterHandler("breakRender", func([]any) { c.renderFails = true })
	c.ctx.RegisterBinder("field", func(string) { panic("binder failed") })
	if c.renderFails {
		c.renderFails = false
		panic("render failed")
	}
	_, err := fmt.Fprintf(w, "<p>count:%d</p>", c.count)
	return err
}

// readTestWSAck reads frames until the one acknowledging seq, returning it and the
// error frames seen on the way.
func readTestWSAck(t *testing.T, br *bufio.Reader, seq uint64) (serverMessage, []serverMessage) {
	t.Helper()
	var errs []serverMessage
	for {
		msg := readTestWSMessage(t, br)
		if msg.Type == "error" {
			errs = append(errs, msg)
			continue
		}
		if msg.Ack != seq {
			t.Fatalf("got ack %d, want %d (message %+v)", msg.Ack, seq, msg)
		}
		return msg, errs
	}
}

func TestPanicStaysInsideTheSession(t *testing.T) {
	app := New("Test", func(ctx *goxrt.Context) goxrt.Component { return &panicTestComp{ctx: ctx} })
	ts := httptest.NewServer(app)
	defer ts.Close()

	conn, br := dialTestWS(t, ts.URL)
	defer conn.Close()
	other, otherBr := dialTestWS(t, ts.URL)
	defer other.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	_ = other.SetReadDeadline(time.Now().Add(5 * time.Second))
	readTestWSMessage(t, br)
	readTestWSMessage(t, otherBr)

	// Every step is acknowledged, whatever fails inside it, and every panic first
	// sends an error frame to this tab.
	steps := []struct {
		name, kind, id, html string
		panics               bool
	}{
		{"handler", "event", "boom", "count:10", true},
		{"next click", "event", "inc", "count:11", false},
		{"binder", "bind", "", "", true},
		{"render", "event", "breakRender", "", true},
		{"click after a failed render", "event", "inc", "count:12", false},
	}
	for i, step := range steps {
		seq := uint64(i + 1)
		msg := clientMessage{Type: step.kind, ID: step.id, Seq: seq}
		if step.kind == "bind" {
			msg.Binds = map[string]string{"field": "x"}
		}
		sendTestWSMessage(t, conn, msg)
		got, errs := readTestWSAck(t, br, seq)
		if step.panics && len(errs) == 0 {
			t.Fatalf("%s: expected an error frame before the ack", step.name)
		}
		if !step.panics && len(errs) != 0 {
			t.Fatalf("%s: unexpected error frames %+v", step.name, errs)
		}
		if !strings.Contains(got.HTML, step.html) {
			t.Fatalf("%s: got %q, want it to contain %q", step.name, got.HTML, step.html)
		}
	}

	// An Update that fails does not take the ones queued after it with it.
	sendTestWSMessage(t, conn, clientMessage{Type: "event", ID: "update", Seq: 6})
	for html := ""; !strings.Contains(html, "count:112"); {
		html = readTestWSMessage(t, br).HTML
	}

	sendTestWSMessage(t, other, clientMessage{Type: "event", ID: "inc", Seq: 1})
	if got := readTestWSMessage(t, otherBr); !strings.Contains(got.HTML, "count:1<") {
		t.Fatalf("the other session stopped working: %q", got.HTML)
	}
}

// A recovered panic is reported to the tab that caused it while the session keeps
// its state. Production frames must not leak the panic or the stack.
func TestPanicEmitsErrorFrameAndKeepsSession(t *testing.T) {
	app := New("Test", func(ctx *goxrt.Context) goxrt.Component { return &panicTestComp{ctx: ctx} })
	app.DevMode = false
	ts := httptest.NewServer(app)
	defer ts.Close()

	conn, br := dialTestWS(t, ts.URL)
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	readTestWSMessage(t, br) // initial patch

	sendTestWSMessage(t, conn, clientMessage{Type: "event", ID: "boom", Seq: 1})
	errMsg := readTestWSMessage(t, br)
	if errMsg.Type != "error" || errMsg.Message == "" {
		t.Fatalf("expected a non-empty error frame, got %+v", errMsg)
	}
	if strings.Contains(errMsg.Message, "handler failed") || strings.Contains(errMsg.Message, "panic") {
		t.Fatalf("production error frame leaked the panic: %q", errMsg.Message)
	}

	patch, errs := readTestWSAck(t, br, 1)
	if len(errs) != 0 {
		t.Fatalf("unexpected extra error frames: %+v", errs)
	}
	if !strings.Contains(patch.HTML, "count:10") {
		t.Fatalf("state changed before the panic was lost: %q", patch.HTML)
	}

	sendTestWSMessage(t, conn, clientMessage{Type: "event", ID: "inc", Seq: 2})
	next, errs := readTestWSAck(t, br, 2)
	if len(errs) != 0 {
		t.Fatalf("unexpected error frames after recovery: %+v", errs)
	}
	if !strings.Contains(next.HTML, "count:11") {
		t.Fatalf("session stopped working after the panic: %q", next.HTML)
	}
}

func TestPanicErrorFrameNamesPanicInDevMode(t *testing.T) {
	app := New("Test", func(ctx *goxrt.Context) goxrt.Component { return &panicTestComp{ctx: ctx} })
	app.DevMode = true
	ts := httptest.NewServer(app)
	defer ts.Close()

	conn, br := dialTestWS(t, ts.URL)
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	readTestWSMessage(t, br)

	sendTestWSMessage(t, conn, clientMessage{Type: "event", ID: "boom", Seq: 1})
	errMsg := readTestWSMessage(t, br)
	if errMsg.Type != "error" || !strings.Contains(errMsg.Message, "handler failed") {
		t.Fatalf("dev mode should name the panic, got %+v", errMsg)
	}
	readTestWSAck(t, br, 1)
}

func TestClientDispatchesGoxErrorEvent(t *testing.T) {
	app := New("Test", func(*goxrt.Context) goxrt.Component { return &panicTestComp{} })
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/_gox/client.js", nil))
	js := rec.Body.String()
	for _, marker := range []string{`msg.type === "error"`, `"gox:error"`, `data-gox-error`} {
		if !strings.Contains(js, marker) {
			t.Fatalf("expected %q in /_gox/client.js", marker)
		}
	}
}

func TestPanicWhileMountingReleasesTheSession(t *testing.T) {
	app := New("Test", func(*goxrt.Context) goxrt.Component { panic("mount failed") })
	ts := httptest.NewServer(app)
	defer ts.Close()

	conn, _ := dialTestWS(t, ts.URL)
	defer conn.Close()
	waitWSClosed(t, app, 5*time.Second)
}

type sharedTestComp struct {
	ctx     *goxrt.Context
	private int
	shared  *flow.Handle[int]
}

func (c *sharedTestComp) Render(w io.Writer) error {
	c.shared.Sync()
	c.ctx.RegisterHandler("private", func([]any) {
		c.private++
		time.Sleep(100 * time.Microsecond)
		c.private++
	})
	c.ctx.RegisterHandler("shared", func([]any) {
		c.shared.Ctrl.Mutate(func(n *int) { *n++ })
	})
	_, err := fmt.Fprintf(w, "<p>%d %d.</p>", c.private, c.shared.Data)
	return err
}

// One tab changes its own state while another writes a shared flow both of them
// show. Under go test -race this fails if the write renders the first tab from the
// second tab's goroutine.
func TestSharedFlowWriteDoesNotRaceWithHandlers(t *testing.T) {
	shared := flow.DefineShared("session-race", 0)
	app := New("Test", func(ctx *goxrt.Context) goxrt.Component {
		return &sharedTestComp{ctx: ctx, shared: shared.Use(ctx)}
	})
	ts := httptest.NewServer(app)
	defer ts.Close()

	const events = 30 // Fewer than wsEventQueueSize, so none are dropped.
	var wg sync.WaitGroup
	for _, id := range []string{"private", "shared"} {
		conn, br := dialTestWS(t, ts.URL)
		defer conn.Close()
		_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
		readTestWSMessage(t, br)

		want := fmt.Sprintf("<p>0 %d.</p>", events)
		if id == "private" {
			want = fmt.Sprintf("<p>%d %d.</p>", 2*events, events)
		}
		for i := 1; i <= events; i++ {
			sendTestWSMessage(t, conn, clientMessage{Type: "event", ID: id, Seq: uint64(i)})
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			for readTestWSMessage(t, br).HTML != want {
			}
		}()
	}
	wg.Wait()
}

type blockingRenderComp struct {
	shared  *flow.Handle[int]
	blocked chan struct{}
	release chan struct{}
}

func (c *blockingRenderComp) Render(io.Writer) error {
	c.shared.Sync()
	if c.shared.Data == 1 {
		c.blocked <- struct{}{}
		<-c.release
	}
	return nil
}

// A tab that is slow to render, or to receive, must not hold up whoever writes the
// shared flow.
func TestSharedFlowWriteDoesNotWaitForOtherTabs(t *testing.T) {
	shared := flow.DefineShared("session-slow-tab", 0)
	comp := &blockingRenderComp{blocked: make(chan struct{}, 1), release: make(chan struct{})}
	app := New("Test", func(ctx *goxrt.Context) goxrt.Component {
		comp.shared = shared.Use(ctx)
		return comp
	})
	ts := httptest.NewServer(app)
	defer ts.Close()
	conn, br := dialTestWS(t, ts.URL)
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	readTestWSMessage(t, br)

	wrote := make(chan struct{})
	go func() {
		shared.Use(goxrt.NewContext()).Ctrl.Set(1)
		close(wrote)
	}()
	<-comp.blocked
	select {
	case <-wrote:
	case <-time.After(2 * time.Second):
		t.Error("the write waited for another tab to render")
	}
	close(comp.release)
}

// An event that changes no HTML is answered with an ack alone, so the client has to put
// back a field that the handler cleared.
func TestClientRestoresFieldsAfterAck(t *testing.T) {
	js := string(clientJS)
	start := strings.Index(js, `msg.type === "ack"`)
	end := strings.Index(js, `msg.type === "mount"`)
	if start < 0 || end < start || !strings.Contains(js[start:end], `syncFields("[data-gox-bind]")`) {
		t.Error("client.js does not restore bound fields when an event is acknowledged")
	}
}
