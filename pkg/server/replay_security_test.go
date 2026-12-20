package server

import (
	"testing"
	"time"
)

func withClientComponents(t *testing.T, enabled bool) {
	t.Helper()
	prev := hasClientComponents
	hasClientComponents = func() bool { return enabled }
	t.Cleanup(func() { hasClientComponents = prev })
}

func TestReplayRejectedWithoutClientComponents(t *testing.T) {
	withClientComponents(t, false)

	s := &wsSession{
		ws:     &wsConn{limiter: newWSRateLimiter(100, 100)},
		events: make(chan clientMessage, 4),
	}
	msg := clientMessage{
		Type:  "replay",
		Steps: []replayStep{{ID: "evt_1"}},
	}
	if s.enqueueReplay(msg) {
		t.Fatal("expected replay to be rejected when app has no client-side components")
	}
	if got := len(s.events); got != 0 {
		t.Fatalf("expected 0 queued events, got %d", got)
	}
}

func TestReplayChargesRateLimiterProportionally(t *testing.T) {
	withClientComponents(t, true)

	// Burst of 10: after 1 token consumed by ReadText, 9 tokens remain.
	limiter := newWSRateLimiter(1, 10)
	if !limiter.allow() {
		t.Fatal("expected initial allow() to succeed")
	}

	s := &wsSession{
		ws:     &wsConn{limiter: limiter},
		events: make(chan clientMessage, 4),
	}

	// 12 steps require 11 extra tokens (> 9 remaining), so it must be rejected.
	tooLarge := clientMessage{Type: "replay", Steps: make([]replayStep, 12)}
	if s.enqueueReplay(tooLarge) {
		t.Fatal("expected replay exceeding rate-limiter budget to be rejected")
	}
	if len(s.events) != 0 {
		t.Fatalf("expected 0 queued events after rejection, got %d", len(s.events))
	}
	if s.replayed.Load() {
		t.Fatal("rejected replay must not mark session as replayed")
	}

	// 8 steps require 7 extra tokens (<= 9 remaining), so it succeeds and depletes the bucket.
	okMsg := clientMessage{Type: "replay", Steps: make([]replayStep, 8)}
	if !s.enqueueReplay(okMsg) {
		t.Fatal("expected replay within rate-limiter budget to be accepted")
	}
	if len(s.events) != 1 {
		t.Fatalf("expected 1 queued event, got %d", len(s.events))
	}
	// At most ~2 tokens should remain, so charging 5 more must fail.
	if limiter.allowN(5) {
		t.Fatal("expected replay to have depleted rate-limiter tokens proportionally to step count")
	}
}

func TestReplayAllowedAtMostOncePerSession(t *testing.T) {
	withClientComponents(t, true)

	s := &wsSession{
		ws:     &wsConn{limiter: newWSRateLimiter(500, 1000)},
		events: make(chan clientMessage, 4),
	}
	msg := clientMessage{
		Type:  "replay",
		Steps: []replayStep{{ID: "evt_1"}, {ID: "evt_2"}},
	}

	if !s.enqueueReplay(msg) {
		t.Fatal("expected first replay on session to be accepted")
	}
	if s.enqueueReplay(msg) {
		t.Fatal("expected second replay on the same session to be rejected")
	}
	if len(s.events) != 1 {
		t.Fatalf("expected exactly 1 queued replay, got %d", len(s.events))
	}
}

func TestReplayDoesNotBlockOnFullEventQueue(t *testing.T) {
	withClientComponents(t, true)

	s := &wsSession{
		ws:     &wsConn{limiter: newWSRateLimiter(500, 1000)},
		events: make(chan clientMessage, 1),
	}
	// Fill the event queue to simulate backpressure.
	s.events <- clientMessage{Type: "event", ID: "evt_busy"}

	msg := clientMessage{
		Type:  "replay",
		Steps: []replayStep{{ID: "evt_1"}},
	}

	done := make(chan bool, 1)
	go func() {
		done <- s.enqueueReplay(msg)
	}()

	select {
	case accepted := <-done:
		if accepted {
			t.Fatal("expected replay to be dropped when event queue is full")
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("enqueueReplay blocked the read loop under event queue backpressure")
	}

	if s.replayed.Load() {
		t.Fatal("dropped replay under backpressure should not permanently lock out replay")
	}
}
