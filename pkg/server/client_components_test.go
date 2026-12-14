package server

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	goxrt "github.com/newoxanamerym/GoVex/pkg/runtime"
)

type replayPage struct {
	ctx  *goxrt.Context
	n    int
	name string
}

func (p *replayPage) Render(w io.Writer) error {
	id := p.ctx.NextEventID()
	p.ctx.RegisterHandler(id, func([]any) { p.n++; p.name += "!" })
	p.ctx.RegisterBinder("name", func(v string) { p.name = v })
	_, err := fmt.Fprintf(w, `<button data-gox-on-click="%s">%d %s</button>`, id, p.n, p.name)
	return err
}

// The server repeats what the visitor did in the browser, one step at a time.
func TestReplay(t *testing.T) {
	ctx := goxrt.NewContext()
	page := &replayPage{ctx: ctx}
	s := &wsSession{rtCtx: ctx, comp: page}
	s.primeRender()
	s.replay([]replayStep{
		{Binds: map[string]string{"name": "a"}, ID: "evt_1"},
		{ID: "evt_1"},
		{ID: "evt_99"},
		{Binds: map[string]string{"name": "b", "other": "c"}},
		{ID: "evt_1"},
	})
	if page.n != 3 || page.name != "b!" {
		t.Errorf("after the replay: %d %q", page.n, page.name)
	}
	s.replay(make([]replayStep, maxReplaySteps+1)) // Must not panic
}

func TestComponentsJS(t *testing.T) {
	ts := httptest.NewServer(New("Replay", func(ctx *goxrt.Context) goxrt.Component { return &replayPage{ctx: ctx} }))
	defer ts.Close()
	get := func(path string) (int, string) {
		t.Helper()
		res, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(body)
	}
	const tag = `<script src="/_gox/components.js"></script>`
	if _, page := get("/"); strings.Contains(page, tag) {
		t.Error("a page without components for the browser loads the script")
	}
	if code, _ := get("/_gox/components.js"); code != http.StatusNotFound {
		t.Errorf("components.js without components: status %d", code)
	}
	goxrt.RegisterClient(&replayPage{}, "pages.Replay", "function () {}", "const $rt = {};")
	if _, page := get("/"); !strings.Contains(page, tag) {
		t.Error("the page does not load the script")
	}
	if code, js := get("/_gox/components.js"); code != http.StatusOK || !strings.Contains(js, `"pages.Replay.`) {
		t.Errorf("components.js: status %d\n%s", code, js)
	}
}
