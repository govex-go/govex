package server

func (s *wsSession) recordAck(seq uint64) {
	if seq == 0 {
		return
	}
	for {
		cur := s.lastAckSeq.Load()
		if seq <= cur {
			return
		}
		if s.lastAckSeq.CompareAndSwap(cur, seq) {
			return
		}
	}
}

func (s *wsSession) coalesceBind(msg clientMessage) {
	s.bindMu.Lock()
	if s.pendingBinds == nil {
		s.pendingBinds = make(map[string]string, len(msg.Binds))
	}
	for k, v := range msg.Binds {
		s.pendingBinds[k] = v
	}
	if msg.Seq > s.pendingBindSeq {
		s.pendingBindSeq = msg.Seq
	}
	s.bindMu.Unlock()

	select {
	case s.bindNotify <- struct{}{}:
	default:
	}
}

func (s *wsSession) flushPendingBinds() {
	s.bindMu.Lock()
	binds := s.pendingBinds
	seq := s.pendingBindSeq
	s.pendingBinds = nil
	s.pendingBindSeq = 0
	s.bindMu.Unlock()

	if len(binds) == 0 && seq == 0 {
		return
	}
	s.applyBinds(binds)

	if seq > s.workerAppliedSeq {
		s.workerAppliedSeq = seq
	}
	s.recordAck(seq)
	s.pushPatch()
}

func (s *wsSession) handleEvent(msg clientMessage) {
	if msg.Type == "navigate" {
		p, q := splitWSPath(msg.Path)
		s.rtCtx.SetLocation(p, q)
		s.recordAck(msg.Seq)
		s.pushPatch()
		return
	}
	if msg.Type == "bind" {
		if msg.Seq > 0 && msg.Seq <= s.workerAppliedSeq {
			return
		}
		s.applyBinds(msg.Binds)
		if msg.Seq > s.workerAppliedSeq {
			s.workerAppliedSeq = msg.Seq
		}
		s.recordAck(msg.Seq)
		s.pushPatch()
		return
	}

	if msg.Type == "replay" {
		s.replay(msg.Steps)
		return
	}

	var unapplied map[string]string
	if msg.Seq == 0 || msg.Seq > s.workerAppliedSeq {
		unapplied = s.applyBinds(msg.Binds)
	}

	if msg.Seq > s.workerAppliedSeq {
		s.workerAppliedSeq = msg.Seq
	}

	if msg.Type == "recover" {
		// Only inputs rendered in the latest pass accept binds. A recovered value can reveal another bound
		// input (e.g. a checkbox gating a field), so re-render and retry until no further bind applies.
		for len(unapplied) > 0 {
			s.primeRender()
			next := s.applyBinds(unapplied)
			if len(next) == len(unapplied) {
				break
			}
			unapplied = next
		}
		s.recordAck(msg.Seq)
		s.pushPatch()
		return
	}

	var args []any
	if msg.Value != nil {
		args = []any{msg.Value}
	}
	// Acknowledge even if the handler panics, so the button that was clicked does not
	// stay pending. The page is rendered either way: the handler may have changed
	// state before it failed.
	dispatched := false
	s.rtCtx.Batch(func() {
		// Dispatch against the current render when generations match (or legacy Gen==0),
		// otherwise look up the handler from the bounded recent-generation history so
		// rapid clicks sent before a patch arrives still run the button the user saw.
		if msg.Gen == 0 || msg.Gen == s.gen {
			ok := s.guard("event handler", func() {
				dispatched = s.rtCtx.Dispatch(msg.ID, args)
			})
			if !ok {
				dispatched = true
				s.rtCtx.MarkDirty()
			}
		} else if fn, ok := s.lookupHandlerForGen(msg.Gen, msg.ID); ok {
			dispatched = true
			s.guard("event handler", func() {
				fn(args)
			})
			s.rtCtx.MarkDirty()
		}
		s.recordAck(msg.Seq)
	})
	if !dispatched {
		s.flushAck()
	}
}

func (s *wsSession) recordGenHandlersLocked(gen int64, handlers map[string]func(args []any), reset bool) {
	if reset {
		s.genHandlers = nil
	}
	if len(handlers) == 0 {
		return
	}
	if n := len(s.genHandlers); n > 0 && s.genHandlers[n-1].gen == gen {
		s.genHandlers[n-1].handlers = handlers
		return
	}
	s.genHandlers = append(s.genHandlers, genHandlerEntry{gen: gen, handlers: handlers})
	if len(s.genHandlers) > maxHandlerGenerations {
		copy(s.genHandlers, s.genHandlers[len(s.genHandlers)-maxHandlerGenerations:])
		s.genHandlers = s.genHandlers[:maxHandlerGenerations]
	}
}

func (s *wsSession) lookupHandlerForGen(gen int64, id string) (func(args []any), bool) {
	s.renderMu.Lock()
	defer s.renderMu.Unlock()
	for i := len(s.genHandlers) - 1; i >= 0; i-- {
		if s.genHandlers[i].gen == gen {
			fn, ok := s.genHandlers[i].handlers[id]
			return fn, ok
		}
	}
	return nil, false
}

// maxReplaySteps bounds the work one message can ask for. client.js keeps to it too.
const maxReplaySteps = 500

// replayStep is one event a component handled in the browser.
type replayStep struct {
	Binds map[string]string `json:"binds"`
	ID    string            `json:"id"`
	Value any               `json:"value"`
}

// replay brings a component that ran in the browser to the same state on the server, by
// repeating what the visitor did. The browser asks for it when it reaches something it
// cannot do exactly like Go, and from then on the component runs here.
func (s *wsSession) replay(steps []replayStep) {
	if len(steps) > maxReplaySteps {
		steps = steps[:maxReplaySteps]
	}
	s.rtCtx.Batch(func() {
		for i, step := range steps {
			if i > 0 {
				s.primeRender() // Each step meets the handlers the one before left
			}
			s.applyBinds(step.Binds)
			if step.ID == "" {
				continue
			}
			var args []any
			if step.Value != nil {
				args = []any{step.Value}
			}
			if !s.guard("event handler", func() { s.rtCtx.Dispatch(step.ID, args) }) {
				break
			}
		}
		s.rtCtx.MarkDirty()
	})
}

func (s *wsSession) flushAck() {
	s.renderMu.Lock()
	defer s.renderMu.Unlock()
	s.flushAckLocked()
}

func (s *wsSession) flushAckLocked() {
	ack := s.lastAckSeq.Load()
	if ack == 0 || ack <= s.lastSentAck {
		return
	}
	s.lastSentAck = ack
	s.sendJSON(serverMessage{
		Type: "ack",
		Ack:  ack,
	})
}

// applyBinds sets each bound field whose input was rendered in the latest pass and returns the binds
// that were rejected.
func (s *wsSession) applyBinds(binds map[string]string) map[string]string {
	s.renderMu.Lock()
	defer s.renderMu.Unlock()
	var rejected map[string]string
	for k, v := range binds {
		applied := true
		s.guard("input binding", func() { applied = s.rtCtx.SetBind(k, v) })
		if !applied {
			if rejected == nil {
				rejected = make(map[string]string)
			}
			rejected[k] = v
		}
	}
	return rejected
}
