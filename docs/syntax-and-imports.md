# Syntax and Imports

This document specifies `.gox` file structure, module imports, reactivity, the three `@` boundary directives, and compiler diagnostics.

---

## Anatomy of a `.gox` File

A `.gox` file is divided into four sections in top-to-bottom order:

```go
mod app

from "ui" use { Header, Badge }
from "css" use "app.css"

import (
    "strings"
    "myapp/core/services"
)

export component App() {
    // 1. Standard Go setup logic & state declarations
    state count = 0

    onInc := func() {
        count++
    }

    // 2. HTML/JSX return view
    return (
        <div>
            <Header title="GoX" />
            <button type="button" onClick={onInc}>Count: {count}</button>
        </div>
    )
}
```

1. **`mod <name>`**: Declares the Go package name for generated `.go` output.
   - **Reserved `mod` names**: `__app__` (used in `_app.gox` for the root `app { ... }` and `routes { ... }` entrypoint) and `__route__` (used in sub-router files that `export routes Name { ... }` independently of their directory's `mod`). Do not use `__app__` or `__route__` for regular component files.
2. **`from "<alias>" use ...`**: Imports GoX components or `.css` stylesheets using aliases defined in `_mod.gox`.
3. **`import (...)` / `import "..."`**: Standard Go package imports only.
4. **Top-level Go declarations (optional)**: Reusable `type`, `const`, `var`, and `func` declarations placed strictly after `from` and `import` (e.g. shared structs, helper functions, methods, and module-level `styles.Style` values).
5. **`export component Name(params...)` / `component Name(params...)`**: Component definitions containing standard Go logic, `state` declarations, event handlers, and a required `return (...)` view.

---

## Strict Import Separation

GoVex enforces a strict boundary between **Go packages** and **GoVex modules / CSS assets**:

### Go Imports (`import`)
Reserved strictly for Go packages (standard library packages, modules declared in `go.mod`, and `govex/styles`):

```go
import (
    "strings"
    "govex/styles"
    "myapp/core/services"
)
```

Relative paths (`./...`, `../...`), `_mod.gox` aliases, and `.css` paths inside `import` are rejected by Vex (`E002` / `E003`).

### `_mod.gox` Path Aliases
Declare project-local component and stylesheet directories in `_mod.gox` (or `_mods.gox`) at the project root:

```text
map {
    root -> "./core/App.gox"
    ui   -> "./core/components/"
    css  -> "./core/styles/"
}
```

### Importing GoX Components (`from`)

```go
// Named component imports (optional `as` alias)
from "ui" use { Header, Badge as StatusBadge }

// Module namespace import (`<ui.Header />`)
from "ui" use ui
```

Components living inside the **same directory and `mod <name>`** can call one another directly without a `from` import (e.g. `<Hero />` inside another `mod ui` file).

### Importing CSS Stylesheets (`from`)

```go
// Single stylesheet from the `css` alias in `_mod.gox`
from "css" use "app.css"

// Multiple stylesheets from the same alias
from "css" use { "reset.css", "theme.css" }
```

---

## State, Events, and Bindings

- **Reactive state**:
  ```go
  state items = store.List()
  state input string = ""
  ```
- **Derived state (`derived`)**:
  ```go
  state selected = 0
  derived selectedProject = projects[selected]
  derived summary string = selectedProject.Name + " (" + selectedProject.Status + ")"
  ```
  Ordinary Go variables declared in a component body (`:=`) run **once at mount**, whereas `derived` declarations are initialized at mount and **automatically recomputed at the start of every render** (while remaining accessible to both event handlers and JSX). Multiple `derived` declarations can chain onto earlier `state` or `derived` values in top-to-bottom order. Multi-value Go returns are also supported: `derived val, ok = lookup()`.
- **Component lifecycle (`ctx.OnMount`)**:
  ```go
  ctx.OnMount(func() {
      go loadInitialData()
  })
  ```
  Runs once when the component first mounts (ideal for initial background fetches without a manual `initialized` state flag).
- **Server-to-browser events (`ctx.Emit`)**:
  ```go
  ctx.Update(func() {
      ctx.Emit("toast", map[string]any{"text": "Saved!"})
  })
  ```
  Delivers one-shot events in the next WebSocket patch and dispatches them in the browser as `window.dispatchEvent(new CustomEvent("gox:" + name, { detail: payload }))`.
- **Scoped client JS lifecycle (`ctx.ClientEffect`)**:
  ```go
  ctx.ClientEffect(`
      const onKey = (e) => {
          if ((e.metaKey || e.ctrlKey) && e.key === "k") {
              e.preventDefault();
              document.getElementById("search")?.focus();
          }
      };
      window.addEventListener("keydown", onKey);
      return () => window.removeEventListener("keydown", onKey);
  `)
  ```
  Runs the JS snippet when the component mounts in the browser and automatically invokes the returned cleanup function (`return () => ...`) when the component unmounts or the user navigates away (ideal for `Cmd+K` shortcuts, `IntersectionObserver` scroll-spy, `beforeinstallprompt`, `pagehide`, or `window.addEventListener("message", ...)`). Use `ctx.ClientEffectKey(key, js)` to re-run cleanup + mount whenever `key` changes.
- **JSX fragments (`<>...</>`) & nested `@go(...)`**:
  Return multiple sibling nodes or control-flow blocks without extra wrapper elements using `<>...</>`, and nest `@go(...)` blocks cleanly inside other `@go(...)` blocks.
- **Decentralized global/session flows (`flow`, `derived flow`)**:
  ```go
  flow cart = store.Cart
  derived flow count = store.CartCount
  ```
  Subscribes any component without `<Provider>` or prop drilling using isolated `Data` / `Ctrl` / `Actions` namespaces. See [docs/flow-state.md](flow-state.md) for session-isolated, shared real-time, derived, and batched updates.
- **Two-way form binding (`bind` vs. `bind:live`)**:
  - **Buffered (`bind={input}`)**: default for standard forms. Syncs field values on `click` or `submit` with zero WebSocket traffic while typing.
  - **Live debounced (`bind:live={search}` / `bind:live:300={search}`)**: syncs automatically after typing pauses (default `150ms` debounce, or custom milliseconds), and syncs immediately on `change` for `<select>` and `bool` checkboxes (`<input type="checkbox" bind:live={onlyOpen} />`). Focused inputs preserve unsent edits and cursor position across in-flight server patches (`seq`/`ack` + `activeElement` guard).
  - **Rich select controls**: For a portable `<select>`, keep option labels text-only, for example `<option value="blue">Blue</option>`. Browsers without support for `appearance: base-select` may discard a nested `<button>` with `<selectedcontent>` or an `<svg>` inside an `<option>` while parsing the HTML. If the resulting child count differs from the server markup, GoVex falls back to morphing the root for that update. This preserves the update but does not restore markup the browser discarded.
  - **Value types**: `string` state binds the raw field value and `bool` state binds a checkbox's `checked`. `int`, `int64` and `float64` state is parsed with `strconv.Atoi` / `strconv.ParseInt` / `strconv.ParseFloat`. Input that does not parse, such as an empty field, a lone `-`, `2.5` for an `int`, or `NaN` / `Inf` for a `float64`, is ignored and the state keeps its last valid value.
  - **Type inference**: Both forms of `bind` use the declared state type (`state total int64 = 0`) or infer it from a literal (`state qty = 1`, `state volume = 0.5`) or a component parameter (`state level = initial` with `initial int` or `initial int = 40`).
  - **Only rendered inputs accept values**: like event handlers, a binding is registered when its input renders. A bound input left out of the latest render, such as one inside a false `@go(if ...)` branch, ignores values sent for it until it renders again. On a reconnect, recovered values are applied in rounds, so a recovered checkbox that reveals another bound input also restores that input.
  ```html
  <input bind:live={search} placeholder="Search..." />
  <input type="checkbox" bind:live={onlyOpen} />
  <input type="number" bind:live={qty} />
  <input type="range" min="0" max="1" step="0.05" bind:live={volume} />
  ```
- **Server-side handlers**:
  - Click & form submit: `<button type="button" onClick={onSave}>Save</button>`, `<button type="button" onClick={() => onToggle(task.ID)}>Toggle</button>`, `<form onSubmit={onSave}>...</form>`
  - Live input & change events: `<input onInput={(v) => query = v} />` (debounced `150ms`), `<select onChange={(v) => filter = v}>...</select>`, or zero-arg handlers (`onChange={onCategory}`). A local closure such as `handleInput := func(v string) { query = v }` can also be passed directly as `onInput={handleInput}`.
  - Keyboard & focus events: `<input onKeyDown={(key string) => { if key == "Enter" { onSave() } }} />` receives the browser's `event.key` (`onKeyUp` too); `onFocus` / `onBlur` take zero-arg handlers and, like `focusin` / `focusout`, also fire when focus moves into or out of a child element.
  - **File uploads & drag-and-drop (built-in or custom route)**:
    - Built-in (`/_gox/upload`, zero JS): `<input type="file" multiple onUpload={handleFiles} upload:maxSize={10 << 20} upload:onProgress={(pct int, loaded int64, total int64) => progress = pct} upload:onError={(msg) => uploadErr = msg} />` or `<main onDropFiles={handleFiles}>` where `handleFiles` is `func(files []runtime.UploadFile)` (`Name`, `Size`, `MIME`, `SniffedMIME`, `TempPath`, plus `ReadAll()`, `Open()`, `SaveTo(dst)`, `Cleanup()`). Read `data-upload-*` metadata with `ctx.UploadMeta("chat")`, and configure per-session limits with `ctx.SetMaxUploadBytes(n)` (or `server.App.MaxUploadBytes`, default `32 MiB`). One request carries at most 64 files. A client of your own that posts to `/_gox/upload` has to send the `sid` and `id` fields before the first file. `Name` is reduced to a basename without control characters (invalid empty/dot names are rejected). `MIME` is client-declared; `SniffedMIME` is detected from the first 512 bytes and is only a best-effort clue, not a substitute for validating files in your handler. Temp files are cleaned up automatically after the handler returns.
    - Custom HTTP route: `<input type="file" multiple upload:to="/upload" data-upload-chat={chatID} upload:onDone={onDone} />` (also works on drop zones) posts `FormData` (`files` + any `data-upload-*` fields) to `/upload` and triggers `onDone()` over WebSocket.
- **Client-only events**:
  ```html
  <button type="button" onClick={@js(document.body.classList.toggle("dark"))}>Toggle Theme</button>
  ```
  Runs directly in the browser with zero WebSocket round-trip (`onClick`, `onInput`, `onChange`, etc. are all supported with `@js(...)`).
- **Background work and async loading (`ctx.Update`)**:
  Event handlers run one at a time on each tab's session worker, so they change `state` directly. A goroutine you start yourself, for a slow database or API call, a timer or a stream, must not touch `state` directly; it hands the change to `ctx.Update(func())`, which runs the function on the session worker and pushes one patch afterwards:
  ```go
  export component Report() {
      state status = "loading"
      state count = 0

      load := func() {
          rows, err := services.LoadRows(ctx.ReqCtx)
          ctx.Update(func() {
              if err != nil {
                  status = "failed: " + err.Error()
                  return
              }
              count = len(rows)
              status = "ready"
          })
      }
      go load()

      return (
          <p>{status} ({count} rows)</p>
      )
  }
  ```
  `ctx.Update` never blocks, so it can also be called from an event handler, from inside another update or while rendering. It returns `false`, without running the function, once the tab has disconnected and `ctx.ReqCtx` is cancelled, or when 1024 updates are already waiting for the session worker; a long-running goroutine (for example a ticker loop) should stop when `ctx.ReqCtx.Done()` closes. Queued updates run in the order they were queued, but there is no ordering between them and browser events, so an event can be handled before an update queued earlier. The function runs on the session worker like an event handler, so a panic in it is handled like a panic in an event handler, and it runs while the session holds its render lock: do slow work, such as I/O or `@js` evaluation, before calling `ctx.Update` and only apply the result inside it. During server-side rendering it also returns `false`: the page is rendered once, and the WebSocket session mounts the component again, which starts the goroutine again. In component tests (`MountTestComponent`) the function runs immediately on the calling goroutine; call `Render` to see the result.

- **Literal braces in JSX and SVG text**: Write `{"{"}` or `{"}"}` to display a brace, for example `<text>server {"{"}</text>`. A bare `{` starts an expression.

- **JSX comments**: Use `{/* Navigation */}` between tags to leave a note in the source. The comment produces no HTML. A comment inside an expression, as in `{/* label */ title}`, still lets the expression render.

- **Escaping and attributes**: `{expr}` is always HTML-escaped. To render markup you produced and trust, such as Markdown rendered in Go, return `runtime.HTML` (from `github.com/govex-go/govex/pkg/runtime`). Never wrap user input in it. Boolean attributes such as `disabled={busy}` are left out when the value is false.

- **Conditional ARIA attributes**: `aria-current={active ? "step" : ""}` omits the attribute when inactive and removes it on live updates. Only an empty string expression omits an `aria-*` attribute. A literal `aria-label=""` stays present, and `aria-expanded={false}` renders as `aria-expanded="false"`.

---

## Call a server function from an event handler

Declare a top-level `server func` when browser events need to run Go code on the server. In a client-compiled component, a call from an event handler is asynchronous and uses `/_gox/rpc`. Put the call in the handler, not in the component's render path; a render-time call prevents the component from being client-compiled.

A server function takes JSON-serializable arguments. It cannot have a receiver, type parameters, or variadic parameters. It may return nothing, a single value (including `error`), or `(T, error)`. Check the returned error before updating state. Try `govex build examples/rpc-echo --client-js`. The example uses only a fixed demonstration string and has no external dependencies.

## The Three `@` Bridges

| Directive | Purpose | Example |
| --- | --- | --- |
| `@go(...)` | Embed native Go control flow (`for`, `if`, `switch`, local vars) inside HTML. | `@go(for _, item := range items { <li>{item.Title}</li> })` |
| `@js(...)` / `@js[T](...)` | Execute browser JS from Go logic with explicit `$var` injection. | `name := @js[string](window.prompt("Rename:", $current))` |
| `@style(...)` | Declare CSS rules directly inside a `.gox` file (module-level or component-level). | `@style( .card { padding: 16px; } )` |

Only variables prefixed with `$` inside `@js(...)` are serialized and forwarded to the client, preventing accidental leakage of server-side objects such as database handles or tokens.

---

## Diagnostic Codes

Vex and the LSP emit structured diagnostics across `.gox` and `_mod.gox` files:

| Code | Severity | Meaning |
| --- | --- | --- |
| `E000` | Error | `.gox` syntax or parse error. |
| `E001` | Error | Unknown `_mod.gox` alias or missing `.gox` module in `from "..." use ...`. |
| `E002` | Error | `_mod.gox` alias used inside a Go `import` statement. |
| `E003` | Error | `.css` file or relative path (`./`, `../`) used inside a Go `import` statement. |
| `E004` | Error | Invalid or missing `.css` file in `from "<alias>" use "<file>.css"`. |
| `E005` | Error | Invalid Go syntax in top-level Go declaration (`type`, `const`, `var`, `func`). |
| `E006` | Error | Legacy `"gox/styles"` import (use `"govex/styles"`) or virtual shorthand (`"govex/runtime"`, `"govex/router"`, etc.) used inside a plain `.go` file instead of the full Go module path. |
| `E010` | Error | Reserved GoVex package alias in `_mod.gox` (e.g. `styles`, `runtime`, `server`). |
| `E011` | Error | Alias conflicts with a Go standard library package name in `_mod.gox`. |
| `E012` | Error | Alias name in `_mod.gox` is not lowercase. |
| `E013` | Error | Duplicate alias definition in `_mod.gox`. |
| `E020` | Error | Target path in `_mod.gox` does not exist on disk. |
| `E021` | Error | Absolute path or path escaping project root (`..`) in `_mod.gox`. |
| `W022` | Warning | Multiple aliases in `_mod.gox` point to the exact same path. |
| `E030` | Error | `mod <name>` declaration mismatches the `_mod.gox` directory alias or expected module. |
| `E031` | Error | Referenced component is not exported (`export component`) or not found. |
| `E032` | Error | Circular dependency detected across GoX modules. |
| `E033` | Error | Component call omits a required parameter: no `attr="..."` for it and no remaining attribute to fill it by position. |
| `E034` | Error | Content is placed inside a component (e.g. `<Card><p>Hi</p></Card>`) that does not declare a `children runtime.Children` parameter. |

### Component children / slots (`runtime.Children`)

To accept nested JSX inside a component tag (`<Card><p>Hi</p></Card>`), declare a `children runtime.Children` parameter (optionally defaulting to `nil` so `<Card />` also works without children) and render `{children}` in the template:

```go
import "govex/runtime"

export component Card(title string, children runtime.Children = nil) {
    return (
        <div class="card">
            <h2>{title}</h2>
            @go(if children != nil {
                <div class="body">{children}</div>
            })
        </div>
    )
}
```

When a parent re-renders with updated nested content, GoVex refreshes `children` while preserving the child component's internal `state`.
| `W033` | Warning | Top-level Go variable in a component body reads reactive state at mount only (suggests `derived`). |
| `E038` | Error | Bare text or `{expr}` placed directly inside `@go(...)` without an HTML element wrapper (not rendered). |
| `E039` | Error | JSX element placed inside `{expr}` (move JSX outside `{...}` or into `@go(...)`). |
| `E040` | Error | Importing `<mod>/internal/...` from `.gox` without a root `main.go` (use `server/` or add a root `main.go`). |
| `W034` | Warning | `<img>` element is missing an `alt` attribute (`alt=""` is allowed for decorative images). |
| `W035` | Warning | `<button>` element is missing or has an invalid `type` attribute (`button`, `submit`, or `reset`). |
| `W036` | Warning | `<a>` or `<router.Link>` has an interactive `onClick` handler without a valid `href`/`to` destination, or vice versa. |
| `W037` | Warning | Non-hidden `<input>`, `<select>`, or `<textarea>` has no accessible name: no non-empty `aria-label`, `aria-labelledby`, or `title`, no enclosing `<label>`, and no `<label for="...">` that matches its `id`. Inputs of type `hidden`, `submit`, `reset`, `button`, `image`, or a dynamic `type={...}` are skipped. |
| `W038` | Warning | `<div>` or `<span>` has an `onClick` handler without an interactive `role` (not `presentation`/`none`) and a `tabindex`; prefer `<button type="button">`. |
| `W040` | Warning | A component declares more than seven props, excluding `children` and `nav`. Group related props in a struct or use `pkg/flow` for shared state. For an intentional exception, put `// @gox-ignore W040` above the component. |
| `W041` | Warning | A named `from ... use` import is unused. Reference its local name (the alias after `as`, when present) in a component or route, or remove it from the list. |
| `W042` | Warning | Two named imports bind the same local name in one file. Remove the duplicate or give the symbols distinct aliases. |
