package runtime

import (
	"fmt"
	"io"
	"strings"
	"testing"
)

type scopeCounter struct {
	ctx   *Context
	n     int
	query string
}

func newScopeCounter(ctx *Context) Component {
	return &scopeCounter{ctx: ctx}
}

func (c *scopeCounter) Render(w io.Writer) error {
	// Binders are registered during the render pass, like the compiler emits them, so they
	// belong to the scope of the component that renders the input.
	c.ctx.RegisterBinder("query", func(v string) { c.query = v })
	id := c.ctx.NextEventID()
	c.ctx.RegisterHandler(id, func([]any) { c.n++ })
	_, err := fmt.Fprintf(w, "<b id=%q bind=%q>%d%s</b>", id, c.ctx.BindKey("query"), c.n, c.query)
	return err
}

// scopeRow mounts one Counter with the same key and props in every instance, like two
// `<Row />` siblings that each contain an unkeyed `<Counter />`.
type scopeRow struct{ ctx *Context }

func (r *scopeRow) Render(w io.Writer) error {
	return r.ctx.RenderChild(w, "Counter:#1", "", func() Component { return newScopeCounter(r.ctx) })
}

type scopeApp struct {
	ctx  *Context
	rows []string
}

func (a *scopeApp) Render(w io.Writer) error {
	for _, key := range a.rows {
		if err := a.ctx.RenderChild(w, key, "", func() Component { return &scopeRow{ctx: a.ctx} }); err != nil {
			return err
		}
	}
	return nil
}

func TestNestedChildrenKeepIndependentState(t *testing.T) {
	var app *scopeApp
	h, err := MountTestComponent(func(ctx *Context) Component {
		app = &scopeApp{ctx: ctx, rows: []string{"Row:a", "Row:b"}}
		return app
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := h.Dispatch("evt_1"); !ok || err != nil {
		t.Fatalf("dispatch: ok=%t err=%v", ok, err)
	}
	if got := h.RenderedHTML(); !strings.Contains(got, ">1</b>") || !strings.Contains(got, ">0</b>") {
		t.Fatalf("siblings share state: %s", got)
	}

	// Reordering moves state with the key instead of leaving it at the old position.
	app.rows = []string{"Row:b", "Row:a"}
	if err := h.Render(); err != nil {
		t.Fatal(err)
	}
	if got := h.RenderedHTML(); strings.Index(got, ">0</b>") > strings.Index(got, ">1</b>") {
		t.Fatalf("state did not follow its key: %s", got)
	}
}

func TestNestedBindersAreScopedAndPruned(t *testing.T) {
	ctx := NewContext()
	app := &scopeApp{ctx: ctx, rows: []string{"Row:a", "Row:b"}}
	render := func() string {
		var b strings.Builder
		ctx.BeginRender()
		if err := app.Render(&b); err != nil {
			t.Fatal(err)
		}
		ctx.EndRender()
		return b.String()
	}
	render()

	if len(ctx.Binders) != 2 {
		t.Fatalf("expected one binder per instance, got %d", len(ctx.Binders))
	}
	if ctx.SetBind("query", "x") {
		t.Fatal("a plain name must not resolve while two components bind it")
	}
	if !ctx.SetBind(bindKey("Row:a/Counter:#1", "query"), "hello") {
		t.Fatal("scoped binder not found")
	}
	if got := render(); strings.Count(got, "hello") != 1 {
		t.Fatalf("input reached the wrong component: %s", got)
	}

	app.rows = []string{"Row:a"}
	render()
	if len(ctx.Binders) != 1 {
		t.Fatalf("binder of unmounted component not pruned: %d left", len(ctx.Binders))
	}
	if !ctx.SetBind("query", "again") || !strings.Contains(render(), "again") {
		t.Fatal("a plain name should resolve while exactly one component binds it")
	}
}

func TestBinderScopeDropsHiddenInputs(t *testing.T) {
	ctx := NewContext()
	render := func(showExtra bool) {
		ctx.BeginRender()
		ctx.withScope("form", func() {
			ctx.RegisterBinder("name", func(string) {})
			if showExtra {
				ctx.RegisterBinder("extra", func(string) {})
			}
		})
		ctx.EndRender()
	}

	render(true)
	render(false)
	if _, ok := ctx.binderScope[bindKey("form", "extra")]; ok {
		t.Fatal("hidden input retained its binder scope")
	}
	if got := ctx.binderScope[bindKey("form", "name")]; got != "form" {
		t.Fatalf("active binder scope = %q, want form", got)
	}
}

func TestPropsSigSeparatesValues(t *testing.T) {
	if PropsSig("a", "bc") == PropsSig("ab", "c") {
		t.Fatal("different props must not share a signature")
	}
	if PropsSig("a", 1, true) != PropsSig("a", 1, true) {
		t.Fatal("equal props must share a signature")
	}
}
