package flow

import (
	"sync"
	"testing"

	goxrt "github.com/newoxanamerym/GoVex/pkg/runtime"
)

// fakeSession stands in for a live WebSocket session: OnUpdate queues callbacks
// for its worker (or refuses them when full) and OnDirty counts render requests.
type fakeSession struct {
	ctx *goxrt.Context

	mu      sync.Mutex
	full    bool
	queued  []func()
	offered int
	dirty   int
}

func newFakeSession(live, full bool) *fakeSession {
	s := &fakeSession{ctx: goxrt.NewContext(), full: full}
	s.ctx.OnDirty = func() {
		s.mu.Lock()
		s.dirty++
		s.mu.Unlock()
	}
	if live {
		s.ctx.OnUpdate = func(fn func()) bool {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.offered++
			if s.full {
				return false
			}
			s.queued = append(s.queued, fn)
			return true
		}
	}
	return s
}

// runWorker does what the session worker does with queued Update callbacks.
func (s *fakeSession) runWorker() {
	s.mu.Lock()
	fns := s.queued
	s.queued = nil
	s.mu.Unlock()
	s.ctx.Batch(func() {
		for _, fn := range fns {
			fn()
		}
		s.ctx.MarkDirty()
	})
}

func (s *fakeSession) counts() (offered, queued, dirty int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.offered, len(s.queued), s.dirty
}

func TestSharedFlowNotifiesOtherSessionsThroughUpdate(t *testing.T) {
	shared := DefineShared("notify_through_update", 0)

	writer := newFakeSession(true, false)
	live := newFakeSession(true, false)
	full := newFakeSession(true, true)
	plain := newFakeSession(false, false)
	for _, s := range []*fakeSession{writer, live, full, plain} {
		shared.Use(s.ctx)
		t.Cleanup(func() { shared.Unsubscribe(s.ctx) })
	}

	h := shared.Use(writer.ctx)
	h.Ctrl.Mutate(func(n *int) { *n++ })

	// The writer is already on its own worker, so it is marked dirty directly.
	if offered, _, dirty := writer.counts(); offered != 0 || dirty != 1 {
		t.Fatalf("writer: got %d updates and %d dirty marks, want 0 and 1", offered, dirty)
	}

	// Another live session is only handed a callback; its worker renders it.
	if offered, queued, dirty := live.counts(); offered != 1 || queued != 1 || dirty != 0 {
		t.Fatalf("live subscriber before its worker ran: got offered=%d queued=%d dirty=%d, want 1, 1, 0", offered, queued, dirty)
	}
	live.runWorker()
	if _, _, dirty := live.counts(); dirty != 1 {
		t.Fatalf("live subscriber after its worker ran: got %d dirty marks, want 1", dirty)
	}

	// A session whose update queue is full still learns about the write.
	if offered, _, dirty := full.counts(); offered != 1 || dirty != 1 {
		t.Fatalf("full subscriber: got %d updates offered and %d dirty marks, want 1 and 1", offered, dirty)
	}

	// Without a session hook (component tests), the subscriber is marked dirty at once.
	if _, _, dirty := plain.counts(); dirty != 1 {
		t.Fatalf("subscriber without a session hook: got %d dirty marks, want 1", dirty)
	}

	if h.Data != 1 {
		t.Fatalf("writer handle: got %d, want 1", h.Data)
	}
}
