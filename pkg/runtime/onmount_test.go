package runtime

import (
	"bytes"
	"io"
	"testing"
)

type mountTestComp struct {
	calls int
}

func (m *mountTestComp) Render(w io.Writer) error {
	_, err := io.WriteString(w, "<div>ok</div>")
	return err
}

func TestContextOnMountRunsOnceAndResetsOnUnmount(t *testing.T) {
	ctx := NewContext()
	calls := 0

	// First render at child scope "Card:1": OnMount runs once.
	ctx.BeginRender()
	_ = ctx.RenderChild(&bytes.Buffer{}, "Card:1", "", func() Component {
		ctx.OnMount(func() { calls++ })
		return &mountTestComp{}
	})
	ctx.EndRender()
	if calls != 1 {
		t.Fatalf("expected 1 OnMount call after first mount, got %d", calls)
	}

	// Second render at same scope "Card:1": OnMount does not re-fire.
	ctx.BeginRender()
	_ = ctx.RenderChild(&bytes.Buffer{}, "Card:1", "", func() Component {
		ctx.OnMount(func() { calls++ })
		return &mountTestComp{}
	})
	ctx.EndRender()
	if calls != 1 {
		t.Fatalf("expected OnMount not to re-fire while mounted, got %d", calls)
	}

	// Unmount "Card:1" by rendering without it.
	ctx.BeginRender()
	ctx.EndRender()

	// Remount "Card:1": OnMount fires again.
	ctx.BeginRender()
	_ = ctx.RenderChild(&bytes.Buffer{}, "Card:1", "", func() Component {
		ctx.OnMount(func() { calls++ })
		return &mountTestComp{}
	})
	ctx.EndRender()
	if calls != 2 {
		t.Fatalf("expected OnMount to fire again after unmount+remount, got %d", calls)
	}
}
