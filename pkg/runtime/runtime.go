package runtime

import (
	"context"
	"fmt"
	"hash/fnv"
	"html"
	"io"
	"reflect"
	"strconv"
	"strings"
	"sync"
)

// Component is implemented by every GoX component compiled by Vex.
type Component interface {
	Render(w io.Writer) error
}

// StyledComponent is optionally implemented by components declaring @style(...) or .css imports.
type StyledComponent interface {
	Styles() string
}

// RuleStyle is implemented by styles that compile responsive, pseudo-state, dark-mode,
// or container-query CSS rules into a generated CSS class.
type RuleStyle interface {
	HasRules() bool
	CompileClass() (className string, cssText string)
}

// AtRuleStyle is optionally implemented by styles that emit standalone deduplicated
// CSS at-rules (such as @keyframes) keyed by rule identifier.
type AtRuleStyle interface {
	CompileAtRules() (keys []string, rules []string)
}

// JSBridge executes @js(...) expressions on a connected browser client.
type JSBridge interface {
	ExecJS(code string, vars map[string]any)
	EvalJS(code string, vars map[string]any) (any, error)
}

type childEntry struct {
	comp     Component
	propsSig string
	seen     bool
}

// Context holds per-instance reactivity, event dispatch, child reconciliation, routing, and @js bridge hooks.
type Context struct {
	ReqCtx     context.Context // HTTP/WebSocket request context (carries auth middleware values and cancellation)
	Bridge     JSBridge
	OnDirty    func()
	OnNavigate func(target string, replace bool)
	OnUpdate   func(fn func()) bool // Set by a live session to run Update callbacks on its worker goroutine
	Handlers   map[string]func(args []any)
	Binders    map[string]func(val string)
	Path       string
	RawQuery   string
	Status     int
	PageTitle  string

	mu          sync.Mutex
	evtSeq      int
	children    map[string]*childEntry
	styleRules  map[string]string
	styleOrder  []string
	outletStack []Component
	vault       map[any]any
	scope       string            // Absolute key of the component being constructed or rendered ("" at the root)
	binderScope map[string]string // Scope that registered each binder, so it can be pruned with its component
	batchDepth  int
	batchDirty  bool
}

// NewContext creates a new component runtime context.
func NewContext() *Context {
	return &Context{
		Handlers:   make(map[string]func(args []any)),
		Binders:    make(map[string]func(val string)),
		children:   make(map[string]*childEntry),
		styleRules: make(map[string]string),
	}
}

// BeginRender marks the start of a render pass so unused child instances can be pruned afterward
// and per-render dynamic style rules, event handlers and input binders start fresh.
func (c *Context) BeginRender() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, entry := range c.children {
		entry.seen = false
	}
	c.Handlers = make(map[string]func(args []any))
	c.Binders = make(map[string]func(val string))
	c.styleRules = make(map[string]string)
	c.styleOrder = nil
	c.evtSeq = 0
	c.Status = 0
	c.outletStack = nil
}

// EndRender prunes child component instances that were not rendered in the latest pass (prevents memory leaks).
func (c *Context) EndRender() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, entry := range c.children {
		if !entry.seen {
			delete(c.children, k)
			c.dropBindersLocked(k)
		}
	}
}

func (c *Context) dropBindersLocked(scope string) {
	for name, owner := range c.binderScope {
		if owner == scope {
			delete(c.binderScope, name)
			delete(c.Binders, name)
		}
	}
}

// childKeyLocked qualifies key with the component currently being constructed or rendered, so equal
// keys under different parents never resolve to the same instance.
func (c *Context) childKeyLocked(key string) string {
	if c.scope == "" {
		return key
	}
	return c.scope + "/" + key
}

// withScope runs fn with scope as the active component scope and restores the previous one.
func (c *Context) withScope(scope string, fn func()) {
	c.mu.Lock()
	prev := c.scope
	c.scope = scope
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.scope = prev
		c.mu.Unlock()
	}()
	fn()
}

// RenderChild mounts a child component below the active component and renders it. The child's own
// children and bound inputs are scoped to it, so sibling instances keep independent state.
func (c *Context) RenderChild(w io.Writer, key, propsSig string, factory func() Component) error {
	if c == nil {
		return factory().Render(w)
	}
	c.mu.Lock()
	scope := c.childKeyLocked(key)
	c.mu.Unlock()
	comp := c.MountChild(key, propsSig, factory)
	if comp == nil {
		return nil
	}
	return c.Scoped(scope, comp).Render(w)
}

// Scoped wraps comp so that it renders with scope as its absolute component scope, wherever in the
// tree Render is eventually called (for example from a layout's outlet).
func (c *Context) Scoped(scope string, comp Component) Component {
	if c == nil || comp == nil {
		return comp
	}
	return &scopedComponent{ctx: c, scope: scope, comp: comp}
}

type scopedComponent struct {
	ctx   *Context
	scope string
	comp  Component
}

func (s *scopedComponent) Render(w io.Writer) (err error) {
	s.ctx.withScope(s.scope, func() { err = s.comp.Render(w) })
	return err
}

// MountChild reconciles a child component by key and props signature.
// If an instance already exists at `key` with the same `propsSig`, it is reused (preserving local state
// and avoiding redundant re-initialization). Otherwise a fresh instance is created via factory.
func (c *Context) MountChild(key, propsSig string, factory func() Component) Component {
	comp, _ := c.TryMountChild(key, propsSig, func() (Component, bool) {
		return factory(), true
	})
	return comp
}

// TryMountChild reconciles a child component like MountChild, allowing factory to signal invalid params/props (ok=false).
func (c *Context) TryMountChild(key, propsSig string, factory func() (Component, bool)) (Component, bool) {
	if c == nil {
		return factory()
	}
	c.mu.Lock()
	if c.children == nil {
		c.children = make(map[string]*childEntry)
	}
	key = c.childKeyLocked(key)
	if entry, ok := c.children[key]; ok && entry.propsSig == propsSig {
		entry.seen = true
		comp := entry.comp
		c.mu.Unlock()
		return comp, true
	}
	c.mu.Unlock()

	var comp Component
	var ok bool
	c.withScope(key, func() { comp, ok = factory() })
	if !ok || comp == nil {
		return nil, false
	}

	c.mu.Lock()
	c.children[key] = &childEntry{
		comp:     comp,
		propsSig: propsSig,
		seen:     true,
	}
	c.mu.Unlock()
	return comp, true
}

// ChildCount returns the number of currently mounted child component instances (for metrics/tests).
func (c *Context) ChildCount() int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.children)
}

// HandlerCount returns the number of currently registered event handlers (for metrics/tests).
func (c *Context) HandlerCount() int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.Handlers)
}

// PropsSig builds a deterministic string signature from component prop values.
// Each value is length-prefixed so that ("a", "bc") and ("ab", "c") differ.
func PropsSig(vals ...any) string {
	if len(vals) == 0 {
		return ""
	}
	var b strings.Builder
	for _, v := range vals {
		s := fmt.Sprint(v)
		b.WriteString(strconv.Itoa(len(s)))
		b.WriteByte(':')
		b.WriteString(s)
	}
	return b.String()
}

// BindKey returns the client-side name of a bound state field in the active component. Fields of the
// root component keep their plain name; fields of nested components get a short, stable scope suffix.
func (c *Context) BindKey(name string) string {
	if c == nil {
		return name
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return bindKey(c.scope, name)
}

func bindKey(scope, name string) string {
	if scope == "" {
		return name
	}
	h := fnv.New64a()
	_, _ = io.WriteString(h, scope)
	return name + "@" + strconv.FormatUint(h.Sum64(), 36)
}

// RegisterBinder registers a state setter for an `<input bind={...}>` field rendered in the active pass of the
// active component. Like handlers, binders are cleared by BeginRender, so only inputs present in the latest
// render accept SetBind.
func (c *Context) RegisterBinder(name string, setter func(val string)) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Binders == nil {
		c.Binders = make(map[string]func(val string))
	}
	key := bindKey(c.scope, name)
	c.Binders[key] = setter
	if c.scope != "" {
		if c.binderScope == nil {
			c.binderScope = make(map[string]string)
		}
		c.binderScope[key] = c.scope
	}
}

// SetBind updates a bound state field from client input. name is the field's BindKey; a plain state name
// also works while exactly one mounted component binds it, which keeps tests readable. It returns false
// when no input bound to name was rendered in the latest pass.
func (c *Context) SetBind(name, val string) bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	setter, ok := c.Binders[name]
	if !ok && !strings.Contains(name, "@") {
		matches := 0
		for key, fn := range c.Binders {
			if strings.HasPrefix(key, name+"@") {
				setter = fn
				matches++
			}
		}
		ok = matches == 1
	}
	c.mu.Unlock()
	if !ok {
		return false
	}
	setter(val)
	return true
}

// VaultGetOrCreate returns the per-session instance stored at key, initializing it with factory on first access.
func (c *Context) VaultGetOrCreate(key any, factory func() any) any {
	if c == nil {
		if factory != nil {
			return factory()
		}
		return nil
	}
	c.mu.Lock()
	if c.vault != nil {
		if existing, ok := c.vault[key]; ok {
			c.mu.Unlock()
			return existing
		}
	}
	c.mu.Unlock()

	var created any
	if factory != nil {
		created = factory()
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.vault == nil {
		c.vault = make(map[any]any)
	}
	if existing, ok := c.vault[key]; ok {
		return existing
	}
	c.vault[key] = created
	return created
}

// Batch groups multiple reactive updates inside fn into at most a single OnDirty notification.
func (c *Context) Batch(fn func()) {
	if fn == nil {
		return
	}
	if c == nil {
		fn()
		return
	}
	c.mu.Lock()
	c.batchDepth++
	c.mu.Unlock()

	defer func() {
		c.mu.Lock()
		c.batchDepth--
		var onDirty func()
		if c.batchDepth == 0 && c.batchDirty {
			c.batchDirty = false
			onDirty = c.OnDirty
		}
		c.mu.Unlock()
		if onDirty != nil {
			onDirty()
		}
	}()

	fn()
}

// MarkDirty notifies the runtime that component state changed and a re-render is needed.
func (c *Context) MarkDirty() {
	if c == nil {
		return
	}
	c.mu.Lock()
	if c.batchDepth > 0 {
		c.batchDirty = true
		c.mu.Unlock()
		return
	}
	onDirty := c.OnDirty
	c.mu.Unlock()
	if onDirty != nil {
		onDirty()
	}
}

// Update applies a state change from a background goroutine, such as the end of a
// slow database or API call started by a component, and re-renders once.
//
// In a live WebSocket session, fn is queued and later runs on the session's event
// worker, the goroutine that also runs event handlers, so it never races with them
// or with rendering. Update never blocks, so it may also be called from an event
// handler, from inside another Update's fn or while rendering. It returns true once
// fn is queued, and false without queueing fn when the tab has disconnected
// (ctx.ReqCtx is cancelled) or when too many updates (1024) are already waiting for
// the worker; check ctx.ReqCtx.Err() to tell the two apart. A goroutine started by a
// component should stop when ctx.ReqCtx.Done() closes. A queued fn is dropped if the
// tab disconnects before the worker reaches it.
//
// Queued callbacks run in the order they were queued, and callbacks queued together
// share one re-render. There is no ordering between them and browser events: an
// event that arrives after Update returns may be handled before fn runs. fn runs on
// the session worker like an event handler, so a panic in fn is handled the same
// way as a panic in an event handler.
//
// During server-side rendering the server refuses updates (Update returns false),
// because the page is rendered once; the WebSocket session that follows mounts the
// component again. With no session hook at all, as in component tests, fn runs
// synchronously on the calling goroutine followed by MarkDirty, unless ctx.ReqCtx is
// already cancelled.
//
// fn runs while the session holds its render lock, so keep it short: do slow work,
// including I/O and @js evaluation, before calling Update and only apply its result
// in fn. Event handlers already run on the session worker and can change state
// directly. A nil fn only schedules a re-render.
func (c *Context) Update(fn func()) bool {
	if fn == nil {
		fn = func() {}
	}
	if c == nil {
		fn()
		return true
	}
	c.mu.Lock()
	onUpdate := c.OnUpdate
	c.mu.Unlock()
	if onUpdate != nil {
		return onUpdate(fn)
	}
	if c.ReqCtx != nil && c.ReqCtx.Err() != nil {
		return false
	}
	c.Batch(func() {
		fn()
		c.MarkDirty()
	})
	return true
}

// SetTitle sets the active document title for the current render pass.
// Because rendering is top-down, the deepest / last call wins deterministically.
func (c *Context) SetTitle(title string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.PageTitle = title
	c.mu.Unlock()
}

// CurrentTitle returns the document title recorded during the latest render pass.
func (c *Context) CurrentTitle() string {
	if c == nil {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.PageTitle
}

// SetStatus sets the HTTP status code for the current render pass (e.g. 404).
func (c *Context) SetStatus(code int) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.Status = code
	c.mu.Unlock()
}

// CurrentStatus returns the HTTP status code for the current render pass (defaults to 200).
func (c *Context) CurrentStatus() int {
	if c == nil {
		return 200
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Status == 0 {
		return 200
	}
	return c.Status
}

// SetOutletChain stores the sequence of nested components (sub-layouts followed by leaf page)
// to be consumed sequentially by RenderOutlet calls.
func (c *Context) SetOutletChain(chain []Component) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.outletStack = append([]Component(nil), chain...)
	c.mu.Unlock()
}

// RenderOutlet pops and renders the next nested layout or page component in the outlet chain.
func (c *Context) RenderOutlet(w io.Writer) error {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	if len(c.outletStack) == 0 {
		c.mu.Unlock()
		return nil
	}
	next := c.outletStack[0]
	c.outletStack = c.outletStack[1:]
	c.mu.Unlock()
	if next == nil {
		return nil
	}
	return next.Render(w)
}

// SetLocation updates the active route path and raw query string on ctx.
func (c *Context) SetLocation(pathPart, queryPart string) {
	if c == nil {
		return
	}
	if pathPart == "" {
		pathPart = "/"
	}
	c.mu.Lock()
	c.Path = pathPart
	c.RawQuery = queryPart
	c.mu.Unlock()
}

// CurrentPath returns the active route path (defaults to "/").
func (c *Context) CurrentPath() string {
	if c == nil {
		return "/"
	}
	c.mu.Lock()
	p := c.Path
	c.mu.Unlock()
	if p == "" {
		return "/"
	}
	return p
}

// CurrentRawQuery returns the active raw URL query string.
func (c *Context) CurrentRawQuery() string {
	if c == nil {
		return ""
	}
	c.mu.Lock()
	q := c.RawQuery
	c.mu.Unlock()
	return q
}

// Navigate updates the active route path/query and triggers a re-render (or delegates to OnNavigate).
func (c *Context) Navigate(target string, replace bool) {
	if c == nil {
		return
	}
	if c.OnNavigate != nil {
		c.OnNavigate(target, replace)
		return
	}
	pathPart, queryPart := splitPathAndQuery(target)
	c.mu.Lock()
	c.Path = pathPart
	c.RawQuery = queryPart
	c.mu.Unlock()
	c.MarkDirty()
}

func splitPathAndQuery(raw string) (string, string) {
	if raw == "" {
		return "/", ""
	}
	raw, _, _ = strings.Cut(raw, "#") // Fragments are resolved by the browser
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

// ExecJS dispatches a fire-and-forget @js(...) call to the client browser.
func (c *Context) ExecJS(code string, vars map[string]any) {
	if c != nil && c.Bridge != nil {
		c.Bridge.ExecJS(code, vars)
	}
}

// EvalJS dispatches a typed @js[T](...) call and waits for the client's response.
// Browser return values are treated as untrusted input and safely coerced to T (or zero value on mismatch).
func EvalJS[T any](c *Context, code string, vars map[string]any) T {
	var zero T
	if c == nil || c.Bridge == nil {
		return zero
	}
	res, err := c.Bridge.EvalJS(code, vars)
	if err != nil || res == nil {
		return zero
	}
	if v, ok := res.(T); ok {
		return v
	}
	// Handle JSON number decoding (float64) when Go expects int or int64
	if f, ok := res.(float64); ok {
		switch any(zero).(type) {
		case int:
			return any(int(f)).(T)
		case int64:
			return any(int64(f)).(T)
		}
	}
	return zero
}

// NextEventID allocates a unique, deterministic event handler ID for the active render pass
// across the entire component tree (preventing collisions between parent layouts and children).
func (c *Context) NextEventID() string {
	if c == nil {
		return "evt_0"
	}
	c.mu.Lock()
	c.evtSeq++
	id := "evt_" + strconv.Itoa(c.evtSeq)
	c.mu.Unlock()
	return id
}

// RegisterHandler binds a server-side event handler ID to a callback.
func (c *Context) RegisterHandler(id string, fn func(args []any)) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Handlers == nil {
		c.Handlers = make(map[string]func(args []any))
	}
	c.Handlers[id] = fn
}

// Dispatch invokes a registered server-side handler and triggers a re-render.
func (c *Context) Dispatch(id string, args []any) bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	fn, ok := c.Handlers[id]
	c.mu.Unlock()
	if !ok {
		return false
	}
	fn(args)
	c.MarkDirty()
	return true
}

// HTML is markup that is already safe to send to the browser. `{value}` writes it without escaping,
// so only convert content you produced or sanitized yourself, never raw user input.
type HTML string

// WriteEscaped writes a Go value to w with automatic HTML escaping (anti-XSS).
// Values of type HTML are the one explicit exception and are written as they are.
func WriteEscaped(w io.Writer, val any) error {
	switch v := val.(type) {
	case HTML:
		_, err := io.WriteString(w, string(v))
		return err
	case string:
		_, err := io.WriteString(w, html.EscapeString(v))
		return err
	case int:
		_, err := io.WriteString(w, strconv.Itoa(v))
		return err
	case int64:
		_, err := io.WriteString(w, strconv.FormatInt(v, 10))
		return err
	case bool:
		_, err := io.WriteString(w, strconv.FormatBool(v))
		return err
	case nil:
		return nil
	default:
		_, err := io.WriteString(w, html.EscapeString(fmt.Sprint(v)))
		return err
	}
}

// WriteAttr writes an escaped HTML attribute ` name="val"`. A boolean attribute
// such as disabled is written bare when val is true and left out when it is false.
// URL-bearing attributes (`href`, `src`, `action`, `formaction`) are sanitized to block `javascript:` / `vbscript:` / unsafe `data:` schemes.
func WriteAttr(w io.Writer, name string, val any) error {
	if on, ok := val.(bool); ok && isBooleanAttr(name) {
		if !on {
			return nil
		}
		val = ""
	}
	if isURLAttr(name) {
		val = sanitizeURL(valueToString(val))
	}
	if markup, ok := val.(HTML); ok {
		// Trusted markup is only trusted as an element's content.
		val = string(markup)
	}
	if _, err := io.WriteString(w, " "); err != nil {
		return err
	}
	if _, err := io.WriteString(w, name); err != nil {
		return err
	}
	if _, err := io.WriteString(w, `="`); err != nil {
		return err
	}
	if err := WriteEscaped(w, val); err != nil {
		return err
	}
	_, err := io.WriteString(w, `"`)
	return err
}

// isBooleanAttr reports whether the mere presence of an HTML attribute turns it
// on, so that false has to be written by leaving the attribute out.
func isBooleanAttr(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "allowfullscreen", "async", "autofocus", "autoplay", "checked", "controls",
		"default", "defer", "disabled", "formnovalidate", "hidden", "inert", "ismap",
		"itemscope", "loop", "multiple", "muted", "nomodule", "novalidate", "open",
		"playsinline", "readonly", "required", "reversed", "selected":
		return true
	default:
		return false
	}
}

func isURLAttr(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "href", "src", "action", "formaction":
		return true
	default:
		return false
	}
}

func sanitizeURL(raw string) string {
	var clean strings.Builder
	clean.Grow(len(raw))
	for i := 0; i < len(raw); i++ {
		b := raw[i]
		if b <= 0x20 || b == 0x7f {
			continue
		}
		if b >= 'A' && b <= 'Z' {
			b += 'a' - 'A'
		}
		clean.WriteByte(b)
	}
	inspect := clean.String()
	if inspect == "" {
		return raw
	}

	colonIdx := strings.IndexByte(inspect, ':')
	if colonIdx == -1 {
		return raw
	}
	if slashIdx := strings.IndexAny(inspect, "/?#"); slashIdx != -1 && slashIdx < colonIdx {
		return raw
	}

	switch {
	case strings.HasPrefix(inspect, "http:"),
		strings.HasPrefix(inspect, "https:"),
		strings.HasPrefix(inspect, "mailto:"),
		strings.HasPrefix(inspect, "tel:"):
		return raw
	case strings.HasPrefix(inspect, "data:"):
		for _, prefix := range []string{
			"data:image/png",
			"data:image/jpeg",
			"data:image/jpg",
			"data:image/gif",
			"data:image/webp",
			"data:image/avif",
		} {
			if strings.HasPrefix(inspect, prefix) && len(inspect) > len(prefix) {
				next := inspect[len(prefix)]
				if next == ';' || next == ',' {
					return raw
				}
			}
		}
		return ""
	default:
		return ""
	}
}

// RegisterStyle records a generated CSS rule block for a class name during the active render pass.
func (c *Context) RegisterStyle(className, css string) {
	if c == nil || className == "" || css == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.styleRules == nil {
		c.styleRules = make(map[string]string)
	}
	if _, exists := c.styleRules[className]; !exists {
		c.styleRules[className] = css
		c.styleOrder = append(c.styleOrder, className)
	}
}

// CollectedCSS returns all deduplicated CSS rules registered during the render pass.
func (c *Context) CollectedCSS() string {
	if c == nil {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.styleOrder) == 0 {
		return ""
	}
	var b strings.Builder
	for _, cls := range c.styleOrder {
		b.WriteString(c.styleRules[cls])
	}
	return b.String()
}

// WriteClassAndStyle writes merged HTML class/style attributes for an element.
// When styleVal implements RuleStyle with HasRules(), it registers the compiled CSS class on ctx
// and merges it with any explicit classVal into a single `class="..."` attribute without inline `style`.
func WriteClassAndStyle(w io.Writer, ctx *Context, classVal, styleVal any) error {
	classStr := strings.TrimSpace(valueToString(classVal))

	if styleVal != nil && !isNilPtr(styleVal) {
		if ars, ok := styleVal.(AtRuleStyle); ok && ctx != nil {
			keys, rules := ars.CompileAtRules()
			for i := 0; i < len(keys) && i < len(rules); i++ {
				ctx.RegisterStyle(keys[i], rules[i])
			}
		}
		if rs, ok := styleVal.(RuleStyle); ok && rs.HasRules() {
			if cls, css := rs.CompileClass(); cls != "" {
				if ctx != nil && css != "" {
					ctx.RegisterStyle(cls, css)
				}
				merged := cls
				if classStr != "" {
					merged = classStr + " " + cls
				}
				return WriteAttr(w, "class", merged)
			}
		}
	}

	if classStr != "" {
		if err := WriteAttr(w, "class", classStr); err != nil {
			return err
		}
	}
	styleStr := valueToString(styleVal)
	if styleStr != "" {
		if err := WriteAttr(w, "style", styleStr); err != nil {
			return err
		}
	}
	return nil
}

func isNilPtr(v any) bool {
	rv := reflect.ValueOf(v)
	return rv.Kind() == reflect.Ptr && rv.IsNil()
}

func valueToString(val any) string {
	if val == nil || isNilPtr(val) {
		return ""
	}
	switch v := val.(type) {
	case string:
		return v
	case fmt.Stringer:
		return v.String()
	default:
		return fmt.Sprint(v)
	}
}

// Ternary provides Go-safe ternary evaluation for JSX expressions like `cond ? a : b`.
func Ternary[T any](cond bool, ifTrue, ifFalse T) T {
	if cond {
		return ifTrue
	}
	return ifFalse
}
