package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	goxrt "github.com/newoxanamerym/GoVex/pkg/runtime"
)

func TestLeavesApp(t *testing.T) {
	for target, want := range map[string]bool{
		"https://example.com/a": true, "//example.com": true, `/\example.com`: true, "mailto:a@example.com": true, "javascript:alert(1)": true,
		"/": false, "": false, "/a:b": false, "/login?next=https://example.com": false, "?q=a:b": false, "#a:b": false, "projects/1": false,
	} {
		if got := leavesApp(target); got != want {
			t.Errorf("leavesApp(%q) = %v, want %v", target, got, want)
		}
	}
}

type leaveComp struct{ ctx *goxrt.Context }

func (c *leaveComp) Render(w io.Writer) error {
	id := c.ctx.NextEventID()
	c.ctx.RegisterHandler(id, func([]any) { c.ctx.Navigate("https://example.com/file.zip", false) })
	_, err := io.WriteString(w, `<button data-gox-on-click="`+id+`">`+c.ctx.CurrentPath()+`</button>`)
	return err
}

// The visitor may stay on the page, for example when the address is a download. The page
// has to keep its content, and its buttons have to keep working.
func TestNavigatingAwayKeepsThePage(t *testing.T) {
	ts := httptest.NewServer(New("Test", func(ctx *goxrt.Context) goxrt.Component { return &leaveComp{ctx: ctx} }))
	defer ts.Close()
	conn, br := dialTestWSPath(t, ts.URL, "/_gox/ws?path=/files")
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	first := readTestWSMessage(t, br)
	for seq := uint64(1); seq <= 2; seq++ {
		sendTestWSMessage(t, conn, clientMessage{Type: "event", ID: "evt_1", Gen: first.Gen, Seq: seq})
		msg := readTestWSMessage(t, br)
		if msg.URL != "https://example.com/file.zip" || msg.Gen != first.Gen || msg.HTML != first.HTML {
			t.Fatalf("click %d: got %+v, want the address and the same page", seq, msg)
		}
	}
}

// client.js leaves links it cannot open inside the app to the browser, and follows only
// full web addresses that the server sends.
func TestExternalLinkContract(t *testing.T) {
	rec := httptest.NewRecorder()
	New("Test", func(*goxrt.Context) goxrt.Component { return nil }).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/_gox/client.js", nil))
	for _, want := range []string{
		`return url.origin === location.origin ? url : null;`,
		`link.hasAttribute("download") || !/^(_self)?$/i.test(link.target)`,
		`if (msg.url && !routeURL(msg.url)) {`,
		`if (/^https?:\/\//i.test(msg.url)) location[`,
	} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("expected %q in client.js", want)
		}
	}
}
