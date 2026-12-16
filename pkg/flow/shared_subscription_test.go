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

func TestNotifySharedBeyondLocalBuffer(t *testing.T) {
	f := DefineShared("counter", 0)
	var calls [12]int
	for i := range calls {
		ctx := goxrt.NewContext()
		ctx.OnDirty = func() {
			calls[i]++
			f.Unsubscribe(ctx)
		}
		f.subscribe(ctx)
	}
	f.notifyShared(nil)
	f.notifyShared(nil)
	for i, n := range calls {
		if n != 1 {
			t.Fatalf("subscriber %d got %d notifications, want 1", i, n)
		}
	}
}

func BenchmarkNotifyShared(b *testing.B) {
	f := DefineShared("counter", 0)
	for i := 0; i < 4; i++ {
		f.subscribe(goxrt.NewContext())
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		f.notifyShared(nil)
	}
}
