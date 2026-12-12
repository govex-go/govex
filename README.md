<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/media/logo-dark.png" />
    <source media="(prefers-color-scheme: light)" srcset="docs/media/logo-light.png" />
    <img alt="GoVex logo" src="docs/media/logo-light.png" width="380" />
  </picture>
</p>

<p align="center">
  <img alt="License: MIT" src="https://img.shields.io/badge/license-MIT-blue" />
  <img alt="Go 1.22+" src="https://img.shields.io/badge/go-1.22%2B-00ADD8" />
  <img alt="Status: experimental" src="https://img.shields.io/badge/status-experimental-orange" />
</p>

GoVex is an experimental, Go-first full-stack web UI framework powered by **Vex**, a custom `.gox` (_Go XML / Go Markup eXtension_) to `.go` compiler. It compiles single-file Go components into a standalone native binary with **zero Node.js**, **zero external runtime dependencies**, and **zero bundler**.

![GoVex Studio SPA routing tour: persistent layout state, dynamic params, nested sub-routers, Go guards, and SSR 404](docs/media/routing-tour.gif)

_Multi-page SPA routing in [`examples/studio`](examples/studio): persistent layout state, `{id}` and `{path...}` params, nested `mod __route__` groups, native Go guards, and SSR 404 fallback over WebSocket._

> Want to try it right now? Browse the live **[GoVex Showcase Website](https://newoxanamerym.github.io/GoVex/)**, run [`examples/hello`](examples/hello) or [`examples/studio`](examples/studio), or check out the full CRUD app in **[GoXDemo](https://github.com/newoxanamerym/GoXDemo)**.
>
> _Note: The GitHub Pages site is a static pre-rendered export of [`website/`](website) (dark mode, navigation, and `@js` actions work in the browser; for live WebSocket state updates in `LivePlayground`, run `govex dev website` locally)._

---

## Why GoVex

- **Single-file `.gox` components compiled to Go**: `.gox` (_Go Markup eXtension_) templates compile via Vex into plain Go functions writing directly to `io.Writer`.
- **Zero boilerplate**: No `main.go`, `package.json`, or Vite/Webpack pipeline required. `govex build` embeds the server, runtime, and UI into one standalone binary.
- **Zero external runtime dependencies**: The CLI, Vex compiler, RFC 6455 WebSocket server, `govex/styles` engine, and LSP server use only the Go standard library.
- **Three explicit `@` boundaries**:
  - `@go(...)`: Native Go control flow (`for`, `if`, `switch`) embedded directly in HTML markup.
  - `@js(...)` / `@js[T](...)`: Explicit browser interop with mandatory `$var` Go-to-JS injection (preventing accidental server data leaks).
  - `@style(...)` / `from "css" use "..."`: Scoped or global native CSS injected automatically.
- **Responsive by Design (`govex/styles`)**: Flutter-inspired typed Go structs supporting `Sm`, `Md`, `Lg`, `Xl` breakpoints, `Hover`, `Focus`, `Active`, `Dark`, `@container` queries, and layout helpers (`AutoGrid`, `Stack`, `Fluid`), compiled into deduplicated native CSS with **zero JavaScript overhead**.
- **Built-in Multi-Page Routing (`_app.gox` & `govex/router`)**: Zero-dependency stdlib radix-tree router with persistent layouts (`<router.Outlet />`), typed dynamic params (`{id}`, `{path...}`), modular `mod __route__` sub-routers, native Go route guards, custom `<head>` tags, and embedded static assets.
- **Decentralized State Management (`govex/flow`)**: Type-safe global/session state with collision-free `Data / Ctrl / Actions` namespaces, session-isolated memory vaults, opt-in real-time `DefineShared` multi-tab sync, `derived flow`, and automatic render `Batch`.
- **Built-in IDE & Dev Tooling**: Hot-reload proxy (`govex dev`) with a browser error overlay, plus a built-in LSP backed by `gopls` and a VS Code extension (`govex_ext.vsix`).

### Why not `templ` + `htmx`?

`templ` and `htmx` are mature, production-proven, and the right choice today if you want stateless HTTP endpoints and battle-tested stability. GoVex explores a different point in the design space: a **stateful, LiveView-style component model** in Go:

- **No endpoint & selector plumbing**: Components own local `state`, `derived` values, and Go event closures (`onClick={() => filter = cat}`) directly, without writing custom HTTP routes, request parsing glue, or coordinating `hx-target` / `hx-swap-oob` selectors when one state change updates multiple parts of the UI.
- **Automatic DOM morphing & child reconciliation**: State changes re-render and morph the DOM in place while preserving input focus and reusing unchanged child component instances.
- **Explicit, typed Go ↔ Browser interop**: Go handlers can invoke browser APIs and await typed return values (`title := @js[string](window.prompt("Rename:", $current))`) with mandatory `$var` whitelisting, while pure UI actions (`onClick={@js(...)}`) run strictly in the browser with zero server round-trip.
- **Single zero-dependency toolchain**: The compiler, typed responsive CSS (`govex/styles`), WebSocket runtime, hot-reload dev proxy (`govex dev`), and LSP ship in one pure-Go stdlib binary with no Node.js or CSS bundler.

### How reactivity works (and tradeoffs)

- **Server-driven handlers (`/_gox/ws`)**: Regular Go handlers (`onClick={...}`, `onSubmit={...}`) run on the Go server over a persistent WebSocket. Each tab gets a serialized, bounded event queue (preventing state races), updates `state` / `derived`, prunes stale handlers and child instances on render, and pushes a patch morphed into the DOM by the ~3 KB `client.js`.
- **Client-side fast paths**: `bind={...}` inputs buffer locally in the browser (zero WebSocket round-trip per keystroke; flushed on the next event), and `onClick={@js(...)}` executes 100% client-side with zero network latency.
- **Latency**: Server-handled events cost `1×` network RTT (typically ~20–60 ms on regional servers). That works well for CRUD apps, dashboards, and internal tools, and is not intended for offline-first apps or 60 fps canvas/drag interactions (which belong in `@js(...)`).
- **Per-user state & current tradeoffs**: Each open tab holds one lightweight session in server RAM (reaped automatically via 25 s heartbeat pings, 60 s read timeouts, and 10 s write deadlines). On a WebSocket reconnect in production, in-DOM `bind=` form inputs are resynchronized in memory (with zero browser storage or page reload), while non-bound transient `state` resets on restart, so durable data should live in a database/store and horizontal scaling requires sticky sessions. Patches currently send the root component's rendered HTML to be morphed on the client (static/dynamic template diffing is planned).

---

## Quick Example

```go
mod app

import (
    "strconv"
    "govex/styles"
)

export component App() {
    state count = 0

    cardStyle := styles.Style{
        MaxWidth: "460px",
        Margin:   "40px auto",
        Padding:  styles.Px(20),
        Radius:   styles.Px(12),
        Border:   styles.Border(1, styles.Colors.Gray200),
        Bg:       styles.Colors.White,
        Md:       &styles.Style{Padding: styles.Px(32)},
        Dark:     &styles.Style{Bg: styles.Colors.Gray900, Color: styles.Colors.White},
    }

    btnStyle := styles.Style{
        Padding: styles.EdgeXY(styles.Px(10), styles.Px(16)),
        Radius:  styles.Px(8),
        Border:  "0",
        Bg:      styles.Colors.Blue600,
        Color:   styles.Colors.White,
        Cursor:  "pointer",
        Hover:   &styles.Style{Bg: styles.Colors.Blue500},
    }

    onIncrement := func() {
        count++
    }

    return (
        <main style={cardStyle}>
            <h1>GoVex Counter</h1>
            <p>Current value: {strconv.Itoa(count)}</p>
            <button style={btnStyle} type="button" onClick={onIncrement}>Increment</button>
        </main>
    )
}
```

> [!TIP]
> **Keep `.gox` components clean by modularizing styles:** Inline `styles.Style{...}` structs work well for small single-file snippets, but real projects should extract styles into a dedicated Go theme package (`core/theme/styles.go`) or external CSS files (`core/styles/*.css` via `from "css" use "app.css"`). `govex init` sets up `core/theme/styles.go` automatically so your `.gox` files focus purely on logic and markup. See [`examples/flowcart`](examples/flowcart) and [Sharing Styles Across Components](docs/styling-and-responsive.md#sharing-styles-across-gox-components-via-a-go-package).

---

## Responsive by Design (`govex/styles`)

Layouts, responsive grids (`AutoGrid`, `Stack`, `Fluid`), breakpoints (`Sm`, `Md`, `Lg`, `Xl`), and `Dark` mode are authored as typed Go structs and compiled into deduplicated native CSS with zero JavaScript overhead:

![GoVex Studio responsive showcase across Desktop (1200x760 Light, 3 columns), Tablet (700x780 Light, 2 columns), and Mobile (390x780 Dark, 1 column)](docs/media/responsive-devices.png)

_The same [`examples/studio`](examples/studio) page adapting across desktop, tablet, and mobile viewports using `styles.AutoGrid` and `Dark` styles. See [Styling and Responsive Design](docs/styling-and-responsive.md) for the full API._

---

## Multi-Page Routing

Multi-page apps define their HTML shell, static asset directory, and route tree declaratively in `_app.gox`, backed by the stdlib radix-tree router in `govex/router`:

```go
mod __app__

from "pages"   use { Home, ProjectDetail, Docs, NotFound }
from "layouts" use { Main }
from "admin"   use { AdminRoutes }

app {
    lang          = "en"
    title         = "GoVex Studio"
    titleTemplate = "%s | GoVex Studio"
    static        = "./public"

    head (
        <link rel="icon" type="image/svg+xml" href="/favicon.svg" />
    )
}

routes {
    layout Main

    "/"               -> Home
    "/projects/{id}"  -> ProjectDetail
    "/docs/{path...}" -> Docs
    "/admin"          -> AdminRoutes
    "/home"           => "/"
    _                 -> NotFound
}
```

![GoVex routing highlights: dynamic params with local state, nested mod __route__ sub-routers, native Go route guards, and SSR 404 fallback](docs/media/routing-highlights.png)

_See the [Routing and Multi-Page Apps](docs/routing.md) guide and the complete runnable project in [`examples/studio`](examples/studio)._

---

## Quick Start

### 1. Install GoVex CLI

Download a prebuilt standalone binary for Linux, macOS, or Windows from Releases, or build directly from source (Go 1.22+):

```bash
git clone https://github.com/newoxanamerym/GoVex.git
cd GoVex
go build -o govex ./cmd/govex
```

### 2. Run the Example App

```bash
go run ./cmd/govex dev examples/hello --port 6543
```

To check the example's Vex sources without building a binary, run `go run ./cmd/govex check examples/hello`.

Build a production standalone binary:

```bash
go run ./cmd/govex build examples/hello -o dist/hello
./dist/hello
```

---

## Examples

| Example                                                        | What it shows                                                                                                                                                 |
| -------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| [`examples/hello`](examples/hello)                             | Minimal app in this repository. Start here.                                                                                                                   |
| [`examples/landing`](examples/landing)                         | A mini showcase site: sticky navigation, filterable project grid, contact form, responsive layout and dark mode.                                              |
| [`examples/studio`](examples/studio)                           | Multi-page app with `_app.gox`, persistent layouts, `{id}` / `{path...}` params, `mod __route__` sub-routers, Go guards, static assets, and dark mode.        |
| [`examples/flowcart`](examples/flowcart)                       | Modular architecture showcase: separated `core/theme/styles.go`, `pkg/flow` (`Data / Ctrl / Actions`, `DefineShared`, `derived flow`, `Batch`), `bind:live`, `onChange`, and `_app.gox` fade transitions. |
| [`examples/collab-board`](examples/collab-board)               | Real-time collaborative board: `DefineSharedWithActions(...).WithHistory(40)`, live Undo/Redo driven by `CanUndo` / `CanRedo`, and a modular `core/theme` + `core/store` layout. |
| [`examples/notes`](examples/notes)                             | Notes that survive a server restart: an atomic JSON file store (temp file, `fsync`, rename) in a plain stdlib Go package, one mutex for all tabs, and store tests run with `-race`. |
| [GoXDemo (TaskFlow)](https://github.com/newoxanamerym/GoXDemo) | A complete CRUD app: modal forms with `bind=`, `state` and `derived`, a Go service layer, multi-file components, dark mode, and a delete confirmation dialog. |

### Live Reload & Full CRUD Demo (TaskFlow)

[![GoVex dev demo: TaskFlow served with hot reload, then add, complete, delete and dark mode](docs/media/demo.gif)](docs/media/demo.mp4)

_`govex dev` compiling and serving [TaskFlow](https://github.com/newoxanamerym/GoXDemo), a full CRUD app with hot reload, `bind=` modal forms, and dark mode (click for the 36 s video)._

### Anatomy of a multi-file app

```text
my-app/
├── _mod.gox            # module map (root, ui, services)
├── go.mod
└── core/
    ├── App.gox         # root component  (mod app)
    ├── components/     # shared components (mod ui)
    └── services/       # plain Go packages, e.g. store.go
```

```text
// _mod.gox
map {
    root     -> "./core/App.gox"
    ui       -> "./core/components/"
    services -> "./core/services/"
}
```

```go
// core/App.gox
mod app

from "ui" use { TopBar, PageFooter }

import "myapp/core/services"
```

Components are exported with `export component`, imported with `from "<module>" use { ... }`, and plain Go packages are imported with the usual `import`.

---

## Documentation

| Document                                                        | Topic                                                                                     |
| --------------------------------------------------------------- | ----------------------------------------------------------------------------------------- |
| [Getting Started](docs/getting-started.md)                      | Installation, CLI commands, project layout, and VS Code setup                             |
| [Editor Setup](docs/editors.md)                                 | GoX language-server setup for Neovim, Helix, and Emacs                                     |
| [Syntax and Imports](docs/syntax-and-imports.md)                | `.gox` structure, `_mod.gox`, `@go`/`@js`/`@style`, reactivity, diagnostics               |
| [Decentralized State Management](docs/flow-state.md)           | `govex/flow`: `Data / Ctrl / Actions`, session vaults, `DefineShared`, `derived flow`, `Batch` |
| [Routing and Multi-Page Apps](docs/routing.md)                  | `_app.gox`, radix-tree routes, persistent layouts, `mod __route__`, guards, static assets |
| [Styling and Responsive Design](docs/styling-and-responsive.md) | `govex/styles`, breakpoints, states, container queries, zero-JS CSS pipeline              |
| [Testing Components](docs/testing-components.md)                | In-memory component testing harness, bound inputs, handlers, and `@js` stubs              |
| [Architecture](docs/architecture.md)                            | Compiler pipeline, embedded SDK, runtime reconciliation, WebSocket & LSP design           |

---

## Project Status & Contributing

GoVex is **early-stage and experimental**. APIs and syntax may evolve based on real-world usage and contributor feedback.

### What works today

- Single-file `.gox` components compiled to Go, with a standalone binary from `govex build`
- `govex dev`: hot reload and a browser error overlay
- Reactivity with `state` and `derived`, buffered `bind={...}`, live debounced `bind:live={...}`, and `onInput` / `onChange` events
- Project scaffolding via `govex init [dir]` with modular `core/theme/styles.go` layout
- Decentralized state management (`pkg/flow`, `flow` and `derived flow`) with `Data / Ctrl / Actions`, session vaults, and real-time `DefineShared` fan-out
- `@go`, `@js` and `@style` boundaries
- `govex/styles`: typed styles with breakpoints, `Hover`/`Focus`/`Dark` states and layout helpers
- Multi-file apps through `_mod.gox`, with ordinary Go packages as services and theme modules
- Compiler diagnostics, including `W033` stale derived warnings and `W034`-`W038` accessibility lint checks
- [In-memory component tests](docs/testing-components.md) for rendered HTML, styles, bound inputs, and handlers
- LSP and a VS Code extension
- Multi-page SPA/SSR routing (`_app.gox`, `govex/router`) with persistent layouts, page transitions (`none`, `fade`, `slide`), dynamic params, `mod __route__` sub-routers, Go route guards, `<head>` config, static assets, `data-gox-state` connection tracking, and jittered WebSocket reconnects

### Not covered yet (help wanted)

- Data loading and asynchronous work from components
- Persistence patterns beyond in-memory services
- Deployment guides for the standalone binary
- Editor support beyond VS Code

### How to contribute

Thanks for considering contributing to GoVex.

- Read [CONTRIBUTING.md](CONTRIBUTING.md) for the codebase map, testing instructions (`go test -count=1 -race ./...`), and open improvement areas.
- Looking for a first task? See the issues labelled [`good first issue`](https://github.com/newoxanamerym/GoVex/labels/good%20first%20issue) and [`help wanted`](https://github.com/newoxanamerym/GoVex/labels/help%20wanted).
- New examples, documentation fixes and bug reports are all welcome.
- Licensed under the [MIT License](LICENSE).

---

## Contributors

A huge thank you to everyone who has contributed code, tests, bug fixes, documentation, examples, and feedback to GoVex. Every PR and issue review pushes this project forward!

[![GoVex Contributors](https://contrib.rocks/image?repo=newoxanamerym/GoVex)](https://github.com/newoxanamerym/GoVex/graphs/contributors)

### Community & Core Contributors

- [@ktwu1997](https://github.com/ktwu1997): `ctx.Update` goroutine-safe async updates, SSR/WS buffer pooling, LSP quick fixes (`W033`/`E031`), `bind=` pruning, `flow.WithEqual`, accessibility lints (`W037`/`W038`), typed `styles` layout/transform fields, numeric `bind`, keyboard/focus delegation, ETag/gzip, and RFC 6455 WS tests ([#61](https://github.com/newoxanamerym/GoVex/pull/61), [#62](https://github.com/newoxanamerym/GoVex/pull/62), [#63](https://github.com/newoxanamerym/GoVex/pull/63), [#64](https://github.com/newoxanamerym/GoVex/pull/64), [#66](https://github.com/newoxanamerym/GoVex/pull/66), [#75](https://github.com/newoxanamerym/GoVex/pull/75), [#108](https://github.com/newoxanamerym/GoVex/pull/108), [#110](https://github.com/newoxanamerym/GoVex/pull/110), [#111](https://github.com/newoxanamerym/GoVex/pull/111), [#112](https://github.com/newoxanamerym/GoVex/pull/112), [#118](https://github.com/newoxanamerym/GoVex/pull/118))
- [@mrigankad](https://github.com/mrigankad): new GoVex website (home, docs reader, live examples), `MountTestRouter`, `pkg/runtime` trusted HTML & scoped nested state, scroll restoration / `#hash` / `<router.Link exact>`, view-transition fix, and `data-gox-state` reconnect jitter ([#41](https://github.com/newoxanamerym/GoVex/pull/41), [#49](https://github.com/newoxanamerym/GoVex/pull/49), [#113](https://github.com/newoxanamerym/GoVex/pull/113), [#114](https://github.com/newoxanamerym/GoVex/pull/114), [#115](https://github.com/newoxanamerym/GoVex/pull/115), [#116](https://github.com/newoxanamerym/GoVex/pull/116), [#117](https://github.com/newoxanamerym/GoVex/pull/117))
- [@flaviomartil](https://github.com/flaviomartil): WebSocket Origin allowlist & rate limiting, graceful `SIGTERM`/`SIGINT` shutdown, per-page dynamic `<head>`/`og:*` metadata, `data-gox-pending`, SPA `aria-live` accessibility, `govex doctor`, LSP Go-to-Definition & Hover, typed CSS Grid/UX styles, and `examples/collab-board` ([#99](https://github.com/newoxanamerym/GoVex/pull/99), [#100](https://github.com/newoxanamerym/GoVex/pull/100), [#101](https://github.com/newoxanamerym/GoVex/pull/101), [#102](https://github.com/newoxanamerym/GoVex/pull/102), [#103](https://github.com/newoxanamerym/GoVex/pull/103), [#104](https://github.com/newoxanamerym/GoVex/pull/104), [#105](https://github.com/newoxanamerym/GoVex/pull/105), [#106](https://github.com/newoxanamerym/GoVex/pull/106), [#107](https://github.com/newoxanamerym/GoVex/pull/107))
- [@friedman-max](https://github.com/friedman-max): opt-in bounded undo/redo (`WithHistory`), router/styles benchmarks, compiled website route tests, Neovim/Helix/Emacs LSP docs, CSS placeholder fix, modfile comment diagnostics, and portable module versions ([#18](https://github.com/newoxanamerym/GoVex/pull/18), [#65](https://github.com/newoxanamerym/GoVex/pull/65), [#70](https://github.com/newoxanamerym/GoVex/pull/70), [#77](https://github.com/newoxanamerym/GoVex/pull/77), [#84](https://github.com/newoxanamerym/GoVex/pull/84), [#85](https://github.com/newoxanamerym/GoVex/pull/85), [#86](https://github.com/newoxanamerym/GoVex/pull/86))
- [@Daronely](https://github.com/Daronely): keyed list DOM morphing (`data-gox-key`), focus/selection restoration on replaced nodes, and bound `<select>` sync ([#89](https://github.com/newoxanamerym/GoVex/pull/89))
- [@Furox-Art](https://github.com/Furox-Art): `PORT` env var support in generated `main` and typed `LetterSpacing`/`FlexGrow`/`FlexShrink` style fields ([#82](https://github.com/newoxanamerym/GoVex/pull/82), [#83](https://github.com/newoxanamerym/GoVex/pull/83))
- [@jay23606](https://github.com/jay23606): `govex init --template flow` and `pkg/flow.Derived3` test coverage ([#76](https://github.com/newoxanamerym/GoVex/pull/76), [#78](https://github.com/newoxanamerym/GoVex/pull/78))
- [@ab01fazl1](https://github.com/ab01fazl1): `pkg/flow` integration tests and testing guide for `MountTestComponent` / `MountTestRouter` ([#109](https://github.com/newoxanamerym/GoVex/pull/109))
- [@ryzetv7505](https://github.com/ryzetv7505): standard Go HTTP middleware (`App.Use`) and custom `Handle`/`HandleFunc` support on `server.App` ([#60](https://github.com/newoxanamerym/GoVex/pull/60))
- [@FranklinNexus](https://github.com/FranklinNexus): `govex check` command and CLI subcommand test suite ([#39](https://github.com/newoxanamerym/GoVex/pull/39), [#40](https://github.com/newoxanamerym/GoVex/pull/40))
- [@suirindo](https://github.com/suirindo): in-memory component testing harness (`MountTestComponent`) ([#27](https://github.com/newoxanamerym/GoVex/pull/27))
- [@risoweb](https://github.com/risoweb): `internal/diag` unit test suite ([#31](https://github.com/newoxanamerym/GoVex/pull/31))
- [@zetad2](https://github.com/zetad2): compiler modularization, WebSocket origin validation and context propagation, documentation, and landing example ([#1](https://github.com/newoxanamerym/GoVex/pull/1), [#8](https://github.com/newoxanamerym/GoVex/pull/8), [#10](https://github.com/newoxanamerym/GoVex/pull/10), [#50](https://github.com/newoxanamerym/GoVex/pull/50))
- Core & early contributors: [@newoxanamerym](https://github.com/newoxanamerym), [@supper-coder](https://github.com/supper-coder), [@iDevo-ll](https://github.com/iDevo-ll), [@loanhakim](https://github.com/loanhakim)

See the full auto-updated roster in [CONTRIBUTORS.md](CONTRIBUTORS.md).

Want to see your name and avatar here? Pick any [`good first issue`](https://github.com/newoxanamerym/GoVex/labels/good%20first%20issue) or [`help wanted`](https://github.com/newoxanamerym/GoVex/labels/help%20wanted) issue, report a bug, or share an idea!
