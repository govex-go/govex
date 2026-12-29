package server

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strings"
	"sync"
	"time"
)

const cookieHandoffTTL = 30 * time.Second

const (
	cookieTokenHeader   = "X-GoVex-Cookie-Token"
	cookieSessionHeader = "X-GoVex-Session"
)

type pendingCookieEntry struct {
	cookie    http.Cookie
	sessionID string
	expiresAt time.Time
}

type cookieStore struct {
	mu      sync.Mutex
	entries map[string]pendingCookieEntry
}

func (s *cookieStore) put(c http.Cookie, sessionID string) (string, error) {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	token := hex.EncodeToString(buf[:])
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.entries == nil {
		s.entries = make(map[string]pendingCookieEntry)
	}
	// Prune expired entries opportunistically.
	for k, v := range s.entries {
		if now.After(v.expiresAt) {
			delete(s.entries, k)
		}
	}
	s.entries[token] = pendingCookieEntry{
		cookie:    c,
		sessionID: sessionID,
		expiresAt: now.Add(cookieHandoffTTL),
	}
	return token, nil
}

func (s *cookieStore) take(token, sessionID string) (http.Cookie, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.entries[token]
	if !ok {
		return http.Cookie{}, false
	}
	if entry.sessionID != sessionID {
		return http.Cookie{}, false
	}
	delete(s.entries, token)
	if time.Now().After(entry.expiresAt) {
		return http.Cookie{}, false
	}
	return entry.cookie, true
}

// cookieHandoffOriginAllowed requires evidence that the handoff request comes
// from the same origin as the page: a Sec-Fetch-Site of same-origin or a
// matching Origin header, and never a cross-site value in either.
func (a *App) cookieHandoffOriginAllowed(r *http.Request) bool {
	site := strings.TrimSpace(r.Header.Get("Sec-Fetch-Site"))
	if site != "" && !strings.EqualFold(site, "same-origin") {
		return false
	}
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin != "" {
		if !a.checkSameOrigin(r) {
			return false
		}
	}
	return origin != "" || strings.EqualFold(site, "same-origin")
}

func (a *App) handleCookie(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !a.cookieHandoffOriginAllowed(r) {
		http.Error(w, "cross-origin cookie handoff rejected", http.StatusForbidden)
		return
	}
	token := r.Header.Get(cookieTokenHeader)
	if token == "" {
		http.Error(w, "missing token", http.StatusBadRequest)
		return
	}
	sessionID := r.Header.Get(cookieSessionHeader)
	c, ok := a.cookies.take(token, sessionID)
	if !ok {
		http.Error(w, "invalid or expired token", http.StatusNotFound)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	http.SetCookie(w, &c)
	w.WriteHeader(http.StatusNoContent)
}
