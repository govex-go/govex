package router

import (
	"net/url"
	"strings"

	goxrt "github.com/newoxanamerym/GoVex/pkg/runtime"
)

// Nav provides explicit, per-session navigation, route inspection, and document title helpers.
// Components declare `nav *router.Nav` in their signature to receive the active session's navigator.
type Nav struct {
	ctx *goxrt.Context
}

// Use constructs a Nav bound to the given runtime Context.
func Use(ctx *goxrt.Context) *Nav {
	return &Nav{ctx: ctx}
}

// Context returns the underlying runtime Context.
func (n *Nav) Context() *goxrt.Context {
	if n == nil {
		return nil
	}
	return n.ctx
}

// Go navigates to target using history pushState and re-renders the active session.
func (n *Nav) Go(target string) {
	if n == nil || n.ctx == nil {
		return
	}
	n.ctx.Navigate(target, false)
}

// Replace navigates to target using history replaceState and re-renders the active session.
func (n *Nav) Replace(target string) {
	if n == nil || n.ctx == nil {
		return
	}
	n.ctx.Navigate(target, true)
}

// Path returns the normalized current route path (defaults to "/").
func (n *Nav) Path() string {
	if n == nil || n.ctx == nil {
		return "/"
	}
	return normalizePath(n.ctx.CurrentPath())
}

// Query returns the first URL query parameter matching key for the current route.
func (n *Nav) Query(key string) string {
	return n.QueryValues().Get(key)
}

// QueryValues returns parsed URL query parameters for the current route.
func (n *Nav) QueryValues() url.Values {
	if n == nil || n.ctx == nil {
		return url.Values{}
	}
	raw := n.ctx.CurrentRawQuery()
	if raw == "" {
		return url.Values{}
	}
	vals, err := url.ParseQuery(raw)
	if err != nil {
		return url.Values{}
	}
	return vals
}

// IsActive returns true when the current path matches target.
// Root "/" only matches "/" exactly; other targets match exact path or subpaths (`target + "/..."`).
func (n *Nav) IsActive(target string) bool {
	normTarget := targetPath(target)
	cur := n.Path()
	if normTarget == "/" {
		return cur == "/"
	}
	return cur == normTarget || strings.HasPrefix(cur, normTarget+"/")
}

// IsExact returns true only when the current path equals target, never for subpaths.
func (n *Nav) IsExact(target string) bool {
	return n.Path() == targetPath(target)
}

func targetPath(target string) string {
	p, _, _ := strings.Cut(target, "?")
	p, _, _ = strings.Cut(p, "#")
	return normalizePath(p)
}

// SetTitle updates the browser/SSR document title for the current render pass.
func (n *Nav) SetTitle(title string) {
	if n == nil || n.ctx == nil {
		return
	}
	n.ctx.SetTitle(title)
}

// SetMeta sets (or replaces) a <meta name="..."> tag for the current route.
func (n *Nav) SetMeta(name, content string) {
	if n == nil || n.ctx == nil {
		return
	}
	n.ctx.SetMeta(name, content)
}

// SetProperty sets (or replaces) a <meta property="..."> tag such as "og:title".
func (n *Nav) SetProperty(property, content string) {
	if n == nil || n.ctx == nil {
		return
	}
	n.ctx.SetProperty(property, content)
}

// SetCanonical sets (or replaces) the <link rel="canonical"> tag for the current route.
func (n *Nav) SetCanonical(href string) {
	if n == nil || n.ctx == nil {
		return
	}
	n.ctx.SetCanonical(href)
}

// SetHeadHTML appends raw <head> elements for the current route. Matching tags
// from `_app.gox` (same meta name/property or link rel) are replaced.
// Never pass untrusted user input to SetHeadHTML or SetHead; fragment is injected
// as raw HTML into <head> without sanitization.
func (n *Nav) SetHeadHTML(fragment string) {
	if n == nil || n.ctx == nil {
		return
	}
	n.ctx.SetHeadHTML(fragment)
}

// SetHead is an alias for SetHeadHTML.
func (n *Nav) SetHead(fragment string) { n.SetHeadHTML(fragment) }
