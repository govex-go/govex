package server

import (
	"fmt"
	"io"
	"math/rand"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	goxrt "github.com/newoxanamerym/GoVex/pkg/runtime"
)

// applyParts rebuilds the page the way client.js does, counting in UTF-16 code units.
func applyParts(page string, parts []patchPart) string {
	old := utf16.Encode([]rune(page))
	var out strings.Builder
	for _, p := range parts {
		if p.To > p.From {
			out.WriteString(string(utf16.Decode(old[p.From:p.To])))
		} else {
			out.WriteString(p.Text)
		}
	}
	return out.String()
}

func sentText(parts []patchPart) string {
	var out []string
	for _, p := range parts {
		if p.To <= p.From {
			out = append(out, p.Text)
		}
	}
	return strings.Join(out, "|")
}

func TestDiffPageRebuildsThePage(t *testing.T) {
	row := func(n int, text string) string {
		return fmt.Sprintf(`<li class="row"><button type="button">Item %d</button><b>%s</b></li>`, n, text)
	}
	rows := func(from, to int) string {
		var b strings.Builder
		for i := from; i < to; i++ {
			b.WriteString(row(i, "open"))
		}
		return b.String()
	}
	tests := []struct{ name, prev, next, sent string }{
		{"same", rows(0, 5), rows(0, 5), ""},
		{"emptied", "<p>1</p>", "", ""},
		{"text", "<p>1</p>", "<p>2</p>", "2"},
		{"same first byte", "<p>é</p>", "<p>è</p>", "è"},
		{"same last byte", "<p>à</p>", "<p>Ġ</p>", "Ġ"},
		{"surrogates before", "<p>😀 1</p>", "<p>😀 2</p>", "2"},
		{"surrogates", "<p>😀</p>", "<p>😁</p>", "😁"},
		{"two far apart", "<h1>1</h1>" + rows(0, 50) + "<p>😀 1</p>", "<h1>2</h1>" + rows(0, 50) + "<p>😀 2</p>", "2|2"},
		{"first row gone", rows(0, 50), rows(1, 50), ""},
		{"row gone and text changed", "<h1>50</h1>" + rows(0, 50), "<h1>49</h1>" + rows(0, 20) + rows(21, 50), "49"},
		{"moved window", rows(0, 30), rows(3, 33), strings.TrimSuffix(rows(30, 33), "</b></li>")},
	}
	for _, tt := range tests {
		parts := diffPage(tt.prev, tt.next)
		if got := applyParts(tt.prev, parts); got != tt.next {
			t.Errorf("%s: rebuilds %q, want %q", tt.name, got, tt.next)
		}
		if got := sentText(parts); len(got) > len(tt.sent)+30 {
			t.Errorf("%s: sends %q, want about %q", tt.name, got, tt.sent)
		}
	}
}

// Random edits to a page of elements, which plain fuzzing rarely produces.
func TestDiffPageRandomEdits(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	piece := func() string {
		return []string{"<p>é", "</p>", "<li>😀", "</li>", "<b>" + strconv.Itoa(r.Intn(40)), "</b>", "x", "<div class=\"card wide\">"}[r.Intn(8)]
	}
	for range 20000 {
		var page []string
		for range r.Intn(40) {
			page = append(page, piece())
		}
		next := append([]string(nil), page...)
		for range r.Intn(6) {
			i := r.Intn(len(next) + 1)
			switch r.Intn(3) {
			case 0:
				next = append(next[:i], append([]string{piece()}, next[i:]...)...)
			case 1:
				if i < len(next) {
					next = append(next[:i], next[i+1:]...)
				}
			case 2:
				if i < len(next) {
					next[i] = piece()
				}
			}
		}
		a, b := strings.Join(page, ""), strings.Join(next, "")
		if got := applyParts(a, diffPage(a, b)); got != b {
			t.Fatalf("diffPage(%q, %q) rebuilds %q", a, b, got)
		}
	}
}

func FuzzDiffPage(f *testing.F) {
	f.Add("<p>é😀</p><p>1</p>", "<p>è😁</p><b>1</b><p>1</p>")
	f.Fuzz(func(t *testing.T, prev, next string) {
		prev, next = strings.ToValidUTF8(prev, "\uFFFD"), strings.ToValidUTF8(next, "\uFFFD")
		if got := applyParts(prev, diffPage(prev, next)); got != next {
			t.Fatalf("diffPage(%q, %q) rebuilds %q", prev, next, got)
		}
	})
}

type twoEndsComp struct {
	ctx *goxrt.Context
	n   int
}

func (c *twoEndsComp) Render(w io.Writer) error {
	id := c.ctx.NextEventID()
	c.ctx.RegisterHandler(id, func([]any) { c.n++ })
	_, err := fmt.Fprintf(w, `<button data-gox-on-click=%q>%d</button><ul>%s</ul><footer>%d</footer>`,
		id, c.n, strings.Repeat("<li>Item that stays the same</li>", 1000), c.n)
	return err
}

// A change at both ends of a page must not send everything between them, and a tab that
// still runs an older client.js must keep getting patches it understands.
func TestPatchLeavesOutWhatStaysBetweenChanges(t *testing.T) {
	ts := httptest.NewServer(New("Test", func(ctx *goxrt.Context) goxrt.Component { return &twoEndsComp{ctx: ctx} }))
	defer ts.Close()
	for _, partial := range []string{"0", "1", "2"} {
		conn, br := dialTestWSPath(t, ts.URL, "/_gox/ws?partial="+partial)
		defer conn.Close()
		_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		first := readTestWSMessage(t, br)
		sendTestWSMessage(t, conn, clientMessage{Type: "event", ID: "evt_1", Gen: first.Gen, Seq: 1})
		patch := readTestWSMessage(t, br)

		got := applyPatch(first.HTML, patch.HTML, patch.Keep)
		if partial == "2" {
			got = applyParts(first.HTML, patch.Parts)
			if sent := sentText(patch.Parts); sent != "1|1" {
				t.Errorf("sent %.80q, want only the two numbers", sent)
			}
		} else if patch.Parts != nil || (patch.Keep != nil) != (partial == "1") {
			t.Errorf("partial=%s: got a patch this client cannot read: parts=%v keep=%v", partial, patch.Parts != nil, patch.Keep)
		}
		want := strings.NewReplacer(">0</button>", ">1</button>", "<footer>0", "<footer>1").Replace(first.HTML)
		if got != want {
			t.Errorf("partial=%s: the patch does not rebuild the page", partial)
		}
	}
}
