package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	goxrt "github.com/newoxanamerym/GoVex/pkg/runtime"
)

// writerCaptureComp records the writer each Render receives and writes body,
// so tests can see whether renders share pooled buffers.
type writerCaptureComp struct {
	body    func() string
	writers *[]io.Writer
}

func (c *writerCaptureComp) Render(w io.Writer) error {
	*c.writers = append(*c.writers, w)
	_, err := io.WriteString(w, c.body())
	return err
}

// sharesWriter reports whether two renders received the same writer. The
// captured writers stay referenced by the slice, so a repeat can only come
// from buffer reuse, never from the allocator recycling a freed address.
func sharesWriter(writers []io.Writer) bool {
	seen := make(map[io.Writer]bool, len(writers))
	for _, w := range writers {
		if seen[w] {
			return true
		}
		seen[w] = true
	}
	return false
}

func TestRenderBufferPoolResetsAndDropsOversizedBuffers(t *testing.T) {
	buf := getRenderBuffer()
	buf.WriteString("left over from a previous render")
	putRenderBuffer(buf)
	for i := 0; i < 10; i++ {
		got := getRenderBuffer()
		if got.Len() != 0 {
			t.Fatalf("getRenderBuffer() returned %d stale bytes: %q", got.Len(), got.String())
		}
		putRenderBuffer(got)
	}

	big := getRenderBuffer()
	big.Grow(maxPooledRenderBufferSize + 1)
	if big.Cap() <= maxPooledRenderBufferSize {
		t.Fatalf("test setup: cap %d not above limit %d", big.Cap(), maxPooledRenderBufferSize)
	}
	putRenderBuffer(big)
	for i := 0; i < 10; i++ {
		got := getRenderBuffer()
		if got == big {
			t.Fatalf("oversized buffer (cap %d > %d) was retained by the pool", big.Cap(), maxPooledRenderBufferSize)
		}
		defer putRenderBuffer(got)
	}

	putRenderBuffer(nil) // must not panic
}

func TestSSRRenderReusesPooledBufferAndOutputIsClean(t *testing.T) {
	var writers []io.Writer
	render := 0
	app := New("Pool", func(*goxrt.Context) goxrt.Component {
		return &writerCaptureComp{writers: &writers, body: func() string {
			render++
			// Alternate long and short bodies so leftovers from a reused
			// buffer would show up in the short page.
			if render%2 == 1 {
				return "<p>" + strings.Repeat("long-", 200) + "</p>"
			}
			return "<p>short</p>"
		}}
	})

	for i := 0; i < 50; i++ {
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("request %d: status %d", i, rec.Code)
		}
		want := "<p>short</p>"
		if i%2 == 0 {
			want = "<p>" + strings.Repeat("long-", 200) + "</p>"
		}
		if !strings.Contains(rec.Body.String(), `data-gox-state="connecting">`+want+`</div>`) {
			t.Fatalf("request %d: gox-root does not hold exactly %.40q...; body:\n%s", i, want, rec.Body.String())
		}
	}
	if !sharesWriter(writers) {
		t.Fatalf("50 SSR renders used 50 distinct buffers; want pooled buffers reused")
	}
}

func TestSSRRenderDoesNotPoolOversizedBuffer(t *testing.T) {
	var writers []io.Writer
	huge := "<p>" + strings.Repeat("x", maxPooledRenderBufferSize+1) + "</p>"
	app := New("Pool", func(*goxrt.Context) goxrt.Component {
		return &writerCaptureComp{writers: &writers, body: func() string { return huge }}
	})
	for i := 0; i < 20; i++ {
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		if !strings.Contains(rec.Body.String(), huge) {
			t.Fatalf("request %d: page lost the oversized body", i)
		}
	}
	if sharesWriter(writers) {
		t.Fatalf("a buffer grown past %d bytes was reused by a later render", maxPooledRenderBufferSize)
	}
}

func newPoolTestPatchSession(writers *[]io.Writer) *wsSession {
	render := 0
	app := New("Pool", func(*goxrt.Context) goxrt.Component {
		return &writerCaptureComp{writers: writers, body: func() string {
			render++
			return "<p>patch " + strings.Repeat("#", render%7) + "</p>"
		}}
	})
	return newBenchWSSession(app, &discardConn{})
}

func TestWSPatchRenderReusesPooledBuffer(t *testing.T) {
	var writers []io.Writer
	sess := newPoolTestPatchSession(&writers)
	defer sess.cancel()
	for i := 1; i <= 50; i++ {
		sess.pushPatch()
		if want := "<p>patch " + strings.Repeat("#", i%7) + "</p>"; sess.lastHTML != want {
			t.Fatalf("patch %d: lastHTML = %q, want %q", i, sess.lastHTML, want)
		}
	}
	if !sharesWriter(writers) {
		t.Fatalf("50 WebSocket patch renders used 50 distinct buffers; want pooled buffers reused")
	}
}

func TestWSPatchHTMLDoesNotAliasPooledBuffer(t *testing.T) {
	var writers []io.Writer
	sess := newPoolTestPatchSession(&writers)
	defer sess.cancel()
	for i := 1; i <= 20; i++ {
		sess.pushPatch()
		// Scribble over the buffers the pool hands out now; the session's
		// last HTML must be its own copy, not a view of a returned buffer.
		for j := 0; j < 4; j++ {
			b := getRenderBuffer()
			b.WriteString(strings.Repeat("!", 64))
			putRenderBuffer(b)
		}
		if want := "<p>patch " + strings.Repeat("#", i%7) + "</p>"; sess.lastHTML != want {
			t.Fatalf("patch %d: lastHTML = %q, want %q", i, sess.lastHTML, want)
		}
	}
}
