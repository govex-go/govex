package server

import (
	"context"
	"testing"
	"time"
)

func newBridgeTestSession() *wsSession {
	ctx, cancel := context.WithCancel(context.Background())
	return &wsSession{
		ws:      &wsConn{conn: &discardConn{}},
		ctx:     ctx,
		cancel:  cancel,
		pending: make(map[string]chan jsEvalResult),
	}
}

// resolveWithin runs resolvePending for each frame on its own goroutine, as the
// WebSocket read loop does, and fails if the calls do not all return in time.
func resolveWithin(t *testing.T, s *wsSession, id string, frames int) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < frames; i++ {
			s.resolvePending(id, i, "")
		}
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("resolvePending blocked on %d js_result frames for %q; the WebSocket read loop would deadlock", frames, id)
	}
}

// A client can send several js_result frames with the same id before EvalJS has
// read the first result. Only the first may be delivered, and none may block.
func TestResolvePendingDuplicateIDDoesNotBlock(t *testing.T) {
	s := newBridgeTestSession()
	defer s.cancel()

	ch := make(chan jsEvalResult, 1)
	s.pending["js_1"] = ch

	resolveWithin(t, s, "js_1", 3)

	select {
	case res := <-ch:
		if res.val != 0 || res.err != nil {
			t.Fatalf("delivered result = %+v, want the first frame's value 0 and no error", res)
		}
	default:
		t.Fatal("first js_result was not delivered")
	}
	select {
	case res := <-ch:
		t.Fatalf("duplicate js_result was delivered: %+v", res)
	default:
	}

	s.pendingMu.Lock()
	_, still := s.pending["js_1"]
	s.pendingMu.Unlock()
	if still {
		t.Fatal("resolvePending left the resolved id in s.pending")
	}
}

// Once EvalJS has given up, late js_result frames for its id, duplicates
// included, must be dropped without blocking.
func TestResolvePendingAfterEvalJSGaveUp(t *testing.T) {
	s := newBridgeTestSession()

	errCh := make(chan error, 1)
	go func() {
		_, err := s.EvalJS("1", nil)
		errCh <- err
	}()

	deadline := time.Now().Add(2 * time.Second)
	for {
		s.pendingMu.Lock()
		_, ok := s.pending["js_1"]
		s.pendingMu.Unlock()
		if ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("EvalJS did not register its pending id")
		}
		time.Sleep(time.Millisecond)
	}

	s.cancel()
	select {
	case err := <-errCh:
		if err == nil {
			t.Fatal("EvalJS returned no error after the session context was cancelled")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("EvalJS did not return after the session context was cancelled")
	}

	resolveWithin(t, s, "js_1", 3)

	s.pendingMu.Lock()
	n := len(s.pending)
	s.pendingMu.Unlock()
	if n != 0 {
		t.Fatalf("len(s.pending) = %d after EvalJS returned, want 0", n)
	}
}
