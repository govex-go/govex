package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	goxrt "github.com/newoxanamerym/GoVex/pkg/runtime"
)

type emitTestComp struct {
	ctx *goxrt.Context
}

func (c *emitTestComp) Render(w io.Writer) error {
	_, err := io.WriteString(w, `<div>static</div>`)
	return err
}

func TestCtxEmitDeliveredOverWSAndClientJS(t *testing.T) {
	ctxCh := make(chan *goxrt.Context, 1)
	app := New("emit-test", func(ctx *goxrt.Context) goxrt.Component {
		select {
		case ctxCh <- ctx:
		default:
		}
		return &emitTestComp{ctx: ctx}
	})

	recJS := httptest.NewRecorder()
	app.ServeHTTP(recJS, httptest.NewRequest(http.MethodGet, "/_gox/client.js", nil))
	if !strings.Contains(recJS.Body.String(), `CustomEvent("gox:" + ev.name, { detail: ev.payload })`) {
		t.Fatalf("expected CustomEvent dispatch helper in /_gox/client.js")
	}

	srv := httptest.NewServer(app)
	defer srv.Close()

	conn, br := dialTestWS(t, srv.URL)
	defer conn.Close()

	mountedCtx := <-ctxCh
	// Drain initial mount/patch.
	_ = readTestWSMessage(t, br)

	// Emit a server-to-browser event without changing the rendered HTML.
	if !mountedCtx.Update(func() {
		mountedCtx.Emit("toast", map[string]any{"msg": "Saved!"})
	}) {
		t.Fatal("expected Update to succeed on live WS session")
	}

	msg := readTestWSMessage(t, br)
	if msg.Type != "patch" || len(msg.Events) != 1 || msg.Events[0].Name != "toast" {
		t.Fatalf("expected patch with toast event, got %+v", msg)
	}
	payload, ok := msg.Events[0].Payload.(map[string]any)
	if !ok || payload["msg"] != "Saved!" {
		t.Fatalf("unexpected event payload: %#v", msg.Events[0].Payload)
	}
}
