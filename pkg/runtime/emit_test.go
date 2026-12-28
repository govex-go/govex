package runtime

import (
	"io"
	"testing"
)

func TestContextEmitAndPop(t *testing.T) {
	ctx := NewContext()
	dirtyCalls := 0
	ctx.OnDirty = func() { dirtyCalls++ }

	// Empty names are ignored.
	ctx.Emit("", "ignored")
	if dirtyCalls != 0 || len(ctx.PopEmittedEvents()) != 0 {
		t.Fatalf("expected empty event name to be ignored")
	}

	ctx.Emit("toast", map[string]string{"text": "Saved"})
	ctx.Emit("download", "/file/123")
	if dirtyCalls != 2 {
		t.Fatalf("expected 2 OnDirty calls, got %d", dirtyCalls)
	}

	got := ctx.PopEmittedEvents()
	if len(got) != 2 || got[0].Name != "toast" || got[1].Name != "download" || got[1].Payload != "/file/123" {
		t.Fatalf("unexpected popped events: %+v", got)
	}
	if rem := ctx.PopEmittedEvents(); len(rem) != 0 {
		t.Fatalf("expected queue to be drained after PopEmittedEvents, got %+v", rem)
	}
}

func TestContextClientEffectLifecycle(t *testing.T) {
	ctx := NewContext()
	ctx.BeginRender()
	ctx.ClientEffect(`window.addEventListener("keydown", fn); return () => window.removeEventListener("keydown", fn);`)
	ctx.ClientEffectKey("pwa", `window.addEventListener("beforeinstallprompt", p);`)

	fx := ctx.Effects()
	if len(fx) != 2 || fx[0].Key != "#fx:0" || fx[1].Key != "#fx:pwa" {
		t.Fatalf("unexpected effects: %+v", fx)
	}

	ctx.BeginRender()
	if rem := ctx.Effects(); len(rem) != 0 {
		t.Fatalf("expected BeginRender to reset effects, got %+v", rem)
	}
}

type noopComponent struct{}

func (noopComponent) Render(w io.Writer) error { return nil }

func TestContextMountClientEffectPersistenceAndOverride(t *testing.T) {
	ctx := NewContext()

	// Root constructor effects (registered before BeginRender).
	ctx.ClientEffect(`root-mount`)
	ctx.ClientEffectKey("shared", `root-shared-mount`)

	// Render pass 1: mount a child component whose constructor registers effects.
	ctx.BeginRender()
	ctx.MountChild("card1", "sig1", func() Component {
		ctx.ClientEffect(`child-mount`)
		ctx.ClientEffectKey("anim", `child-anim-mount`)
		return noopComponent{}
	})
	ctx.EndRender()

	fx := ctx.Effects()
	if len(fx) != 4 {
		t.Fatalf("expected 4 persisted mount effects, got %+v", fx)
	}
	if fx[0].Key != "#mfx:0" || fx[0].Code != "root-mount" {
		t.Fatalf("unexpected root mount effect: %+v", fx[0])
	}
	if fx[1].Key != "#fx:shared" || fx[1].Code != "root-shared-mount" {
		t.Fatalf("unexpected root keyed mount effect: %+v", fx[1])
	}
	if fx[2].Key != "card1#mfx:0" || fx[2].Code != "child-mount" {
		t.Fatalf("unexpected child mount effect: %+v", fx[2])
	}
	if fx[3].Key != "card1#fx:anim" || fx[3].Code != "child-anim-mount" {
		t.Fatalf("unexpected child keyed mount effect: %+v", fx[3])
	}

	// Render pass 2: child is reused (constructor does NOT run again); mount effects persist,
	// and a render-time ClientEffectKey with the same key overrides the mount effect.
	ctx.BeginRender()
	ctx.ClientEffectKey("shared", `root-shared-render`)
	ctx.MountChild("card1", "sig1", func() Component {
		t.Fatal("expected reused child not to re-run factory")
		return noopComponent{}
	})
	ctx.EndRender()

	fx = ctx.Effects()
	if len(fx) != 4 {
		t.Fatalf("expected 4 effects on pass 2, got %+v", fx)
	}
	if fx[1].Key != "#fx:shared" || fx[1].Code != "root-shared-render" {
		t.Fatalf("expected render-time ClientEffectKey to override mount effect, got %+v", fx[1])
	}
	if fx[2].Key != "card1#mfx:0" || fx[3].Key != "card1#fx:anim" {
		t.Fatalf("expected child mount effects to persist across re-render, got %+v", fx)
	}

	// Render pass 3: child is NOT rendered -> pruned in EndRender -> its mount effects are dropped.
	ctx.BeginRender()
	ctx.EndRender()

	fx = ctx.Effects()
	if len(fx) != 2 {
		t.Fatalf("expected child mount effects pruned on unmount, got %+v", fx)
	}
	if fx[1].Key != "#fx:shared" || fx[1].Code != "root-shared-mount" {
		t.Fatalf("expected mount effect restored when render override stops, got %+v", fx[1])
	}

	// Failed TryMountChild does not leak mount effects.
	ctx.BeginRender()
	if _, ok := ctx.TryMountChild("bad", "sig", func() (Component, bool) {
		ctx.ClientEffect(`should-be-dropped`)
		return nil, false
	}); ok {
		t.Fatal("expected TryMountChild to return ok=false")
	}
	ctx.EndRender()

	if fx = ctx.Effects(); len(fx) != 2 {
		t.Fatalf("expected failed TryMountChild effects dropped, got %+v", fx)
	}
}

func TestEffectScopeAvailableBeforeEffects(t *testing.T) {
	var nilCtx *Context
	if got := nilCtx.EffectScope(); got != "" {
		t.Fatalf("nil context marker: %q", got)
	}
	ctx := &Context{}
	root := ctx.EffectScope()
	if root == "" {
		t.Fatal("expected a root scope marker before any effect is registered")
	}
	if got := ctx.EffectRoot(); got != "" {
		t.Fatalf("unexpected EffectRoot before registration: %q", got)
	}
	var child string
	ctx.withScope("child", func() {
		child = ctx.EffectScope()
	})
	if child == "" || child == root {
		t.Fatalf("child marker = %q, root = %q", child, root)
	}
	ctx.ClientEffect("mount")
	if got := ctx.EffectRoot(); got != root {
		t.Fatalf("EffectRoot = %q, want scope marker %q", got, root)
	}
}

func TestEffectRootFollowsComponentScope(t *testing.T) {
	ctx := &Context{}
	if got := ctx.EffectRoot(); got != "" {
		t.Fatalf("unused root marker: %q", got)
	}
	ctx.ClientEffect("mount")
	root := ctx.EffectRoot()
	var child string
	ctx.withScope("child", func() {
		ctx.ClientEffectKey("mount", "child mount")
		child = ctx.EffectRoot()
	})
	if root == "" || child == "" || root == child || ctx.EffectRoot() != root {
		t.Fatalf("root and child markers: %q, %q", root, child)
	}
	effects := ctx.Effects()
	if len(effects) != 2 || effects[0].Root != root || effects[1].Root != child {
		t.Fatalf("effect markers do not match rendered scope: %+v", effects)
	}
}
