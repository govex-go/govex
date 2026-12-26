package server

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"strings"
	"unicode/utf8"

	goxrt "github.com/govex-go/govex/pkg/runtime"
)

// requestRender asks the session worker for a render. It never blocks and may be
// called from any goroutine, such as another tab writing a shared flow. Requests
// made before the worker gets to them share one render.
func (s *wsSession) requestRender() {
	select {
	case s.dirtyNotify <- struct{}{}:
	default:
	}
}

func (s *wsSession) renderIfDirty() {
	select {
	case <-s.dirtyNotify:
		s.pushPatch()
	default:
	}
}

func (s *wsSession) setPendingNavigate(target string, replace bool) {
	s.navMu.Lock()
	s.pendingURL = target
	s.pendingReplace = replace
	s.navMu.Unlock()
}

func (s *wsSession) popPendingNavigate() (string, bool) {
	s.navMu.Lock()
	defer s.navMu.Unlock()
	u := s.pendingURL
	rep := s.pendingReplace
	s.pendingURL = ""
	s.pendingReplace = false
	return u, rep
}

// leavesApp reports whether target names a scheme or a host instead of a page of this app.
func leavesApp(target string) bool {
	target = strings.TrimSpace(strings.ReplaceAll(target, "\\", "/")) // As browsers read it
	if strings.HasPrefix(target, "//") {
		return true
	}
	i := strings.IndexAny(target, ":/?#")
	return i > 0 && target[i] == ':'
}

func splitWSPath(raw string) (string, string) {
	if raw == "" {
		return "/", ""
	}
	raw, _, _ = strings.Cut(raw, "#")
	pathPart, queryPart, hasQ := strings.Cut(raw, "?")
	if pathPart == "" {
		pathPart = "/"
	} else if !strings.HasPrefix(pathPart, "/") {
		pathPart = "/" + pathPart
	}
	if !hasQ {
		queryPart = ""
	}
	return pathPart, queryPart
}

// render runs one render pass into w and reports whether the result is usable.
// Callers must hold renderMu.
func (s *wsSession) render(w io.Writer) bool {
	var err error
	ok := s.guard("render", func() {
		s.rtCtx.BeginRender()
		err = s.comp.Render(w)
		s.rtCtx.EndRender()
	})
	if err != nil {
		log.Printf("gox render error: %v", err)
	}
	return ok && err == nil
}

func (s *wsSession) primeRender() {
	s.renderMu.Lock()
	defer s.renderMu.Unlock()

	s.render(io.Discard)
}

func (s *wsSession) pushPatch() {
	s.renderMu.Lock()
	defer s.renderMu.Unlock()

	buf := getRenderBuffer()
	defer putRenderBuffer(buf) // nextHTML below is a copy; sendJSON writes synchronously.
	if !s.render(buf) {
		// The browser keeps the last page that worked.
		s.flushAckLocked()
		return
	}

	nextHTML := strings.ToValidUTF8(buf.String(), "\uFFFD") // JSON cannot carry anything else
	nextCSS := s.rtCtx.CollectedCSS()
	nextTitle := s.app.formatTitle(s.rtCtx.CurrentTitle())
	nextHead := renderHead(s.app.mergedHeadTags(s.rtCtx.CurrentHeadTags()), "")
	navURL, navReplace := s.popPendingNavigate()
	events := s.rtCtx.PopEmittedEvents()
	effects := s.rtCtx.Effects()
	effectsChanged := !equalClientEffects(s.lastEffects, effects)
	var effectsPtr *[]goxrt.ClientEffect
	if effectsChanged {
		cp := make([]goxrt.ClientEffect, len(effects))
		copy(cp, effects)
		effectsPtr = &cp
	}
	curPath := s.rtCtx.CurrentPath()
	isNav := s.lastPath != "" && (curPath != s.lastPath || navURL != "")
	s.lastPath = curPath

	darkVal, darkSet, darkPersist := s.rtCtx.DarkState()
	darkChanged := darkSet && (s.lastDark == nil || *s.lastDark != darkVal)
	var darkPtr *darkPayload
	if darkChanged {
		darkPtr = &darkPayload{Enabled: darkVal, Persist: darkPersist}
		v := darkVal
		s.lastDark = &v
	}

	if s.gen == 0 && s.ssrHash != "" && ssrDigest(nextHTML, nextCSS, nextTitle, nextHead) == s.ssrHash {
		s.gen = 1
		s.lastHTML = nextHTML
		s.lastCSS = nextCSS
		s.lastTitle = nextTitle
		s.lastHead = nextHead
		s.lastEffects = effects
		s.clientSynced = false
		s.recordGenHandlersLocked(s.gen, s.rtCtx.HandlersSnapshot(), false)
		s.sendJSON(serverMessage{
			Type:      "mount",
			Gen:       s.gen,
			Viewport:  s.rtCtx.UsesViewport(),
			TrackDark: s.rtCtx.UsesDark(),
			Dark:      darkPtr,
			Events:    events,
			Effects:   effectsPtr,
			DevTools:  s.buildDevToolsSnapshot(len(nextHTML), len(effects)),
		})
		return
	}

	if nextHTML == s.lastHTML && nextCSS == s.lastCSS && nextTitle == s.lastTitle && nextHead == s.lastHead && navURL == "" && len(events) == 0 && !effectsChanged && !darkChanged {
		s.flushAckLocked()
		return
	}
	if nextHTML != s.lastHTML || s.gen == 0 {
		s.gen++
	}
	s.recordGenHandlersLocked(s.gen, s.rtCtx.HandlersSnapshot(), isNav)
	changed, keep := nextHTML, (*[2]int)(nil)
	if s.partial && s.clientSynced {
		changed, keep = splitPatch(s.lastHTML, nextHTML)
	}
	var parts []patchPart
	if keep != nil && s.parts && len(changed) > minSplit {
		changed, keep, parts = "", nil, diffPage(s.lastHTML, nextHTML)
	}
	s.lastHTML = nextHTML
	s.clientSynced = true

	msg := serverMessage{
		Type:      "patch",
		Ack:       s.lastAckSeq.Load(),
		HTML:      changed,
		Keep:      keep,
		Parts:     parts,
		Gen:       s.gen,
		Nav:       isNav,
		Viewport:  s.rtCtx.UsesViewport(),
		TrackDark: s.rtCtx.UsesDark(),
		Dark:      darkPtr,
		Events:    events,
		Effects:   effectsPtr,
		DevTools:  s.buildDevToolsSnapshot(len(nextHTML), len(effects)),
	}
	s.lastEffects = effects
	if msg.Ack > s.lastSentAck {
		s.lastSentAck = msg.Ack
	}
	if nextCSS != s.lastCSS {
		s.lastCSS = nextCSS
		msg.CSS = &nextCSS
	}
	if nextTitle != s.lastTitle {
		s.lastTitle = nextTitle
		if nextTitle != "" {
			msg.Title = nextTitle
		}
	}
	if nextHead != s.lastHead {
		s.lastHead = nextHead
		msg.Head = &nextHead
	}
	if navURL != "" {
		msg.URL = navURL
		msg.Replace = navReplace
	}

	s.sendJSON(msg)
}

func (s *wsSession) buildDevToolsSnapshot(patchBytes, effectsCount int) *devToolsSnapshot {
	scopes := s.rtCtx.ScopeTimings()
	if scopes == nil {
		return nil
	}
	return &devToolsSnapshot{
		Scopes:     scopes,
		PatchBytes: patchBytes,
		Effects:    effectsCount,
	}
}

func equalClientEffects(a, b []goxrt.ClientEffect) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// minSplit is the shortest changed text worth comparing again tag by tag, to leave out
// what stayed the same between its first and last change.
const minSplit = 64

// splitPatch returns the part of next that differs from prev, and how much of prev
// the browser keeps before and after it. The lengths are in UTF-16 code units, which
// is what JavaScript strings count. keep is nil when next has to be sent whole.
func splitPatch(prev, next string) (changed string, keep *[2]int) {
	if prev == "" {
		return next, nil
	}
	start, end := commonEnds(prev, next)
	return next[start : len(next)-end], &[2]int{utf16Len(next[:start]), utf16Len(next[len(next)-end:])}
}

func runeStartAt(s string, i int) bool { return i == len(s) || utf8.RuneStart(s[i]) }

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		n++
		if r > 0xFFFF {
			n++
		}
	}
	return n
}

func (s *wsSession) sendJSON(msg serverMessage) {
	raw, err := marshalText(msg)
	if err != nil {
		return
	}
	if err := s.ws.WriteText(raw); err != nil {
		s.cancel()
		_ = s.ws.Close()
	}
}

// marshalText is json.Marshal without writing < and > as \u003c and \u003e, which more
// than doubles the size of a patch. That protects JSON placed inside a <script> tag;
// this JSON only ever reaches JSON.parse.
func marshalText(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte{'\n'}), nil
}
