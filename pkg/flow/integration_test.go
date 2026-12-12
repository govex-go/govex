package flow_test

import (
	"fmt"
	"io"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/newoxanamerym/GoVex/pkg/flow"
	"github.com/newoxanamerym/GoVex/pkg/router"
	goxrt "github.com/newoxanamerym/GoVex/pkg/runtime"
)

type funcComp struct {
	fn func(w io.Writer) error
}

func (c *funcComp) Render(w io.Writer) error {
	return c.fn(w)
}

type counterState struct {
	Count int
}

type counterActions struct {
	Inc func(by int)
}

func TestMountTestRouter_SessionIsolatedFlowAndDerived(t *testing.T) {
	counterFlow := flow.DefineWithActions(
		"integration_counter",
		counterState{Count: 1},
		func(ctrl flow.Controller[counterState]) counterActions {
			return counterActions{
				Inc: func(by int) {
					ctrl.Mutate(func(s *counterState) { s.Count += by })
				},
			}
		},
	)
	doubledFlow := flow.Derived(counterFlow, func(s counterState) int {
		return s.Count * 2
	})

	shell := router.LayoutEntry{
		Key: "Shell",
		Factory: func(ctx *goxrt.Context) goxrt.Component {
			doubled := doubledFlow.Use(ctx)
			return &funcComp{fn: func(w io.Writer) error {
				doubled.Sync()
				if _, err := fmt.Fprintf(w, "<header>doubled=%d</header>", doubled.Data); err != nil {
					return err
				}
				return router.NewOutlet(ctx).Render(w)
			}}
		},
	}

	tree := router.NewTree()
	if err := tree.Add("/", func(ctx *goxrt.Context, _ *router.Nav, _ router.Params) (goxrt.Component, bool) {
		counter := counterFlow.Use(ctx)
		ctx.RegisterHandler("inc", func(_ []any) {
			counter.Actions.Inc(2)
		})
		return &funcComp{fn: func(w io.Writer) error {
			counter.Sync()
			_, err := fmt.Fprintf(w, "<main>count=%d</main>", counter.Data.Count)
			return err
		}}, true
	}, router.WithLayouts(shell)); err != nil {
		t.Fatalf("add route: %v", err)
	}

	h1, err := router.MountTestRouter(tree, "/", nil)
	if err != nil {
		t.Fatalf("mount router 1: %v", err)
	}
	h2, err := router.MountTestRouter(tree, "/", nil)
	if err != nil {
		t.Fatalf("mount router 2: %v", err)
	}

	if !strings.Contains(h1.RenderedHTML(), "count=1") || !strings.Contains(h1.RenderedHTML(), "doubled=2") {
		t.Fatalf("unexpected initial HTML for session 1: %s", h1.RenderedHTML())
	}
	if !strings.Contains(h2.RenderedHTML(), "count=1") || !strings.Contains(h2.RenderedHTML(), "doubled=2") {
		t.Fatalf("unexpected initial HTML for session 2: %s", h2.RenderedHTML())
	}

	ok, err := h1.Dispatch("inc")
	if err != nil || !ok {
		t.Fatalf("dispatch inc: ok=%v err=%v", ok, err)
	}

	if !strings.Contains(h1.RenderedHTML(), "count=3") || !strings.Contains(h1.RenderedHTML(), "doubled=6") {
		t.Fatalf("expected updated sibling state in session 1, got: %s", h1.RenderedHTML())
	}

	if err := h2.Render(); err != nil {
		t.Fatalf("render router 2: %v", err)
	}
	if !strings.Contains(h2.RenderedHTML(), "count=1") || !strings.Contains(h2.RenderedHTML(), "doubled=2") {
		t.Fatalf("expected session 2 to stay isolated, got: %s", h2.RenderedHTML())
	}
}

func TestMountTestSessions_DefineSharedPropagates(t *testing.T) {
	shared := flow.DefineShared("integration_shared", 0)

	var d1, d2 atomic.Int32
	var afterMutateD1 atomic.Int32
	var ctx1, ctx2 *goxrt.Context

	mountSession := func(counter *atomic.Int32, outCtx **goxrt.Context, recordAfterMutate bool) (*goxrt.Harness, error) {
		return goxrt.MountTestComponent(func(ctx *goxrt.Context) goxrt.Component {
			*outCtx = ctx
			ctx.OnDirty = func() { counter.Add(1) }

			h := shared.Use(ctx)
			return &funcComp{fn: func(w io.Writer) error {
				h.Sync()
				ctx.RegisterHandler("bump", func(_ []any) {
					h.Ctrl.Mutate(func(v *int) { *v += 5 })
					if recordAfterMutate {
						afterMutateD1.Store(counter.Load())
					}
				})
				_, err := fmt.Fprintf(w, "<div>shared=%d</div>", h.Data)
				return err
			}}
		}, nil)
	}

	s1, err := mountSession(&d1, &ctx1, true)
	if err != nil {
		t.Fatalf("mount session 1: %v", err)
	}
	t.Cleanup(func() { shared.Unsubscribe(ctx1) })

	s2, err := mountSession(&d2, &ctx2, false)
	if err != nil {
		t.Fatalf("mount session 2: %v", err)
	}
	t.Cleanup(func() { shared.Unsubscribe(ctx2) })

	if !strings.Contains(s1.RenderedHTML(), "shared=0") || !strings.Contains(s2.RenderedHTML(), "shared=0") {
		t.Fatalf("unexpected initial HTML: s1=%s s2=%s", s1.RenderedHTML(), s2.RenderedHTML())
	}

	ok, err := s1.Dispatch("bump")
	if err != nil || !ok {
		t.Fatalf("dispatch bump on session 1: ok=%v err=%v", ok, err)
	}

	if afterMutateD1.Load() != 1 || d2.Load() != 1 {
		t.Fatalf("expected OnDirty fan-out to both sessions, got d1=%d d2=%d", afterMutateD1.Load(), d2.Load())
	}
	if !strings.Contains(s1.RenderedHTML(), "shared=5") {
		t.Fatalf("expected session 1 HTML to show shared=5, got: %s", s1.RenderedHTML())
	}

	if err := s2.Render(); err != nil {
		t.Fatalf("render session 2: %v", err)
	}
	if !strings.Contains(s2.RenderedHTML(), "shared=5") {
		t.Fatalf("expected session 2 HTML to show shared=5, got: %s", s2.RenderedHTML())
	}
}

func TestMountTestComponent_BatchCoalescesRenders(t *testing.T) {
	flowA := flow.Define("integration_batch_a", 0)
	flowB := flow.Define("integration_batch_b", 0)

	var dirtyCount atomic.Int32
	var afterBatchDirty atomic.Int32
	var renderCount atomic.Int32

	h, err := goxrt.MountTestComponent(func(ctx *goxrt.Context) goxrt.Component {
		ctx.OnDirty = func() { dirtyCount.Add(1) }
		ha := flowA.Use(ctx)
		hb := flowB.Use(ctx)

		return &funcComp{fn: func(w io.Writer) error {
			renderCount.Add(1)
			ha.Sync()
			hb.Sync()
			ctx.RegisterHandler("batch-update", func(_ []any) {
				flow.Batch(ctx, func() {
					ha.Ctrl.Set(1)
					hb.Ctrl.Set(2)
					ha.Ctrl.Batch(func() {
						ha.Ctrl.Set(3)
						hb.Ctrl.Set(4)
					})
					if dirtyCount.Load() != 0 {
						t.Errorf("expected 0 OnDirty calls mid-batch, got %d", dirtyCount.Load())
					}
				})
				afterBatchDirty.Store(dirtyCount.Load())
			})
			_, err := fmt.Fprintf(w, "<div>a=%d b=%d</div>", ha.Data, hb.Data)
			return err
		}}
	}, nil)
	if err != nil {
		t.Fatalf("mount batch component: %v", err)
	}

	rendersBefore := renderCount.Load()

	ok, err := h.Dispatch("batch-update")
	if err != nil || !ok {
		t.Fatalf("dispatch batch-update: ok=%v err=%v", ok, err)
	}

	if afterBatchDirty.Load() != 1 {
		t.Fatalf("expected exactly 1 OnDirty flush from batch, got %d", afterBatchDirty.Load())
	}
	if got := renderCount.Load() - rendersBefore; got != 1 {
		t.Fatalf("expected 1 coalesced render after dispatch, got %d", got)
	}
	if !strings.Contains(h.RenderedHTML(), "a=3 b=4") {
		t.Fatalf("expected batched HTML 'a=3 b=4', got: %s", h.RenderedHTML())
	}
}
