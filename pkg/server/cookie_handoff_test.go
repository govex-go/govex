package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func newCookieHandoffRequest(method, token, sessionID, origin, fetchSite string) *http.Request {
	r := httptest.NewRequest(method, "http://example.com/_gox/cookie", nil)
	r.Host = "example.com"
	if token != "" {
		r.Header.Set(cookieTokenHeader, token)
	}
	if sessionID != "" {
		r.Header.Set(cookieSessionHeader, sessionID)
	}
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	if fetchSite != "" {
		r.Header.Set("Sec-Fetch-Site", fetchSite)
	}
	return r
}

func TestCookieHandoffRejectsWrongMethod(t *testing.T) {
	a := New("test", nil)
	tok, err := a.cookies.put(http.Cookie{Name: "sid", Value: "abc"}, "tab-1")
	if err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodDelete} {
		rec := httptest.NewRecorder()
		a.handleCookie(rec, newCookieHandoffRequest(method, tok, "tab-1", "http://example.com", "same-origin"))
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s: got status %d, want 405", method, rec.Code)
		}
		if rec.Header().Get("Allow") != http.MethodPost {
			t.Fatalf("%s: Allow header = %q", method, rec.Header().Get("Allow"))
		}
		if len(rec.Result().Cookies()) != 0 {
			t.Fatalf("%s: response set a cookie", method)
		}
	}
}

func TestCookieHandoffSetsCookieOnceWithPost(t *testing.T) {
	a := New("test", nil)
	tok, err := a.cookies.put(http.Cookie{Name: "sid", Value: "abc", Path: "/", HttpOnly: true}, "tab-1")
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	a.handleCookie(rec, newCookieHandoffRequest(http.MethodPost, tok, "tab-1", "", "same-origin"))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204; body %q", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != "sid" || cookies[0].Value != "abc" {
		t.Fatalf("unexpected cookies: %+v", cookies)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control = %q", rec.Header().Get("Cache-Control"))
	}
	// Reusing the same token must fail.
	reuse := httptest.NewRecorder()
	a.handleCookie(reuse, newCookieHandoffRequest(http.MethodPost, tok, "tab-1", "http://example.com", ""))
	if reuse.Code != http.StatusNotFound {
		t.Fatalf("reused token status = %d, want 404", reuse.Code)
	}
}

func TestCookieHandoffRequiresToken(t *testing.T) {
	a := New("test", nil)
	rec := httptest.NewRecorder()
	a.handleCookie(rec, newCookieHandoffRequest(http.MethodPost, "", "tab-1", "http://example.com", ""))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	// A token in the query string is no longer accepted.
	r := httptest.NewRequest(http.MethodPost, "http://example.com/_gox/cookie?t=abc", nil)
	r.Header.Set("Origin", "http://example.com")
	rec = httptest.NewRecorder()
	a.handleCookie(rec, r)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("query token status = %d, want 400", rec.Code)
	}
}

func TestCookieHandoffRejectsExpiredToken(t *testing.T) {
	a := New("test", nil)
	tok, err := a.cookies.put(http.Cookie{Name: "sid", Value: "old"}, "tab-1")
	if err != nil {
		t.Fatal(err)
	}
	a.cookies.mu.Lock()
	entry := a.cookies.entries[tok]
	entry.expiresAt = time.Now().Add(-time.Second)
	a.cookies.entries[tok] = entry
	a.cookies.mu.Unlock()
	rec := httptest.NewRecorder()
	a.handleCookie(rec, newCookieHandoffRequest(http.MethodPost, tok, "tab-1", "http://example.com", ""))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expired token status = %d, want 404", rec.Code)
	}
}

func TestCookieHandoffBindsTokenToSession(t *testing.T) {
	a := New("test", nil)
	tok, err := a.cookies.put(http.Cookie{Name: "sid", Value: "abc"}, "tab-1")
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	a.handleCookie(rec, newCookieHandoffRequest(http.MethodPost, tok, "tab-2", "http://example.com", ""))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("other session status = %d, want 404", rec.Code)
	}
	if len(rec.Result().Cookies()) != 0 {
		t.Fatal("a cookie was set for the wrong session")
	}
	// The real session can still redeem its token after the rejected attempt.
	ok := httptest.NewRecorder()
	a.handleCookie(ok, newCookieHandoffRequest(http.MethodPost, tok, "tab-1", "http://example.com", ""))
	if ok.Code != http.StatusNoContent {
		t.Fatalf("bound session status = %d, want 204", ok.Code)
	}
}

func TestCookieHandoffRejectsCrossOrigin(t *testing.T) {
	a := New("test", nil)
	cases := []struct {
		origin string
		site   string
	}{
		{"http://evil.example", ""},
		{"http://evil.example", "same-origin"},
		{"http://example.com", "cross-site"},
		{"", "cross-site"},
		{"", "same-site"},
		{"", ""},
	}
	for _, tc := range cases {
		tok, err := a.cookies.put(http.Cookie{Name: "sid", Value: "abc"}, "tab-1")
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		a.handleCookie(rec, newCookieHandoffRequest(http.MethodPost, tok, "tab-1", tc.origin, tc.site))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("origin %q site %q: status = %d, want 403", tc.origin, tc.site, rec.Code)
		}
		if len(rec.Result().Cookies()) != 0 {
			t.Fatalf("origin %q site %q: a cookie was set", tc.origin, tc.site)
		}
	}
}
