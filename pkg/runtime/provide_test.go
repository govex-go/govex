package runtime

import (
	"io"
	"testing"
)

type provideProbe struct{ fn func() }

func (p provideProbe) Render(io.Writer) error {
	p.fn()
	return nil
}

func mustRenderProvide(t *testing.T, ctx *Context, key string, fn func()) {
	t.Helper()
	if err := ctx.RenderChild(io.Discard, key, "p", func() Component {
		return provideProbe{fn: fn}
	}); err != nil {
		t.Fatal(err)
	}
}

func TestProvideInjectNearestAncestor(t *testing.T) {
	ctx := NewContext()
	ctx.BeginRender()
	defer ctx.EndRender()

	var got int
	var ok bool
	ctx.withScope("outer", func() {
		ctx.Provide("tab", 7)
		ctx.withScope("outer/inner", func() {
			got, ok = Inject[int](ctx, "tab")
		})
	})
	if !ok || got != 7 {
		t.Fatalf("Inject[int] = (%v, %v), want (7, true)", got, ok)
	}
}

func TestProvideInjectChildren(t *testing.T) {
	ctx := NewContext()
	ctx.BeginRender()
	defer ctx.EndRender()

	var got string
	var ok bool
	mustRenderProvide(t, ctx, "card", func() {
		ctx.Provide("title", "hello")
		if err := RenderChildren(io.Discard, func(io.Writer) error {
			got, ok = Inject[string](ctx, "title")
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	})
	if !ok || got != "hello" {
		t.Fatalf("Inject through Children = (%q, %v), want (hello, true)", got, ok)
	}
}

func TestProvideInjectSiblingIsolation(t *testing.T) {
	ctx := NewContext()
	ctx.BeginRender()
	defer ctx.EndRender()

	var a, b int
	var aOK, bOK bool
	mustRenderProvide(t, ctx, "tabs-a", func() {
		ctx.Provide("tabs", 1)
		a, aOK = Inject[int](ctx, "tabs")
	})
	if _, leaked := Inject[int](ctx, "tabs"); leaked {
		t.Fatal("tabs-a binding leaked to the root after render")
	}
	mustRenderProvide(t, ctx, "tabs-b", func() {
		if _, found := Inject[int](ctx, "tabs"); found {
			t.Error("tabs-b saw tabs-a binding")
		}
		ctx.Provide("tabs", 2)
		b, bOK = Inject[int](ctx, "tabs")
	})
	if !aOK || a != 1 {
		t.Fatalf("tabs-a Inject = (%v, %v), want (1, true)", a, aOK)
	}
	if !bOK || b != 2 {
		t.Fatalf("tabs-b Inject = (%v, %v), want (2, true)", b, bOK)
	}
}

func TestProvideInjectShadowing(t *testing.T) {
	ctx := NewContext()
	ctx.BeginRender()
	defer ctx.EndRender()

	var inner, outer, overwritten int
	var innerOK, outerOK, overwrittenOK bool
	ctx.withScope("outer", func() {
		ctx.Provide("n", 1)
		ctx.Provide("n", 3)
		overwritten, overwrittenOK = Inject[int](ctx, "n")
		ctx.withScope("outer/inner", func() {
			ctx.Provide("n", 2)
			inner, innerOK = Inject[int](ctx, "n")
		})
		outer, outerOK = Inject[int](ctx, "n")
	})
	if !overwrittenOK || overwritten != 3 {
		t.Fatalf("same-scope last Provide = (%v, %v), want (3, true)", overwritten, overwrittenOK)
	}
	if !innerOK || inner != 2 {
		t.Fatalf("inner Inject = (%v, %v), want (2, true)", inner, innerOK)
	}
	if !outerOK || outer != 3 {
		t.Fatalf("outer after child = (%v, %v), want (3, true)", outer, outerOK)
	}
}

func TestProvideInjectWrongTypeFallback(t *testing.T) {
	ctx := NewContext()
	ctx.BeginRender()
	defer ctx.EndRender()

	ctx.withScope("outer", func() {
		ctx.Provide("k", 7)
		ctx.withScope("outer/inner", func() {
			ctx.Provide("k", "skip")
			got, ok := Inject[int](ctx, "k")
			if !ok || got != 7 {
				t.Fatalf("wrong-type skip = (%v, %v), want (7, true)", got, ok)
			}
			s, sok := Inject[string](ctx, "k")
			if !sok || s != "skip" {
				t.Fatalf("nearest string = (%q, %v), want (skip, true)", s, sok)
			}
		})
	})
}

func TestProvideInjectRootEndRender(t *testing.T) {
	ctx := NewContext()
	ctx.BeginRender()
	ctx.Provide("root", 4)
	got, ok := Inject[int](ctx, "root")
	if !ok || got != 4 {
		t.Fatalf("root Inject = (%v, %v), want (4, true)", got, ok)
	}
	ctx.EndRender()
	if _, ok := Inject[int](ctx, "root"); ok {
		t.Fatal("root binding survived EndRender")
	}
}

func TestProvideInjectUnmount(t *testing.T) {
	ctx := NewContext()

	ctx.BeginRender()
	mustRenderProvide(t, ctx, "panel", func() {
		ctx.Provide("k", 9)
	})
	ctx.EndRender()
	if _, ok := Inject[int](ctx, "k"); ok {
		t.Fatal("binding survived EndRender")
	}
	if ctx.ChildCount() != 1 {
		t.Fatalf("ChildCount after mount = %d, want 1", ctx.ChildCount())
	}

	ctx.BeginRender()
	ctx.EndRender()
	if ctx.ChildCount() != 0 {
		t.Fatalf("ChildCount after unmount = %d, want 0", ctx.ChildCount())
	}
	if _, ok := Inject[int](ctx, "k"); ok {
		t.Fatal("binding survived unmount")
	}
}

func TestProvideInjectPanicRestores(t *testing.T) {
	ctx := NewContext()
	ctx.BeginRender()
	defer ctx.EndRender()

	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("expected panic")
			}
		}()
		mustRenderProvide(t, ctx, "boom", func() {
			ctx.Provide("k", 4)
			panic("boom")
		})
	}()
	if _, ok := Inject[int](ctx, "k"); ok {
		t.Fatal("binding survived panicking child")
	}
}
