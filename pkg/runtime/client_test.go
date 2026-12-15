package runtime

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"
)

type clientTestChild struct{ ctx *Context }

func (c *clientTestChild) Render(w io.Writer) error {
	id := c.ctx.NextEventID()
	c.ctx.RegisterHandler(id, func([]any) {})
	_, err := fmt.Fprintf(w, `<button data-gox-on-click="%s">x</button>`, id)
	return err
}

// The HTML of a component the browser runs must not depend on what is around it, or the
// server would send patches for it.
func TestClientComponentHTMLIsStable(t *testing.T) {
	RegisterClient((*clientTestChild)(nil), "ui.Child", "function () {}", "const $rt = {};")
	ctx := NewContext()
	render := func(before int) []string {
		ctx.BeginRender()
		for i := 0; i < before; i++ {
			ctx.NextEventID()
		}
		var out []string
		for _, key := range []string{"a", "b"} {
			var b strings.Builder
			if err := ctx.RenderChild(&b, key, "", func() Component { return &clientTestChild{ctx} }); err != nil {
				t.Fatal(err)
			}
			out = append(out, b.String())
		}
		if id, want := ctx.NextEventID(), fmt.Sprintf("evt_%d", before+1); id != want {
			t.Errorf("the next ID of the page is %s, want %s", id, want)
		}
		ctx.EndRender()
		return out
	}
	first, later := render(0), render(7)
	if first[0] != later[0] || first[1] != later[1] {
		t.Errorf("HTML changed:\n%s\n%s", first, later)
	}
	if first[0] == first[1] {
		t.Errorf("two components share their IDs: %s", first[0])
	}
	if !strings.HasPrefix(first[0], `<button data-gox-client="ui.Child.`) {
		t.Errorf("the component is not marked: %s", first[0])
	}
	if js := ClientScript(); !strings.Contains(js, `goxComponents["ui.Child.`) || !strings.Contains(js, "const $rt") {
		t.Errorf("unexpected script:\n%s", js)
	}
}

func TestTagNameEnd(t *testing.T) {
	for html, want := range map[string]int{"<p>x": 2, "<br/>": 3, `<a href="x">`: 2, "text": 0, "<!-- x -->": 0, "": 0, "<": 0} {
		if got := tagNameEnd([]byte(html)); got != want {
			t.Errorf("tagNameEnd(%q) = %d, want %d", html, got, want)
		}
	}
}

type clientTestStyle struct{ rules bool }

func (s clientTestStyle) String() string                    { return "color:red;" }
func (s clientTestStyle) HasRules() bool                    { return s.rules }
func (s clientTestStyle) CompileClass() (class, css string) { return "gx-1", ".gx-1{color:red}" }

func TestClientStyle(t *testing.T) {
	for want, style := range map[string]any{
		`{"css":"color:red;"}`: clientTestStyle{},
		`{"class":"gx-1","rules":[["gx-1",".gx-1{color:red}"]]}`: clientTestStyle{rules: true},
		`{}`: nil,
	} {
		if got, _ := json.Marshal(newClientStyle(style)); string(got) != want {
			t.Errorf("%#v gives %s, want %s", style, got, want)
		}
	}
}

func TestRenderChildOnServer(t *testing.T) {
	RegisterClient((*clientTestChild)(nil), "ui.Child", "function () {}", "const $rt = {};")
	ctx := NewContext()
	var b strings.Builder
	if err := ctx.RenderChildOnServer(&b, "s", "", func() Component { return &clientTestChild{ctx} }); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(b.String(), "data-gox-client") {
		t.Errorf("an instance kept on the server must not be marked for the browser: %s", b.String())
	}
}
