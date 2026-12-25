package server

import (
	"fmt"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	goxrt "github.com/govex-go/govex/pkg/runtime"
)

// applyPatch rebuilds the page the way client.js does, counting in UTF-16 code units.
func applyPatch(page, changed string, keep *[2]int) string {
	if keep == nil {
		return changed
	}
	old := utf16.Encode([]rune(page))
	return string(utf16.Decode(old[:keep[0]])) + changed + string(utf16.Decode(old[len(old)-keep[1]:]))
}

func TestSplitPatchRebuildsThePage(t *testing.T) {
	tests := []struct{ prev, next, changed string }{
		{"", "<p>1</p>", "<p>1</p>"},
		{"<p>1</p>", "", ""},
		{"<p>1</p>", "<p>1</p>", ""},
		{"<p>1</p>", "<p>2</p>", "2"},
		{"<p>aa</p>", "<p>aaa</p>", "a"},
		{"<p>aaa</p>", "<p>aa</p>", ""},
		{"<li>a</li><li>b</li>", "<li>b</li>", ""},
		{"<p>é</p>", "<p>è</p>", "è"},     // Same first byte
		{"<p>à</p>", "<p>Ġ</p>", "Ġ"},     // Same last byte
		{"<p>😀 1</p>", "<p>😀 2</p>", "2"}, // Two UTF-16 units before the change
		{"<p>1 😀</p>", "<p>2 😀</p>", "2"},
		{"<p>😀</p>", "<p>😁</p>", "😁"},
	}
	for _, tt := range tests {
		changed, keep := splitPatch(tt.prev, tt.next)
		if changed != tt.changed {
			t.Errorf("splitPatch(%q, %q) sends %q, want %q", tt.prev, tt.next, changed, tt.changed)
		}
		if got := applyPatch(tt.prev, changed, keep); got != tt.next {
			t.Errorf("splitPatch(%q, %q) rebuilds %q", tt.prev, tt.next, got)
		}
	}
}

func FuzzSplitPatch(f *testing.F) {
	f.Add("<p>é😀</p>", "<p>è😁</p>")
	f.Fuzz(func(t *testing.T, prev, next string) {
		prev, next = strings.ToValidUTF8(prev, "�"), strings.ToValidUTF8(next, "�")
		changed, keep := splitPatch(prev, next)
		if got := applyPatch(prev, changed, keep); got != next {
			t.Fatalf("splitPatch(%q, %q) rebuilds %q", prev, next, got)
		}
	})
}

type stepComp struct {
	ctx    *goxrt.Context
	active bool
}

func (c *stepComp) Render(w io.Writer) error {
	id := c.ctx.NextEventID()
	c.ctx.RegisterHandler(id, func([]any) { c.active = !c.active })
	if _, err := fmt.Fprintf(w, `<button type="button" data-gox-on-click=%q`, id); err != nil {
		return err
	}
	if err := goxrt.WriteAttr(w, "aria-current", goxrt.Ternary(c.active, "step", "")); err != nil {
		return err
	}
	_, err := io.WriteString(w, `>Toggle</button>`)
	return err
}

func TestPatchRemovesAndRestoresAriaCurrent(t *testing.T) {
	ts := httptest.NewServer(New("Test", func(ctx *goxrt.Context) goxrt.Component {
		return &stepComp{ctx: ctx, active: true}
	}))
	defer ts.Close()
	conn, br := dialTestWSPath(t, ts.URL, "/_gox/ws?partial=1")
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))

	first := readTestWSMessage(t, br)
	page := first.HTML
	if !strings.Contains(page, ` aria-current="step"`) {
		t.Fatalf("initial page: %s", page)
	}
	for i, want := range []string{strings.Replace(page, ` aria-current="step"`, "", 1), page} {
		sendTestWSMessage(t, conn, clientMessage{Type: "event", ID: "evt_1", Gen: first.Gen, Seq: uint64(i + 1)})
		patch := readTestWSMessage(t, br)
		page = applyPatch(page, patch.HTML, patch.Keep)
		if page != want {
			t.Fatalf("patch %d: got %q, want %q", i+1, page, want)
		}
	}
}

type longListComp struct {
	ctx  *goxrt.Context
	done [500]bool
}

func (c *longListComp) Render(w io.Writer) error {
	for i := range c.done {
		id := c.ctx.NextEventID()
		c.ctx.RegisterHandler(id, func([]any) { c.done[i] = !c.done[i] })
		if _, err := fmt.Fprintf(w, `<li><button data-gox-on-click=%q>Item %d</button> %t</li>`, id, i, c.done[i]); err != nil {
			return err
		}
	}
	return nil
}

// Toggling one item in a long list must not send the rest of the list.
func TestPatchSendsOnlyWhatChanged(t *testing.T) {
	app := New("Test", func(ctx *goxrt.Context) goxrt.Component { return &longListComp{ctx: ctx} })
	ts := httptest.NewServer(app)
	defer ts.Close()
	conn, br := dialTestWSPath(t, ts.URL, "/_gox/ws?partial=1")
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))

	first := readTestWSMessage(t, br)
	if first.Keep != nil {
		t.Fatal("the first patch must hold the whole page")
	}
	page := first.HTML

	// An event from another version of the page is acknowledged and does nothing.
	sendTestWSMessage(t, conn, clientMessage{Type: "event", ID: "evt_1", Gen: -1, Seq: 1})
	if got := readTestWSMessage(t, br); got.Type != "ack" || got.Ack != 1 {
		t.Fatalf("event from an earlier session: got %+v, want only an ack", got)
	}
	sendTestWSMessage(t, conn, clientMessage{Type: "event", ID: "evt_250", Gen: first.Gen, Seq: 2})
	patch := readTestWSMessage(t, br)
	if len(patch.HTML) > 10 {
		t.Errorf("sent %d bytes of HTML for one item: %q", len(patch.HTML), patch.HTML)
	}
	want := strings.Replace(page, "Item 249</button> false", "Item 249</button> true", 1)
	if got := applyPatch(page, patch.HTML, patch.Keep); got != want {
		t.Error("the patch does not rebuild the page")
	}
}
