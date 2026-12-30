package router

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"sort"
	"strings"

	goxrt "github.com/govex-go/govex/pkg/runtime"
)

// Params holds extracted dynamic route parameters (e.g. "id" from "/projects/{id}").
type Params map[string]string

// GuardFunc runs before rendering a matched route. Returning ok=false redirects to redirect (or "/").
type GuardFunc func(ctx context.Context) (redirect string, ok bool)

// LayoutEntry identifies a persistent layout wrapper component in a route's layout chain.
// When KeepAlive > 0, up to KeepAlive child pages remain mounted (LRU) while this layout stays mounted.
type LayoutEntry struct {
	Key       string
	KeepAlive int
	Factory   func(ctx *goxrt.Context) goxrt.Component
}

// PageFactory builds the leaf component for a matched route and reports whether params were valid.
// Returning ok=false triggers a 404 fallback (e.g. when a typed `{id}` int param fails parsing).
type PageFactory func(ctx *goxrt.Context, nav *Nav, params Params) (goxrt.Component, bool)

type routeConfig struct {
	layouts []LayoutEntry
	guards  []GuardFunc
}

// RouteOption configures layouts or guards attached to a route or mounted sub-router.
type RouteOption func(*routeConfig)

// WithLayouts attaches outer-to-inner persistent layout wrappers to a route.
func WithLayouts(layouts ...LayoutEntry) RouteOption {
	return func(cfg *routeConfig) {
		for _, l := range layouts {
			if l.Factory != nil {
				cfg.layouts = append(cfg.layouts, l)
			}
		}
	}
}

// WithGuards attaches route guard functions executed in order before rendering.
func WithGuards(guards ...GuardFunc) RouteOption {
	return func(cfg *routeConfig) {
		for _, g := range guards {
			if g != nil {
				cfg.guards = append(cfg.guards, g)
			}
		}
	}
}

// MatchResult describes the result of looking up a path in a radix router Tree.
type MatchResult struct {
	Matched    bool
	Pattern    string
	Params     Params
	Page       PageFactory
	Layouts    []LayoutEntry
	Guards     []GuardFunc
	RedirectTo string
}

type node struct {
	staticChildren map[string]*node
	paramChild     *node
	paramName      string
	catchAllChild  *node
	catchAllName   string

	hasRoute   bool
	pattern    string
	page       PageFactory
	layouts    []LayoutEntry
	guards     []GuardFunc
	redirectTo string
}

type routeRecord struct {
	pattern    string
	page       PageFactory
	layouts    []LayoutEntry
	guards     []GuardFunc
	redirectTo string
}

// Tree is a stdlib-only segment radix-tree router with static > {param} > {path...} precedence.
type Tree struct {
	root            *node
	records         []routeRecord
	notFoundPage    PageFactory
	notFoundLayouts []LayoutEntry
}

// NewTree creates an empty radix-tree router.
func NewTree() *Tree {
	return &Tree{
		root: &node{staticChildren: make(map[string]*node)},
	}
}

// Add registers a route pattern (supporting static segments, `{param}`, and trailing `{rest...}`).
func (t *Tree) Add(pattern string, page PageFactory, opts ...RouteOption) error {
	if page == nil {
		return fmt.Errorf("router: route %q has nil page factory", pattern)
	}
	var cfg routeConfig
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	norm := normalizePath(pattern)
	if err := t.insert(norm, routeRecord{
		pattern: norm,
		page:    page,
		layouts: cfg.layouts,
		guards:  cfg.guards,
	}); err != nil {
		return err
	}
	return nil
}

// Redirect registers a redirect from one path pattern to a destination path.
func (t *Tree) Redirect(from, to string) error {
	if to == "" {
		return fmt.Errorf("router: redirect %q has empty target", from)
	}
	norm := normalizePath(from)
	return t.insert(norm, routeRecord{
		pattern:    norm,
		redirectTo: to,
	})
}

// NotFound sets the fallback 404 component and optional wrapping layouts.
func (t *Tree) NotFound(page PageFactory, layouts ...LayoutEntry) {
	t.notFoundPage = page
	t.notFoundLayouts = append([]LayoutEntry(nil), layouts...)
}

// Mount attaches all routes and redirects from sub under prefix, prepending opts' layouts and guards.
func (t *Tree) Mount(prefix string, sub *Tree, opts ...RouteOption) error {
	if sub == nil {
		return fmt.Errorf("router: mount %q has nil sub-router", prefix)
	}
	var cfg routeConfig
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	for _, rec := range sub.records {
		joined := joinPaths(prefix, rec.pattern)
		if rec.redirectTo != "" {
			dest := rec.redirectTo
			if strings.HasPrefix(dest, "/") && !strings.HasPrefix(dest, "//") {
				// Keep absolute redirect targets as declared unless relative
			}
			if err := t.insert(joined, routeRecord{
				pattern:    joined,
				redirectTo: dest,
			}); err != nil {
				return err
			}
			continue
		}
		combinedLayouts := make([]LayoutEntry, 0, len(cfg.layouts)+len(rec.layouts))
		combinedLayouts = append(combinedLayouts, cfg.layouts...)
		combinedLayouts = append(combinedLayouts, rec.layouts...)
		combinedGuards := make([]GuardFunc, 0, len(cfg.guards)+len(rec.guards))
		combinedGuards = append(combinedGuards, cfg.guards...)
		combinedGuards = append(combinedGuards, rec.guards...)
		if err := t.insert(joined, routeRecord{
			pattern: joined,
			page:    rec.page,
			layouts: combinedLayouts,
			guards:  combinedGuards,
		}); err != nil {
			return err
		}
	}
	return nil
}

func (t *Tree) insert(pattern string, rec routeRecord) error {
	segs := splitSegments(pattern)
	// Reject invalid catch-alls before creating nodes that would reserve
	// parameter names even though the route was never registered.
	for i, seg := range segs {
		if _, catchAll, ok := parseParamSegment(seg); ok && catchAll && i != len(segs)-1 {
			return fmt.Errorf("router: catch-all segment %q must be the final segment in %q", seg, pattern)
		}
	}
	cur := t.root
	for _, seg := range segs {
		if name, isCatchAll, ok := parseParamSegment(seg); ok {
			if isCatchAll {
				if cur.catchAllChild == nil {
					cur.catchAllChild = &node{staticChildren: make(map[string]*node)}
					cur.catchAllName = name
				} else if cur.catchAllName != name {
					return fmt.Errorf("router: conflicting catch-all parameter names %q vs %q in %q", cur.catchAllName, name, pattern)
				}
				cur = cur.catchAllChild
			} else {
				if cur.paramChild == nil {
					cur.paramChild = &node{staticChildren: make(map[string]*node)}
					cur.paramName = name
				} else if cur.paramName != name {
					return fmt.Errorf("router: conflicting parameter names {%s} vs {%s} in %q", cur.paramName, name, pattern)
				}
				cur = cur.paramChild
			}
			continue
		}

		if cur.staticChildren == nil {
			cur.staticChildren = make(map[string]*node)
		}
		next := cur.staticChildren[seg]
		if next == nil {
			next = &node{staticChildren: make(map[string]*node)}
			cur.staticChildren[seg] = next
		}
		cur = next
	}

	if cur.hasRoute {
		return fmt.Errorf("router: duplicate route %q", pattern)
	}
	cur.hasRoute = true
	cur.pattern = rec.pattern
	cur.page = rec.page
	cur.layouts = rec.layouts
	cur.guards = rec.guards
	cur.redirectTo = rec.redirectTo
	t.records = append(t.records, rec)
	return nil
}

// Match resolves rawPath against the radix tree with precedence: static > {param} > {path...}.
// Params is nil when the matched route captures no parameters.
func (t *Tree) Match(rawPath string) MatchResult {
	clean, _, _ := strings.Cut(rawPath, "?")
	clean, _, _ = strings.Cut(clean, "#")
	norm := normalizePath(clean)

	var captured paramCaptures
	matched, count := matchNode(t.root, strings.TrimPrefix(norm, "/"), &captured, 0)
	if matched == nil || !matched.hasRoute {
		return MatchResult{
			Matched: false,
			Page:    t.notFoundPage,
			Layouts: t.notFoundLayouts,
		}
	}
	var params Params
	if count > 0 {
		params = make(Params, count)
		for _, c := range captured.inline[:min(count, len(captured.inline))] {
			params[c.name] = c.value
		}
		for _, c := range captured.overflow {
			params[c.name] = c.value
		}
	}
	return MatchResult{
		Matched:    true,
		Pattern:    matched.pattern,
		Params:     params,
		Page:       matched.page,
		Layouts:    matched.layouts,
		Guards:     matched.guards,
		RedirectTo: matched.redirectTo,
	}
}

type paramCapture struct {
	name, value string
}

type paramCaptures struct {
	inline   [4]paramCapture
	overflow []paramCapture
}

// Captures are written only as a successful match unwinds. The deepest
// capture comes first, so we can size any overflow exactly once.
func (c *paramCaptures) set(i int, name, value string) {
	if i < len(c.inline) {
		c.inline[i] = paramCapture{name, value}
		return
	}
	i -= len(c.inline)
	if c.overflow == nil {
		c.overflow = make([]paramCapture, i+1)
	}
	c.overflow[i] = paramCapture{name, value}
}

// matchNode matches rest, the remaining normalized path without a leading slash
// (segments separated by single slashes, "" once every segment is consumed).
func matchNode(cur *node, rest string, caps *paramCaptures, depth int) (*node, int) {
	if cur == nil {
		return nil, 0
	}
	if rest == "" {
		if cur.hasRoute {
			return cur, depth
		}
		// Match empty catch-all (e.g. "/docs" matching "/docs/{path...}")
		if cur.catchAllChild != nil && cur.catchAllChild.hasRoute {
			caps.set(depth, cur.catchAllName, "")
			return cur.catchAllChild, depth + 1
		}
		return nil, 0
	}

	seg, next := rest, ""
	if i := strings.IndexByte(rest, '/'); i >= 0 {
		seg, next = rest[:i], rest[i+1:]
	}
	// 1. Static match
	if child, ok := cur.staticChildren[seg]; ok {
		if found, count := matchNode(child, next, caps, depth); found != nil {
			return found, count
		}
	}
	// 2. Single-segment parameter match
	if cur.paramChild != nil {
		if found, count := matchNode(cur.paramChild, next, caps, depth+1); found != nil {
			caps.set(depth, cur.paramName, seg)
			return found, count
		}
	}
	// 3. Catch-all wildcard match
	if cur.catchAllChild != nil && cur.catchAllChild.hasRoute {
		caps.set(depth, cur.catchAllName, rest)
		return cur.catchAllChild, depth + 1
	}
	return nil, 0
}

// RootComponent returns a live goxrt.Component rendering the matched route, layouts, guards, and redirects.
func (t *Tree) RootComponent(ctx *goxrt.Context) goxrt.Component {
	return &routerRootComponent{tree: t, ctx: ctx}
}

type routerRootComponent struct {
	tree        *Tree
	ctx         *goxrt.Context
	lastRouteID string
}

func (r *routerRootComponent) Render(w io.Writer) error {
	const maxRedirects = 8
	var redirectedTo string
	var res MatchResult
	settled := false

	for hop := 0; hop < maxRedirects; hop++ {
		res = r.tree.Match(r.ctx.CurrentPath())

		target, redirecting := r.pendingRedirect(res)
		if !redirecting {
			settled = true
			break
		}
		redirectedTo = target
		if isExternalURL(target) {
			// Leave the router: the browser navigates to the full URL.
			settled = true
			break
		}
		nextPath, nextQuery := splitPathQuery(target)
		r.ctx.SetLocation(nextPath, nextQuery)
	}

	if !settled {
		r.ctx.SetStatus(500)
		return fmt.Errorf("router: redirect loop at %q: still redirecting after %d hops (last target %q)", r.ctx.CurrentPath(), maxRedirects, redirectedTo)
	}

	if redirectedTo != "" && r.ctx.OnNavigate != nil {
		r.ctx.OnNavigate(redirectedTo, true)
	}
	if isExternalURL(redirectedTo) {
		return nil
	}

	if res.Matched && res.Page != nil {
		sig := paramsSignature(res.Params)
		routeID := res.Pattern + "|" + sig
		previousTitle := r.ctx.CurrentTitle()
		if routeID != r.lastRouteID {
			r.ctx.SetTitle("")
		}
		var keepOwnerKey string
		var keepLimit int
		for _, lay := range res.Layouts {
			if lay.KeepAlive > 0 {
				keepOwnerKey = "route:layout:" + lay.Key
				keepLimit = lay.KeepAlive
			}
		}
		pageKey := "route:page:" + res.Pattern
		if keepLimit > 0 && sig != "" {
			pageKey += "|" + sig
		}
		if mounted, ok := r.ctx.TryMountChild(pageKey, sig, func() (goxrt.Component, bool) {
			return res.Page(r.ctx, Use(r.ctx), res.Params)
		}); ok && mounted != nil {
			r.lastRouteID = routeID
			if keepLimit > 0 {
				r.ctx.MarkKeepAlive(pageKey, keepOwnerKey, keepLimit)
			}
			// A page title takes precedence over a layout title.
			pageTitle := r.ctx.CurrentTitle()
			layoutComps := r.mountLayouts(res.Layouts)
			if pageTitle != "" {
				r.ctx.SetTitle(pageTitle)
			}
			registerCompStyles(r.ctx, pageKey, mounted)
			return r.renderChain(w, layoutComps, r.ctx.Scoped(pageKey, mounted))
		}
		// A cached 404 will not run its factory again to set its title.
		r.ctx.SetTitle(previousTitle)
	}

	// Fallback 404
	if r.lastRouteID != "__404__" {
		r.lastRouteID = "__404__"
		r.ctx.SetTitle("")
	}
	r.ctx.SetStatus(404)
	if r.tree.notFoundPage != nil {
		nfLayouts := r.mountLayouts(r.tree.notFoundLayouts)
		nfKey := "route:notfound"
		if mounted, ok := r.ctx.TryMountChild(nfKey, "", func() (goxrt.Component, bool) {
			return r.tree.notFoundPage(r.ctx, Use(r.ctx), nil)
		}); ok && mounted != nil {
			registerCompStyles(r.ctx, nfKey, mounted)
			return r.renderChain(w, nfLayouts, r.ctx.Scoped(nfKey, mounted))
		}
	}

	_, err := io.WriteString(w, "<div><h1>404 Not Found</h1></div>")
	return err
}

// pendingRedirect returns the redirect target for res, from a Redirect entry
// or a failing guard, and whether a redirect is pending.
func (r *routerRootComponent) pendingRedirect(res MatchResult) (string, bool) {
	if res.RedirectTo != "" {
		return res.RedirectTo, true
	}
	if !res.Matched || len(res.Guards) == 0 {
		return "", false
	}
	reqCtx := r.ctx.ReqCtx
	if reqCtx == nil {
		reqCtx = context.Background()
	}
	for _, g := range res.Guards {
		if redir, ok := g(reqCtx); !ok {
			if redir == "" {
				redir = "/"
			}
			return redir, true
		}
	}
	return "", false
}

// isExternalURL reports whether target is an absolute http(s) URL.
func isExternalURL(target string) bool {
	lower := strings.ToLower(target)
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}

func (r *routerRootComponent) mountLayouts(layouts []LayoutEntry) []goxrt.Component {
	if len(layouts) == 0 {
		return nil
	}
	comps := make([]goxrt.Component, 0, len(layouts))
	for _, l := range layouts {
		layoutKey := "route:layout:" + l.Key
		mountedLayout := r.ctx.MountChild(layoutKey, "", func() goxrt.Component {
			return l.Factory(r.ctx)
		})
		registerCompStyles(r.ctx, layoutKey, mountedLayout)
		comps = append(comps, r.ctx.Scoped(layoutKey, mountedLayout))
	}
	return comps
}

func (r *routerRootComponent) renderChain(w io.Writer, layoutComps []goxrt.Component, pageComp goxrt.Component) error {
	if len(layoutComps) == 0 {
		return pageComp.Render(w)
	}
	chain := make([]goxrt.Component, 0, len(layoutComps)+1)
	chain = append(chain, layoutComps...)
	chain = append(chain, pageComp)

	r.ctx.SetOutletChain(chain[1:])
	return chain[0].Render(w)
}

func registerCompStyles(ctx *goxrt.Context, key string, comp goxrt.Component) {
	if ctx == nil || comp == nil {
		return
	}
	if styled, ok := comp.(goxrt.StyledComponent); ok {
		if css := styled.Styles(); css != "" {
			ctx.RegisterStyle("comp-css:"+key, css)
		}
	}
}

func paramsSignature(p Params) string {
	if len(p) == 0 {
		return ""
	}
	keys := make([]string, 0, len(p))
	for k := range p {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for i, k := range keys {
		if i > 0 {
			b.WriteByte('&')
		}
		b.WriteString(url.QueryEscape(k))
		b.WriteByte('=')
		b.WriteString(url.QueryEscape(p[k]))
	}
	return b.String()
}

func normalizePath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" || p == "/" {
		return "/"
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	for strings.Contains(p, "//") {
		p = strings.ReplaceAll(p, "//", "/")
	}
	if len(p) > 1 {
		p = strings.TrimRight(p, "/")
	}
	if p == "" {
		return "/"
	}
	return p
}

func joinPaths(prefix, child string) string {
	np := normalizePath(prefix)
	nc := normalizePath(child)
	if np == "/" {
		return nc
	}
	if nc == "/" {
		return np
	}
	return np + nc
}

func splitSegments(p string) []string {
	if p == "/" || p == "" {
		return nil
	}
	trimmed := strings.Trim(p, "/")
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "/")
}

func parseParamSegment(seg string) (name string, isCatchAll bool, ok bool) {
	if !strings.HasPrefix(seg, "{") || !strings.HasSuffix(seg, "}") {
		return "", false, false
	}
	inner := strings.TrimSpace(seg[1 : len(seg)-1])
	if inner == "" {
		return "", false, false
	}
	if strings.HasSuffix(inner, "...") {
		name = strings.TrimSpace(strings.TrimSuffix(inner, "..."))
		return name, true, name != ""
	}
	return inner, false, true
}

func splitPathQuery(raw string) (string, string) {
	if raw == "" {
		return "/", ""
	}
	raw, _, _ = strings.Cut(raw, "#")
	pathPart, queryPart, hasQ := strings.Cut(raw, "?")
	if !hasQ {
		queryPart = ""
	}
	return normalizePath(pathPart), queryPart
}

// ExtractPatternParams returns all parameter names declared in a route pattern (in order).
func ExtractPatternParams(pattern string) []string {
	var names []string
	for _, seg := range splitSegments(normalizePath(pattern)) {
		if name, _, ok := parseParamSegment(seg); ok {
			names = append(names, name)
		}
	}
	return names
}
