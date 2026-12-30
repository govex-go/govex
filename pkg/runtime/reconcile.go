package runtime

import (
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
)

type childEntry struct {
	comp          Component
	propsSig      string
	seen          bool
	props         *string // JSON of the values passed to the constructor, from RenderChildProps
	keepOwner     string  // non-empty if kept alive while owner layout stays mounted
	keepLimit     int     // per-owner LRU page cap
	lastSeenOrder uint64  // renderTick when last seen
	pageMetadata  *pageMetadata
}

type pageMetadata struct {
	title string
	head  []HeadTag
}

type scopedComponent struct {
	ctx   *Context
	scope string
	comp  Component
}

func (s *scopedComponent) Render(w io.Writer) (err error) {
	if s.ctx != nil && s.ctx.devTelemetry {
		start := time.Now()
		s.ctx.withScope(s.scope, func() { err = s.comp.Render(w) })
		us := time.Since(start).Microseconds()
		s.ctx.mu.Lock()
		if s.ctx.scopeTimings == nil {
			s.ctx.scopeTimings = make(map[string]*ScopeTiming)
		}
		st := s.ctx.scopeTimings[s.scope]
		if st == nil {
			st = &ScopeTiming{Scope: s.scope}
			s.ctx.scopeTimings[s.scope] = st
		}
		st.DurationUs = us
		st.Renders++
		s.ctx.mu.Unlock()
		return err
	}
	s.ctx.withScope(s.scope, func() { err = s.comp.Render(w) })
	return err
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
	n := len(c.provides)
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		if n < len(c.provides) {
			clear(c.provides[n:])
			c.provides = c.provides[:n]
		}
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
	if name, props := clientName(comp); name != "" && !props {
		return c.renderClientChild(w, name, scope, comp, "")
	}
	return c.Scoped(scope, comp).Render(w)
}

// RenderChildProps is RenderChild for a component with parameters. factory also returns the
// values it passed, so that a component that runs in the browser starts there from the
// same values.
func (c *Context) RenderChildProps(
	w io.Writer,
	key, propsSig string,
	factory func() (Component, []any),
) error {
	if c == nil {
		comp, _ := factory()
		return comp.Render(w)
	}
	c.mu.Lock()
	scope := c.childKeyLocked(key)
	c.mu.Unlock()
	var vals []any
	comp, _ := c.TryMountChild(key, propsSig, func() (Component, bool) {
		var comp Component
		comp, vals = factory()
		return comp, true
	})
	if comp == nil {
		return nil
	}
	name, _ := clientName(comp)
	if name == "" {
		return c.Scoped(scope, comp).Render(w)
	}
	c.mu.Lock()
	entry := c.children[scope]
	if entry != nil && entry.comp == comp && vals != nil {
		props, ok := clientProps(vals)
		entry.props = nil
		if ok {
			entry.props = &props
		}
	}
	var props *string
	if entry != nil && entry.comp == comp {
		props = entry.props
	}
	c.mu.Unlock()
	if props == nil {
		// A value JavaScript cannot hold exactly, so the server runs this instance.
		return c.Scoped(scope, comp).Render(w)
	}
	return c.renderClientChild(w, name, scope, comp, *props)
}

// RenderChildWithChildren mounts or reuses a child component, refreshes its children
// callback when supported, and renders it on the server.
func (c *Context) RenderChildWithChildren(
	w io.Writer,
	key, propsSig string,
	ch Children,
	factory func() Component,
) error {
	if c == nil {
		comp := factory()
		if cc, ok := comp.(ChildrenContainer); ok {
			cc.SetChildren(ch)
		}
		return comp.Render(w)
	}
	c.mu.Lock()
	scope := c.childKeyLocked(key)
	c.mu.Unlock()
	comp := c.MountChild(key, propsSig, factory)
	if comp == nil {
		return nil
	}
	if cc, ok := comp.(ChildrenContainer); ok {
		cc.SetChildren(ch)
	}
	return c.Scoped(scope, comp).Render(w)
}

// RenderChildOnServer is RenderChild for an instance that stays on the server even when
// the component also runs in the browser, as `<Comp server />` asks.
func (c *Context) RenderChildOnServer(
	w io.Writer,
	key, propsSig string,
	factory func() Component,
) error {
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
func (c *Context) TryMountChild(
	key, propsSig string,
	factory func() (Component, bool),
) (Component, bool) {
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
	delete(c.mountEffects, key)
	prevInMount := c.inMount
	c.inMount = true
	c.mu.Unlock()

	var comp Component
	var ok bool
	func() {
		defer func() {
			c.mu.Lock()
			c.inMount = prevInMount
			if !ok || comp == nil {
				delete(c.mountEffects, key)
			}
			c.mu.Unlock()
		}()
		c.withScope(key, func() { comp, ok = factory() })
	}()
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

// MarkKeepAlive marks a mounted page scope to stay alive across navigations
// while ownerKey (its enclosing layout scope) remains mounted, up to limit pages (LRU).
// Call it immediately after mounting the page, before layouts add their own metadata.
func (c *Context) MarkKeepAlive(pageKey, ownerKey string, limit int) {
	if c == nil || pageKey == "" || ownerKey == "" || limit <= 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if entry, ok := c.children[pageKey]; ok {
		// The page factory runs only on mount. Keep its defaults with the
		// instance so eviction also drops them and Render can override them.
		if entry.keepOwner == "" {
			if c.PageTitle != "" || len(c.pageHead) > 0 {
				entry.pageMetadata = &pageMetadata{title: c.PageTitle, head: slices.Clone(c.pageHead)}
			}
		} else if meta := entry.pageMetadata; meta != nil && entry.lastSeenOrder != c.renderTick {
			if c.PageTitle == "" {
				c.PageTitle = meta.title
			}
			c.pageHead = append(c.pageHead, meta.head...)
		}
		entry.keepOwner = ownerKey
		entry.keepLimit = limit
		entry.lastSeenOrder = c.renderTick
	}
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

// PropsSig builds a deterministic string signature from component prop values.
// Each value is length-prefixed so that ("a", "bc") and ("ab", "c") differ.
func PropsSig(vals ...any) string {
	if len(vals) == 0 {
		return ""
	}
	var b strings.Builder
	b.Grow(len(vals) * 8)
	var lenBuf [20]byte
	var numBuf [32]byte
	for _, v := range vals {
		switch x := v.(type) {
		case string:
			b.Write(strconv.AppendInt(lenBuf[:0], int64(len(x)), 10))
			b.WriteByte(':')
			b.WriteString(x)
		case HTML:
			b.Write(strconv.AppendInt(lenBuf[:0], int64(len(x)), 10))
			b.WriteByte(':')
			b.WriteString(string(x))
		case bool:
			if x {
				b.WriteString("4:true")
			} else {
				b.WriteString("5:false")
			}
		case int:
			nb := strconv.AppendInt(numBuf[:0], int64(x), 10)
			b.Write(strconv.AppendInt(lenBuf[:0], int64(len(nb)), 10))
			b.WriteByte(':')
			b.Write(nb)
		case int8:
			nb := strconv.AppendInt(numBuf[:0], int64(x), 10)
			b.Write(strconv.AppendInt(lenBuf[:0], int64(len(nb)), 10))
			b.WriteByte(':')
			b.Write(nb)
		case int16:
			nb := strconv.AppendInt(numBuf[:0], int64(x), 10)
			b.Write(strconv.AppendInt(lenBuf[:0], int64(len(nb)), 10))
			b.WriteByte(':')
			b.Write(nb)
		case int32:
			nb := strconv.AppendInt(numBuf[:0], int64(x), 10)
			b.Write(strconv.AppendInt(lenBuf[:0], int64(len(nb)), 10))
			b.WriteByte(':')
			b.Write(nb)
		case int64:
			nb := strconv.AppendInt(numBuf[:0], x, 10)
			b.Write(strconv.AppendInt(lenBuf[:0], int64(len(nb)), 10))
			b.WriteByte(':')
			b.Write(nb)
		case uint:
			nb := strconv.AppendUint(numBuf[:0], uint64(x), 10)
			b.Write(strconv.AppendInt(lenBuf[:0], int64(len(nb)), 10))
			b.WriteByte(':')
			b.Write(nb)
		case uint8:
			nb := strconv.AppendUint(numBuf[:0], uint64(x), 10)
			b.Write(strconv.AppendInt(lenBuf[:0], int64(len(nb)), 10))
			b.WriteByte(':')
			b.Write(nb)
		case uint16:
			nb := strconv.AppendUint(numBuf[:0], uint64(x), 10)
			b.Write(strconv.AppendInt(lenBuf[:0], int64(len(nb)), 10))
			b.WriteByte(':')
			b.Write(nb)
		case uint32:
			nb := strconv.AppendUint(numBuf[:0], uint64(x), 10)
			b.Write(strconv.AppendInt(lenBuf[:0], int64(len(nb)), 10))
			b.WriteByte(':')
			b.Write(nb)
		case uint64:
			nb := strconv.AppendUint(numBuf[:0], x, 10)
			b.Write(strconv.AppendInt(lenBuf[:0], int64(len(nb)), 10))
			b.WriteByte(':')
			b.Write(nb)
		case float32:
			nb := strconv.AppendFloat(numBuf[:0], float64(x), 'g', -1, 32)
			b.Write(strconv.AppendInt(lenBuf[:0], int64(len(nb)), 10))
			b.WriteByte(':')
			b.Write(nb)
		case float64:
			nb := strconv.AppendFloat(numBuf[:0], x, 'g', -1, 64)
			b.Write(strconv.AppendInt(lenBuf[:0], int64(len(nb)), 10))
			b.WriteByte(':')
			b.Write(nb)
		case nil:
			b.WriteString("5:<nil>")
		default:
			s := fmt.Sprint(x)
			b.Write(strconv.AppendInt(lenBuf[:0], int64(len(s)), 10))
			b.WriteByte(':')
			b.WriteString(s)
		}
	}
	return b.String()
}

// SetOutletChain stores the sequence of nested components (sub-layouts followed by leaf page)
// to be consumed sequentially by RenderOutlet calls.
func (c *Context) SetOutletChain(chain []Component) {
	if c == nil {
		return
	}
	c.mu.Lock()
	clear(c.outletStack)
	c.outletStack = append(c.outletStack[:0], chain...)
	c.outletIdx = 0
	c.mu.Unlock()
}

// RenderOutlet pops and renders the next nested layout or page component in the outlet chain.
func (c *Context) RenderOutlet(w io.Writer) error {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	if c.outletIdx >= len(c.outletStack) {
		c.mu.Unlock()
		return nil
	}
	next := c.outletStack[c.outletIdx]
	c.outletStack[c.outletIdx] = nil
	c.outletIdx++
	c.mu.Unlock()
	if next == nil {
		return nil
	}
	return next.Render(w)
}
