# Testing GoVex components

Use the runtime harness to check a compiled component without starting a server
or browser. Each mount creates a fresh context, so state and mocks are per test.

### A form with a stubbed browser response

Create `core/App.gox` in a scratch GoVex project:

```go
mod app
@style(
    .greeting { color: green; }
)
export component App() {
    state name = "initial"
    state greeting = "Waiting"
    submit := func() {
        greeting = @js[string](window.prompt("Confirm name", $name))
    }
    return (
        <form onSubmit={submit}>
            <input bind={name} />
            <button type="submit">Greet</button>
            <p class="greeting">{greeting}</p>
        </form>
    )
}
```

Compile it using a `govex` binary that includes the harness:

```sh
govex build . -o dist/greeting
```

For this walkthrough put the following test in `.gox/gen/app/app_harness_test.go`.
The generated directory is disposable. In a project's repeatable test command,
keep the test source outside `.gox` and copy it into the generated package after building.

```go
package app

import (
    "regexp"
    "strings"
    "testing"

    goxrt "github.com/newoxanamerym/GoVex/pkg/runtime"
)

type promptStub struct {
    calls int
    vars map[string]any
}

func (*promptStub) ExecJS(string, map[string]any) {}
func (s *promptStub) EvalJS(_ string, vars map[string]any) (any, error) {
    s.calls++
    s.vars = vars
    return "Hello Ada", nil
}

func TestGreeting(t *testing.T) {
    stub := &promptStub{}
    h, err := goxrt.MountTestComponent(func(ctx *goxrt.Context) goxrt.Component {
        return NewApp(ctx)
    }, stub)
    if err != nil { t.Fatal(err) }
    if !strings.Contains(h.RenderedHTML(), "Waiting") || !strings.Contains(h.CollectedCSS(), ".greeting") {
        t.Fatalf("missing initial content or component styles: %s / %s", h.RenderedHTML(), h.CollectedCSS())
    }
    match := regexp.MustCompile("data-gox-on-submit=\"([^\"]+)\"").FindStringSubmatch(h.RenderedHTML())
    if len(match) != 2 || !h.SetBind("name", "Ada") {
        t.Fatalf("missing submit ID or binding: %s", h.RenderedHTML())
    }
    ok, err := h.Dispatch(match[1])
    if !ok || err != nil || !strings.Contains(h.RenderedHTML(), "Hello Ada") ||
        stub.calls != 1 || stub.vars["name"] != "Ada" {
        t.Fatalf("dispatch %v/%v, HTML %s, bridge %+v", ok, err, h.RenderedHTML(), stub)
    }
}
```

```sh
cd .gox
go test ./gen/app
```

`SetBind` updates an input without rendering, like the browser's bind flush
before an event, and returns false for an input that was not in the last
render, such as one inside a false `@go(if ...)` branch.
`Dispatch` uses the current handler ID from `data-gox-on-*`
and renders again after it runs. Call `Render` explicitly if you only changed
a bound value. Treat render errors as test failures before dispatching again.
`CollectedCSS` includes the component's styles and the current render's dynamic
rules, not app-level static styles.

The bridge stub returns a value to Go; it does not execute JavaScript. Use a
browser test for DOM updates, focus, WebSocket transport, or actual JS behavior.

## Testing routes

`router.MountTestRouter` mounts a route tree the same way. It keeps one root
component across navigations, so layouts stay mounted and keep their state, as
they do in a live session.

```go
h, err := router.MountTestRouter(tree, "/admin", nil)
if err != nil { t.Fatal(err) }
if h.Path() != "/login" { // a guard redirected the request
    t.Fatalf("path = %q", h.Path())
}

h.Context().ReqCtx = context.WithValue(context.Background(), authKey{}, true)
if err := h.Navigate("/admin"); err != nil { t.Fatal(err) }
if h.Status() != 200 || h.Title() != "Admin" {
    t.Fatalf("status %d, title %q", h.Status(), h.Title())
}
```

`Navigate` and `Replace` change the location and render. `Path` reports the
location after guards and redirects ran, `Status` is 404 when no route matched,
and `Title` is the title set during the last render. The embedded component
harness still provides `RenderedHTML`, `CollectedCSS`, `SetBind` and
`Dispatch`, and a handler that calls `nav.Go` or `nav.Replace` renders the new
route when it is dispatched.

## Testing flow state

Components that use [`pkg/flow`](flow-state.md) (`DefineWithActions`, `DefineShared`, `Derived`, and `Batch`) can be tested in memory with `MountTestComponent` and `MountTestRouter` without starting a server or browser.

### Session-isolated flows across sibling components

Each call to `MountTestRouter` creates a fresh `*runtime.Context` vault. Sibling components inside the same router—such as a layout and a child route—share session-isolated flows automatically while staying isolated from other mounted sessions:

```go
counterFlow := flow.DefineWithActions(
	"counter",
	counterState{Count: 1},
	func(ctrl flow.Controller[counterState]) counterActions {
		return counterActions{
			Inc: func(by int) {
				ctrl.Mutate(func(s *counterState) { s.Count += by })
			},
		}
	},
)
doubledFlow := flow.Derived(counterFlow, func(s counterState) int {
	return s.Count * 2
})

h1, _ := router.MountTestRouter(tree, "/", nil)
h2, _ := router.MountTestRouter(tree, "/", nil)

// Dispatching in session 1 updates both the route and layout in h1.
_, _ = h1.Dispatch("inc")

// Session 2 remains at its initial state.
_ = h2.Render()
```

When writing hand-written `runtime.Component` implementations in Go tests (rather than compiled `.gox` components), call `handle.Sync()` at the top of `Render` so `handle.Data` reflects the latest state before writing HTML, and register event handlers inside `Render` when using `MountTestComponent` so they are not pruned during the initial render pass.

### Shared flows across sessions (`DefineShared`)

Flows declared with `flow.DefineShared` fan out updates across all subscribed test sessions:

```go
shared := flow.DefineShared("online_counter", 0)

// Mount two sessions (s1, s2) that call shared.Use(ctx) and clean up
// with t.Cleanup(func() { shared.Unsubscribe(ctx) }).
_, _ = s1.Dispatch("bump")

// s2 receives an OnDirty notification; call Render() to inspect its updated HTML.
_ = s2.Render()
```

Because the test harness does not run a background WebSocket loop, `s1.Dispatch(...)` re-renders `s1` automatically while `s2` only receives an `OnDirty` notification—call `s2.Render()` before asserting on `s2.RenderedHTML()`.

### Verifying `Batch` coalescing

Attach a callback to `ctx.OnDirty` (using `sync/atomic` so tests stay clean under `-race`) to verify that `flow.Batch` and nested `Ctrl.Batch` calls coalesce multiple mutations into a single notification and render:

```go
var dirtyCount atomic.Int32
ctx.OnDirty = func() { dirtyCount.Add(1) }

flow.Batch(ctx, func() {
	ha.Ctrl.Set(1)
	hb.Ctrl.Set(2)
	// dirtyCount.Load() is still 0 until the outermost batch exits.
})
// Exactly one OnDirty flush has fired for both updates.
```

See `pkg/flow/integration_test.go` for complete runnable examples of all three patterns, and [flow-state.md](flow-state.md) for the full `pkg/flow` API reference.