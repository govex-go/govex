package server

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	goxrt "github.com/newoxanamerym/GoVex/pkg/runtime"
)

// benchListComp renders a list of rows; tick changes on every render so each
// WebSocket render produces a new patch instead of being deduplicated.
type benchListComp struct {
	rows int
	tick int
}

func (c *benchListComp) Render(w io.Writer) error {
	c.tick++
	if _, err := fmt.Fprintf(w, `<main><h1>Render %d</h1><ul>`, c.tick); err != nil {
		return err
	}
	for i := 0; i < c.rows; i++ {
		if _, err := fmt.Fprintf(w, `<li class="row" data-id="%d"><span>Item %d</span><button data-gox-on-click="select">Select</button></li>`, i, i); err != nil {
			return err
		}
	}
	_, err := io.WriteString(w, `</ul></main>`)
	return err
}

// benchRenderSizes covers a small page, a typical page and a page larger than
// the pooled-buffer cap.
var benchRenderSizes = []struct {
	name string
	rows int
	head string
}{
	{name: "rows_10", rows: 10},
	{name: "rows_10_head", rows: 10, head: `<meta name="description" content="Home">
<meta property="og:title" content="Example">
<link rel="icon" href="/favicon.svg">
<link rel="canonical" href="https://example.com/">`},
	{name: "rows_100", rows: 100},
	{name: "rows_1000", rows: 1000},
}

// discardResponseWriter keeps the SSR benchmark focused on rendering rather
// than on a recorder growing its own body buffer.
type discardResponseWriter struct {
	header http.Header
	status int
	n      int
}

func (w *discardResponseWriter) Header() http.Header { return w.header }

func (w *discardResponseWriter) WriteHeader(code int) { w.status = code }

func (w *discardResponseWriter) Write(p []byte) (int, error) {
	w.n += len(p)
	return len(p), nil
}

func BenchmarkSSRRender(b *testing.B) {
	for _, size := range benchRenderSizes {
		b.Run(size.name, func(b *testing.B) {
			app := New("Bench", func(*goxrt.Context) goxrt.Component {
				return &benchListComp{rows: size.rows}
			})
			app.HeadHTML = size.head
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			w := &discardResponseWriter{header: make(http.Header)}
			app.ServeHTTP(w, req)
			if w.status != http.StatusOK || w.n == 0 {
				b.Fatalf("SSR status = %d, wrote %d bytes", w.status, w.n)
			}

			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				w.header = make(http.Header)
				w.n = 0
				app.ServeHTTP(w, req)
			}
		})
	}
}

// discardConn is a net.Conn whose writes always succeed, so the WebSocket patch
// benchmark measures render + JSON encoding + framing without a peer.
type discardConn struct {
	net.Conn
	n int
}

func (c *discardConn) Write(p []byte) (int, error) {
	c.n += len(p)
	return len(p), nil
}

func (c *discardConn) SetWriteDeadline(time.Time) error { return nil }

func (c *discardConn) Close() error { return nil }

func newBenchWSSession(app *App, conn net.Conn) *wsSession {
	ctx, cancel := context.WithCancel(context.Background())
	sess := &wsSession{
		app:        app,
		ws:         &wsConn{conn: conn},
		ctx:        ctx,
		cancel:     cancel,
		rtCtx:      goxrt.NewContext(),
		events:     make(chan clientMessage, wsEventQueueSize),
		bindNotify: make(chan struct{}, 1),
		pending:    make(map[string]chan jsEvalResult),
		done:       make(chan struct{}),
	}
	sess.rtCtx.ReqCtx = ctx
	sess.rtCtx.Bridge = sess
	sess.comp = app.Factory(sess.rtCtx)
	return sess
}

func BenchmarkWSPatchRender(b *testing.B) {
	for _, size := range benchRenderSizes {
		b.Run(size.name, func(b *testing.B) {
			app := New("Bench", func(*goxrt.Context) goxrt.Component {
				return &benchListComp{rows: size.rows}
			})
			app.HeadHTML = size.head
			conn := &discardConn{}
			sess := newBenchWSSession(app, conn)
			defer sess.cancel()
			sess.pushPatch()
			if conn.n == 0 {
				b.Fatal("pushPatch sent no patch frame")
			}

			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				sess.pushPatch()
			}
		})
	}
}
