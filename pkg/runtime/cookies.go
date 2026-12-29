package runtime

import "net/http"

// SetCookie requests that the server set an HTTP cookie on the client browser.
// Inside a live WebSocket session, GoVex delivers it through a short-lived,
// single-use POST /_gox/cookie HTTP handoff, bound to the tab session, so
// HttpOnly cookies work natively.
func (c *Context) SetCookie(cookie http.Cookie) {
	if c == nil || c.OnSetCookie == nil || cookie.Name == "" {
		return
	}
	c.OnSetCookie(cookie)
}

// ClearCookie expires the named cookie (Path="/", MaxAge=-1, HttpOnly=true).
func (c *Context) ClearCookie(name string) {
	if c == nil || c.OnSetCookie == nil || name == "" {
		return
	}
	c.OnSetCookie(http.Cookie{
		Name:     name,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
	})
}
