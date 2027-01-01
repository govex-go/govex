# Component Context (`ctx`)

Every `.gox` component automatically receives an implicit `ctx` (`*runtime.Context`) — you do not need to declare it in your component's parameter list or import `govex/runtime` just to use it.

---

## Why `ctx` Exists

In GoVex, components run on the server and stay connected to a browser tab over WebSocket. Instead of threading session handles, WebSocket writers, and browser-sync plumbing through every component signature, Vex injects `ctx` behind the scenes so any component can:

- Safely update reactive `state` from background goroutines (`ctx.Update`),
- Read browser environment signals like screen size (`ctx.Viewport()`) and dark mode (`ctx.Dark()`),
- Trigger browser-side actions (`ctx.ToggleDark()`, `ctx.ClientEffect(...)`, `ctx.Emit(...)`) directly from Go.

---

## Dark Mode (`Dark`, `SetDark`, `ToggleDark`)

`govex/styles` compiles `Dark: &styles.Style{...}` rules under `body.dark`. Instead of writing raw `@js(document.body.classList.toggle("dark"))`, use `ctx`:

```go
mod ui

export component ThemeToggle() {
    return (
        <button type="button" onClick={() => ctx.ToggleDark()}>
            {ctx.Dark() ? "Light mode" : "Dark mode"}
        </button>
    )
}
```

- **`ctx.Dark() bool`**: returns whether dark mode is currently active (and opts the session into receiving the browser's initial `localStorage` / `prefers-color-scheme` preference on connect).
- **`ctx.ToggleDark(persist ...bool) bool`**: flips dark mode and returns the new state. By default, the choice is saved in `localStorage` (`gox-dark`). Pass `false` (`ctx.ToggleDark(false)`) to apply it for the current session only without writing to `localStorage`.
- **`ctx.SetDark(enabled bool, persist ...bool)`**: explicitly sets dark mode on or off (pass `false` as the second argument to skip `localStorage` persistence).

Because `ctx.ToggleDark()` and `ctx.SetDark(...)` are ordinary Go calls, they work identically on native HTML `<button>` elements and custom components (`<Button onClick={() => ctx.ToggleDark()} />`).

---

## Async Updates from Goroutines (`Update` & `ReqCtx`)

Never mutate `state` directly from a goroutine you spawned yourself — wrap the mutation in `ctx.Update(...)` so GoVex schedules a safe re-render and pushes the WebSocket patch:

```go
go func() {
    data, err := fetchReport(ctx.ReqCtx)
    if err != nil {
        return
    }
    ctx.Update(func() {
        report = data
        loading = false
    })
}()
```

- **`ctx.ReqCtx`**: the `context.Context` for the current HTTP/WebSocket session (cancelled when the tab disconnects; carries auth middleware values).

---

## Viewport & Device Detection (`Viewport`)

```go
vp := ctx.Viewport()
if vp.IsMobile() {
    // render compact layout
}
```

- **`ctx.Viewport()`** returns `Viewport{Width, Height, Touch}` with helpers `IsMobile()`, `IsTablet()`, and `IsDesktop()`.
- When called, `client.js` automatically reports the browser window dimensions and resize events over WebSocket.

---

## Scoped Browser Effects & Lifecycle (`ClientEffect`, `OnMount`)

- **`ctx.OnMount(func() { ... })`**: runs once when the component instance first mounts.
- **`ctx.ClientEffect(jsCode string)`** / **`ctx.ClientEffectKey(key, jsCode string)`**: executes a browser JS snippet on mount. The snippet receives `el` for the component's single HTML root, or `null` for a fragment or a component without its own HTML root. If the snippet returns a cleanup function (`return () => { ... }`), `client.js` calls it automatically when the component unmounts or navigates away. Effects registered in a component constructor (outside a render pass or during `MountChild`) persist automatically across re-renders until the component unmounts; render-time `ClientEffectKey` calls with the same key override them.
- **Preserving client-managed subtrees (`data-gox-ignore`)**: add `data-gox-ignore` on any element (such as an animated SVG or canvas container) managed by a client effect so WebSocket DOM morphing leaves its attributes and children untouched.
- **Supported native events**: `onClick`, `onSubmit`, `onInput`, `onChange`, `onKeyDown`, `onKeyUp`, `onFocus`, `onBlur`, `onPointerEnter`, `onPointerLeave`, `onMouseEnter`, `onMouseLeave`, `onUpload`, and `onDropFiles`. Unsupported native `on*` attributes emit warning `W039`.
- **Canvas / 60 FPS animation pattern**: keep scene state and typed action contracts on the Go side, initialize the `<canvas>` / `requestAnimationFrame` loop once in `ctx.ClientEffect(...)` (returning a cleanup function), mark the canvas container with `data-gox-ignore`, and push Go-triggered commands via `ctx.ExecJS(...)`.
- **`ctx.Emit(name string, detail any)`**: dispatches a `CustomEvent` on `#gox-root` in the browser.

---

## Passing `ctx` to Plain Go Helpers

Inside `.gox` files, `ctx` is already in scope. If you extract a helper function into a plain `.go` file, import `github.com/govex-go/govex/pkg/runtime` (or `"govex/runtime"` in `.gox`) and accept `ctx *runtime.Context`:

```go
package helpers

import "github.com/govex-go/govex/pkg/runtime"

func SyncTheme(ctx *runtime.Context, dark bool) {
    ctx.SetDark(dark)
}
```

---

## Visitor Timezone (`ctx.Location()`, `ctx.Timezone()`, `ctx.Now()`)

During the WebSocket handshake (`/_gox/ws`), the browser sends its IANA timezone (`tz`) and UTC offset (`tzo`). GoVex validates `tz` (rejecting oversized or malformed values before `time.LoadLocation`), falls back to a clamped `time.FixedZone` when `tzdata` is absent, and defaults to `time.UTC` during initial SSR:

- `ctx.Location() *time.Location` — never `nil` (defaults to `time.UTC`).
- `ctx.Timezone() string` — validated IANA name (e.g. `"Europe/Paris"`, `"Africa/Abidjan"`) or `"UTC"`.
- `ctx.Now() time.Time` — convenience returning `time.Now().In(ctx.Location())`.
