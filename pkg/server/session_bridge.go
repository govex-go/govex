package server

import (
	"errors"
	"fmt"
	"time"
)

// ExecJS implements goxrt.JSBridge (fire-and-forget @js(...)).
func (s *wsSession) ExecJS(code string, vars map[string]any) {
	s.sendJSON(serverMessage{
		Type: "js_exec",
		Code: code,
		Vars: vars,
	})
}

// EvalJS implements goxrt.JSBridge (synchronous @js[T](...) waiting for browser reply).
func (s *wsSession) EvalJS(code string, vars map[string]any) (any, error) {
	id := fmt.Sprintf("js_%d", s.evalSeq.Add(1))
	ch := make(chan jsEvalResult, 1)

	s.pendingMu.Lock()
	s.pending[id] = ch
	s.pendingMu.Unlock()

	defer func() {
		s.pendingMu.Lock()
		delete(s.pending, id)
		s.pendingMu.Unlock()
	}()

	s.sendJSON(serverMessage{
		Type: "js_eval",
		ID:   id,
		Code: code,
		Vars: vars,
	})

	timer := time.NewTimer(60 * time.Second)
	defer timer.Stop()

	select {
	case res := <-ch:
		return res.val, res.err
	case <-s.ctx.Done():
		return nil, s.ctx.Err()
	case <-timer.C:
		return nil, errors.New("gox: @js eval timed out")
	}
}

// resolvePending runs on the WebSocket read loop, so it must never block: the id
// is removed so a duplicate js_result is ignored, and a result nobody waits for
// any more is dropped.
func (s *wsSession) resolvePending(id string, val any, errMsg string) {
	s.pendingMu.Lock()
	ch, ok := s.pending[id]
	delete(s.pending, id)
	s.pendingMu.Unlock()
	if !ok {
		return
	}
	var err error
	if errMsg != "" {
		err = errors.New(errMsg)
	}
	select {
	case ch <- jsEvalResult{val: val, err: err}:
	default:
	}
}

func (s *wsSession) failAllPending(err error) {
	s.pendingMu.Lock()
	defer s.pendingMu.Unlock()
	for id, ch := range s.pending {
		select {
		case ch <- jsEvalResult{err: err}:
		default:
		}
		delete(s.pending, id)
	}
}
