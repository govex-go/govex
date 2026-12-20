package runtime

import (
	"hash/fnv"
	"io"
	"strconv"
	"strings"
)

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
	return name + "@" + scopeHash(scope)
}

func scopeHash(scope string) string {
	h := fnv.New64a()
	_, _ = io.WriteString(h, scope)
	return strconv.FormatUint(h.Sum64(), 36)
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

// Emit queues a one-shot server-to-browser event delivered in the next WebSocket patch
// and dispatched in the browser as `CustomEvent("gox:" + name, { detail: payload })`.
func (c *Context) Emit(name string, payload any) {
	if c == nil || name == "" {
		return
	}
	c.mu.Lock()
	c.emitted = append(c.emitted, EmittedEvent{Name: name, Payload: payload})
	c.mu.Unlock()
	c.MarkDirty()
}

// PopEmittedEvents drains and returns any pending events queued via Emit.
func (c *Context) PopEmittedEvents() []EmittedEvent {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.emitted) == 0 {
		return nil
	}
	out := c.emitted
	c.emitted = nil
	return out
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
	id := "evt_" + c.evtPrefix + strconv.Itoa(c.evtSeq)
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

// HandlerCount returns the number of currently registered event handlers (for metrics/tests).
func (c *Context) HandlerCount() int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.Handlers)
}

// HandlersSnapshot returns the active render pass's handler map. Because
// BeginRender allocates a fresh map on each render, the returned map remains
// immutable once EndRender completes.
func (c *Context) HandlersSnapshot() map[string]func(args []any) {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.Handlers
}
