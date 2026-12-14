package flow

import (
	"context"
	"testing"
	"time"

	goxrt "github.com/newoxanamerym/GoVex/pkg/runtime"
)

// afterFuncContext lets the test observe cleanup registration without counting
// all the other goroutines in the test process.
type afterFuncContext struct {
	context.Context
	registered int
	stopped    int
}

func (c *afterFuncContext) Value(any) any { return nil }

func (c *afterFuncContext) AfterFunc(func()) func() bool {
	c.registered++
	return func() bool {
		c.stopped++
		return true
	}
}

func TestSharedFlowRegistersOneCancellationHook(t *testing.T) {
	req, cancel := context.WithCancel(context.Background())
	defer cancel()
	tracked := &afterFuncContext{Context: req}
	ctx := goxrt.NewContext()
	ctx.ReqCtx = tracked
	f := DefineShared("counter", 0)

	f.Use(ctx)
	f.Use(ctx)
	if tracked.registered != 1 {
		t.Fatalf("registered %d cleanup hooks, want 1", tracked.registered)
	}
	f.Unsubscribe(ctx)
	f.Unsubscribe(ctx)
	if tracked.stopped != 1 {
		t.Fatalf("stopped %d cleanup hooks, want 1", tracked.stopped)
	}
}

func TestSharedFlowRemovesCancelledSubscriber(t *testing.T) {
	req, cancel := context.WithCancel(context.Background())
	defer cancel()
	ctx := goxrt.NewContext()
	ctx.ReqCtx = req
	f := DefineShared("counter", 0)
	f.Use(ctx)
	cancel()

	deadline := time.After(time.Second)
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for {
		f.mu.RLock()
		_, present := f.subs[ctx]
		f.mu.RUnlock()
		if !present {
			return
		}
		select {
		case <-tick.C:
		case <-deadline:
			t.Fatal("cancelled session is still subscribed")
		}
	}
}
