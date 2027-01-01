package runtime

import (
	"context"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

// Component is implemented by every GoX component compiled by Vex.
type Component interface {
	Render(w io.Writer) error
}

// EmittedEvent represents a one-shot server-to-browser event queued via Context.Emit.
type EmittedEvent struct {
	Name    string `json:"name"`
	Payload any    `json:"payload,omitempty"`
}

// ScopeTiming records dev-mode render timing for a component scope.
type ScopeTiming struct {
	Scope      string `json:"scope"`
	DurationUs int64  `json:"us"`
	Renders    int    `json:"renders"`
}

// ClientEffect registers a scoped browser JavaScript snippet executed on component mount.
// Returning a function from the JS snippet registers an automatic unmount/cleanup hook.
type ClientEffect struct {
	Key  string `json:"key"`
	Code string `json:"code"`
	Root string `json:"root,omitempty"`
}

// Children renders nested JSX passed inside a component tag (<Card>...</Card>).
type Children = func(io.Writer) error

// ChildrenContainer is implemented by components that accept a children render callback,
// allowing parent re-renders to refresh nested content while keeping the child's state.
type ChildrenContainer interface {
	SetChildren(Children)
}

// RenderChildren invokes ch when non-nil to stream nested JSX into w.
func RenderChildren(w io.Writer, ch Children) error {
	if ch == nil {
		return nil
	}
	return ch(w)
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

// ConditionalAtRuleStyle is optionally implemented by AtRuleStyle types that can
// skip compiling at-rules already registered on the active render Context.
type ConditionalAtRuleStyle interface {
	CompileAtRulesIfMissing(has func(key string) bool) (keys []string, rules []string)
}

// JSBridge executes @js(...) expressions on a connected browser client.
type JSBridge interface {
	ExecJS(code string, vars map[string]any)
	EvalJS(code string, vars map[string]any) (any, error)
}

// Context holds per-instance reactivity, event dispatch, child reconciliation, routing, and @js bridge hooks.
type Context struct {
	ReqCtx         context.Context // HTTP/WebSocket request context (carries auth middleware values and cancellation)
	Bridge         JSBridge
	OnDirty        func()
	OnNavigate     func(target string, replace bool)
	OnSetCookie    func(cookie http.Cookie)
	OnUpdate       func(fn func()) bool // Set by a live session to run Update callbacks on its worker goroutine
	Handlers       map[string]func(args []any)
	UploadHandlers map[string]func(files []UploadFile)
	Binders        map[string]func(val string)
	Path           string
	RawQuery       string
	Status         int
	PageTitle      string

	mu             sync.Mutex
	pageHead       []HeadTag
	evtSeq         int
	evtPrefix      string // Set while a component the browser can run is rendered
	children       map[string]*childEntry
	styleRules     map[string]string
	styleOrder     []string
	outletStack    []Component
	outletIdx      int
	vault          map[any]any
	provides       []provideBinding
	scope          string            // Absolute key of the component being constructed or rendered ("" at the root)
	binderScope    map[string]string // Scope that registered each binder, so it can be pruned with its component
	mounted        map[string]bool   // Scopes whose OnMount callback has already fired
	emitted        []EmittedEvent
	effects        []ClientEffect
	mountEffects   map[string][]ClientEffect
	effectSeq      int
	inRender       bool
	inMount        bool
	renderTick     uint64
	viewport       Viewport
	usesViewport   bool
	dark           bool
	darkSet        bool
	darkPersist    bool
	usesDark       bool
	batchDepth     int
	batchDirty     bool
	location       *time.Location
	timezone       string
	devTelemetry   bool
	scopeTimings   map[string]*ScopeTiming
	maxUploadBytes int64
	uploadMeta     map[string]string
}

// NewContext creates a new component runtime context.
func NewContext() *Context {
	return &Context{
		Handlers:       make(map[string]func(args []any)),
		UploadHandlers: make(map[string]func(files []UploadFile)),
		Binders:        make(map[string]func(val string)),
		children:       make(map[string]*childEntry),
		styleRules:     make(map[string]string),
		devTelemetry:   os.Getenv("GOX_DEVTOOLS") == "1",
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
	c.UploadHandlers = make(map[string]func(files []UploadFile))
	if c.Binders == nil {
		c.Binders = make(map[string]func(val string))
	} else {
		clear(c.Binders)
	}
	clear(c.binderScope)
	if c.styleRules == nil {
		c.styleRules = make(map[string]string)
	} else {
		clear(c.styleRules)
	}
	clear(c.styleOrder)
	c.styleOrder = c.styleOrder[:0]
	c.usesViewport = false
	clear(c.effects)
	c.effects = c.effects[:0]
	c.effectSeq = 0
	c.inRender = true
	c.renderTick++
	c.evtSeq = 0 // The same page gets the same IDs, so a patch holds only what changed
	c.Status = 0
	clear(c.pageHead)
	c.pageHead = c.pageHead[:0]
	clear(c.outletStack)
	c.outletStack = c.outletStack[:0]
	c.outletIdx = 0
	clear(c.provides)
	c.provides = c.provides[:0]
}

// EndRender prunes child component instances that were not rendered in the latest pass (prevents memory leaks).
// Pages registered via MarkKeepAlive remain mounted (up to their owner's LRU limit) as long as their owner
// layout stays mounted in the current render pass, and are purged immediately once the owner layout unmounts.
func (c *Context) EndRender() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.inRender = false
	clear(c.provides)
	c.provides = c.provides[:0]

	type keptPage struct {
		key   string
		order uint64
		limit int
	}
	byOwner := make(map[string][]keptPage)
	for k, entry := range c.children {
		if entry.keepOwner == "" || entry.keepLimit <= 0 {
			continue
		}
		if owner, ok := c.children[entry.keepOwner]; ok && owner.seen {
			byOwner[entry.keepOwner] = append(byOwner[entry.keepOwner], keptPage{
				key:   k,
				order: entry.lastSeenOrder,
				limit: entry.keepLimit,
			})
		}
	}

	var keptPrefixes []string
	preserved := make(map[string]bool)
	for _, list := range byOwner {
		slices.SortFunc(list, func(a, b keptPage) int {
			if a.order > b.order {
				return -1
			}
			if a.order < b.order {
				return 1
			}
			return strings.Compare(a.key, b.key)
		})
		limit := list[0].limit
		if len(list) > limit {
			list = list[:limit]
		}
		for _, kp := range list {
			preserved[kp.key] = true
			keptPrefixes = append(keptPrefixes, kp.key+"/")
		}
	}

	for k, entry := range c.children {
		if entry.seen || preserved[k] {
			continue
		}
		keepDescendant := false
		for _, prefix := range keptPrefixes {
			if strings.HasPrefix(k, prefix) {
				keepDescendant = true
				break
			}
		}
		if keepDescendant {
			continue
		}
		delete(c.children, k)
		delete(c.mounted, k)
		delete(c.mountEffects, k)
		delete(c.scopeTimings, k)
		c.dropBindersLocked(k)
	}
}

// ScopeTimings returns a snapshot of dev-mode per-scope render timings (nil in production).
func (c *Context) ScopeTimings() []ScopeTiming {
	if c == nil || !c.devTelemetry {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.scopeTimings) == 0 {
		return nil
	}
	out := make([]ScopeTiming, 0, len(c.scopeTimings))
	for _, st := range c.scopeTimings {
		out = append(out, *st)
	}
	return out
}

// OnMount runs fn once when the current component scope mounts, and resets if the component unmounts.
func (c *Context) OnMount(fn func()) {
	if fn == nil {
		return
	}
	if c == nil {
		fn()
		return
	}
	c.mu.Lock()
	if c.mounted == nil {
		c.mounted = make(map[string]bool)
	}
	if c.mounted[c.scope] {
		c.mu.Unlock()
		return
	}
	c.mounted[c.scope] = true
	c.mu.Unlock()
	fn()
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

// QueuesUpdates reports whether a session hook (OnUpdate) receives Update callbacks,
// as in a live WebSocket session or during server-side rendering, instead of Update
// running them on the calling goroutine.
func (c *Context) QueuesUpdates() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.OnUpdate != nil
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

// SetTimeLocation configures the resolved visitor timezone on the context.
func (c *Context) SetTimeLocation(loc *time.Location, tz string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.location = loc
	c.timezone = tz
	c.mu.Unlock()
}

// Location returns the visitor's resolved *time.Location (never nil; defaults to time.UTC).
func (c *Context) Location() *time.Location {
	if c == nil {
		return time.UTC
	}
	c.mu.Lock()
	loc := c.location
	c.mu.Unlock()
	if loc == nil {
		return time.UTC
	}
	return loc
}

// Timezone returns the validated IANA timezone name for the visitor, or "UTC" by default.
func (c *Context) Timezone() string {
	if c == nil {
		return "UTC"
	}
	c.mu.Lock()
	tz := c.timezone
	c.mu.Unlock()
	if tz == "" {
		return "UTC"
	}
	return tz
}

// Now returns the current time in the visitor's resolved location.
func (c *Context) Now() time.Time {
	return time.Now().In(c.Location())
}

// Ternary provides Go-safe ternary evaluation for JSX expressions like `cond ? a : b`.
func Ternary[T any](cond bool, ifTrue, ifFalse T) T {
	if cond {
		return ifTrue
	}
	return ifFalse
}
