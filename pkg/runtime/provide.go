package runtime

// provideBinding is one ctx.Provide entry on the render-only stack.
type provideBinding struct {
	key any
	val any
}

// Provide binds val to key for the current component scope during this render.
// key must be comparable. Bindings last until the surrounding component finishes
// rendering. The last Provide of a matching type for key wins for Inject.
// Nested components see ancestor bindings; sibling instances do not.
func (c *Context) Provide(key, val any) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.provides = append(c.provides, provideBinding{key: key, val: val})
	c.mu.Unlock()
}

// Inject returns the nearest provided value of type T for key, searching from
// the active component scope through ancestor scopes to the root. Bindings with
// the same key but a different type are skipped. key must be comparable. ok is
// false when no provided value of type T exists for key.
func Inject[T any](ctx *Context, key any) (T, bool) {
	var zero T
	if ctx == nil {
		return zero, false
	}
	ctx.mu.Lock()
	defer ctx.mu.Unlock()
	for i := len(ctx.provides) - 1; i >= 0; i-- {
		b := ctx.provides[i]
		if b.key != key {
			continue
		}
		if v, ok := b.val.(T); ok {
			return v, true
		}
	}
	return zero, false
}
