<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/media/logo-dark.png" />
    <source media="(prefers-color-scheme: light)" srcset="docs/media/logo-light.png" />
    <img alt="GoVex" src="docs/media/logo-light.png" width="280" />
  </picture>
</p>

<p align="center">
  <a href="https://govex-website.onrender.com">Website</a> ·
  <a href="docs/getting-started.md">Docs</a> ·
  <a href="#examples">Examples</a> ·
  <a href="https://github.com/newoxanamerym/GoVex/discussions">Discussions</a> ·
  <a href="CONTRIBUTING.md">Contributing</a>
</p>

<p align="center">
  <a href="LICENSE"><img alt="License: MIT" src="https://img.shields.io/badge/license-MIT-0057FF" /></a>
  <img alt="Go 1.22+" src="https://img.shields.io/badge/go-1.22%2B-00ADD8" />
  <a href="https://github.com/newoxanamerym/GoVex/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/newoxanamerym/GoVex/actions/workflows/ci.yml/badge.svg?branch=master" /></a>
  <a href="https://github.com/newoxanamerym/GoVex/releases"><img alt="Latest release" src="https://img.shields.io/github/v/release/newoxanamerym/GoVex?color=0057FF" /></a>
  <img alt="Status: experimental" src="https://img.shields.io/badge/status-experimental-orange" />
  <a href="https://github.com/newoxanamerym/GoVex/stargazers"><img alt="GitHub stars" src="https://img.shields.io/github/stars/newoxanamerym/GoVex?style=social" /></a>
</p>

<p align="center">
  <em>Help us reach more Go developers and grow the GoVex community. <a href="https://github.com/newoxanamerym/GoVex">Star this repo!</a></em>
</p>

![Write the whole web app in Go. Components, state and styles in Go. One binary to ship. No Node.js to install.](docs/media/readme/hero.png)

GoVex is a web framework for Go. You write components in `.gox` files, where markup, state and Go functions sit together. **Vex**, its compiler, turns them into ordinary Go, and you get one binary with the server and your assets inside. State lives on the server, and the page updates over a WebSocket.

![Dragging two sliders changes the amount each person pays. The source is beside it, and the messages between browser and server are below.](docs/media/readme/demo.gif)

_A live component from the [website](website), next to its source and the messages it sends._

> [!NOTE]
> GoVex is early and experimental. Expect parts of it to change.

## Quick start

You need [Go 1.22 or newer](https://go.dev/dl/).

Install `govex` with the install script (Linux/macOS):

```bash
curl -fsSL https://raw.githubusercontent.com/newoxanamerym/GoVex/master/scripts/install.sh | sh
```

Or on Windows (PowerShell):

```powershell
irm https://raw.githubusercontent.com/newoxanamerym/GoVex/master/scripts/install.ps1 | iex
```

Or install via Go:

```bash
go install github.com/newoxanamerym/GoVex/cmd/govex@latest
```

Then create and run your first app:

```bash
govex init my-app
govex dev my-app
```

Open http://localhost:3000 and edit `core/pages/Home.gox`. Each save rebuilds the app and reloads the page, and a mistake is shown in the browser until you fix it.

![Editing App.gox while the page is open. The heading changes after a save, a wrong closing tag is reported with its line number, and the page returns after the fix.](docs/media/readme/live-reload.gif)

![Pulse dashboard built with GoVex and govex-icons installed via govex add, shown side-by-side with its .gox source.](https://github.com/user-attachments/assets/e1fc8cfd-995b-4876-bdcb-023663dbcedc)

_Pulse dashboard built with GoVex and [`govex-icons`](https://github.com/newoxanamerym/govex-icons) installed via `govex add`._

When you are ready to ship:

```bash
govex build my-app
```

That writes one binary to `my-app/dist`. You can also download the CLI from [Releases](https://github.com/newoxanamerym/GoVex/releases), and [Getting Started](docs/getting-started.md) covers VS Code and every command.

## Your first component

```go
mod app

export component App() {
    state count = 0

    return (
        <main>
            <h1>{count} clicks</h1>
            <button type="button" onClick={() => count++}>Add one</button>
        </main>
    )
}
```

`state` is an ordinary Go variable, and `onClick` runs a Go function on the server. There is no route, handler or fetch call to write in between.

## A whole app, start to finish

[Huddle Board](examples/collab-board) creates, edits, moves and deletes cards, with undo. Everyone who has it open sees the same board.

![Adding a card, renaming it, moving it to Done, deleting another card and undoing that](docs/media/readme/tasks.gif)

The board is one shared value in Go. Undo, redo and updating every open tab come with it:

```go
var Board = flow.DefineSharedWithActions("collab-board", initialBoard, actions).WithHistory(40)
```

[Watch the one minute tour](docs/media/readme/tour.mp4) for this, live reload, routes and styles in a single video.

## Every route in one file

`_app.gox` maps each address to a component. Parameters arrive as typed Go arguments, layouts stay in place between pages, and a guard is a Go function that can send people elsewhere.

![Moving through the Studio example while the matching line of its routes is highlighted](docs/media/readme/routes.gif)

_This is [`examples/studio`](examples/studio). Read [Routing](docs/routing.md) for layouts, sub-routers, redirects and 404 pages._

## Styles are Go too

A style is a Go value, so your editor completes it and the compiler checks it. Breakpoints, hover, focus and dark mode are fields on the same value.

![The FlowCart example going from three columns on a desktop to one on a phone, then to its dark theme](docs/media/readme/responsive.gif)

```go
ProductGrid = styles.AutoGrid("260px", "28px 24px")

Panel = styles.Style{
    Padding: styles.Px(20),
    Md:      &styles.Style{Padding: styles.Px(32)},
    Dark:    &styles.Style{Bg: styles.Colors.Gray900, Color: styles.Colors.White},
}
```

_This is [`examples/flowcart`](examples/flowcart). Read [Styling](docs/styling-and-responsive.md) for the rest._

## Go does the work

Each of these is a small app on the [website](website). Click one to read its source.

<table>
  <tr>
    <td width="50%" valign="top">
      <a href="website/core/demos/WorkerPool.gox"><img alt="Squares filling in as two, then eight workers finish 48 jobs" src="docs/media/readme/worker-pool.gif" width="100%" /></a>
      <br /><b>Goroutines, live.</b> Workers read from a channel, and <code>ctx.Update</code> puts their progress on the page.
    </td>
    <td width="50%" valign="top">
      <a href="website/core/demos/TinySheet.gox"><img alt="A spreadsheet whose totals follow a new price and a new formula" src="docs/media/readme/tiny-sheet.gif" width="100%" /></a>
      <br /><b>The standard library as your backend.</b> The formulas are read by <code>go/parser</code>.
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <a href="website/core/demos/Fractal.gox"><img alt="Zooming into the Mandelbrot set one click at a time" src="docs/media/readme/fractal.gif" width="100%" /></a>
      <br /><b>Pictures on demand.</b> Every click draws a new PNG in a few milliseconds.
    </td>
    <td width="50%" valign="top">
      <a href="website/core/demos/Minesweeper.gox"><img alt="A game of Minesweeper" src="docs/media/readme/minesweeper.gif" width="100%" /></a>
      <br /><b>Secrets stay on the server.</b> The browser only gets the squares you open, never the mines.
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <a href="website/core/demos/PackageSearch.gox"><img alt="A list of Go packages filtering while someone types" src="docs/media/readme/package-search.gif" width="100%" /></a>
      <br /><b>Live input.</b> <code>bind:live</code> sends what people type to a Go function.
    </td>
    <td width="50%" valign="top">
      <a href="website/core/demos/UndoBoard.gox"><img alt="Cards moving across a board, then undo and redo" src="docs/media/readme/undo-board.gif" width="100%" /></a>
      <br /><b>Undo and redo.</b> Add <code>WithHistory</code> to a flow.
    </td>
  </tr>
  <tr>
    <td colspan="2">
      <a href="website/core/demos/PixelWall.gox"><img alt="Two browser windows painting the same pixel wall" src="docs/media/readme/shared-wall.gif" width="100%" /></a>
      <br /><b>Shared state.</b> Two browsers paint the same wall. It is one <code>DefineShared</code> in Go.
    </td>
  </tr>
</table>

## What is in the box

| Part | What you get |
| --- | --- |
| **Components** | `.gox` files with `state`, `derived` values, two-way `bind` and Go control flow with `@go(...)` |
| **State** | [`govex/flow`](docs/flow-state.md): stores for one visitor or shared by everyone, with actions, undo and batching |
| **Routing** | [`_app.gox`](docs/routing.md): layouts, `{id}` and `{path...}` params, route guards, page titles and transitions |
| **Styles** | [`govex/styles`](docs/styling-and-responsive.md): typed Go styles with breakpoints, hover, focus and dark mode, compiled to CSS |
| **Browser access** | `@js(...)` runs in the browser, and `@js[string](...)` returns a typed answer to Go |
| **Background work** | `ctx.Update` changes state safely from a goroutine |
| **Testing** | [In-memory tests](docs/testing-components.md) that click, type and check the HTML, with no browser |
| **Tools** | Hot reload, `govex check`, `govex doctor`, a language server and a VS Code extension |

The compiler, server and tools use only the Go standard library, so there are no other packages to install.

<details>
<summary><b>How a project is laid out</b></summary>
<br />

```text
my-app/
├── _mod.gox          # names for your folders
├── _app.gox          # page shell, static files and routes
├── go.mod
├── public/           # static files, included in the binary
└── core/
    ├── layouts/      # shared around pages
    ├── pages/        # one component per page
    └── theme/        # styles in plain Go
```

Export a component with `export component`, and bring it in with `from "pages" use { Home }`. Plain Go packages use the usual `import`. Read [Syntax and Imports](docs/syntax-and-imports.md).

</details>

## How it works

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/media/readme/how-it-works-dark.gif" />
  <source media="(prefers-color-scheme: light)" srcset="docs/media/readme/how-it-works-light.gif" />
  <img alt="When you build, Vex turns .gox into Go and Go makes one file. When someone clicks, the event goes to the server, your Go function changes the state, and the new page comes back." src="docs/media/readme/how-it-works-light.gif" width="100%" />
</picture>

The first page arrives as plain HTML. After that a small script, about 9 kB compressed, keeps the WebSocket open and updates the page without losing focus or typed text. [Architecture](docs/architecture.md) has the details.

### Is it right for your app?

| A good fit | Choose something else |
| --- | --- |
| Dashboards, admin panels and internal tools | Apps that must work offline |
| Forms and everyday create, read, update and delete apps | Drawing, games and dragging at 60 frames a second |
| Small tools where several people see the same thing | Sites that need a mature, stable framework today |

<details>
<summary><b>What to know before you choose it</b></summary>
<br />

- **Every Go handler is a network round trip.** That is usually 20 to 60 ms on a server nearby. `@js(...)` handlers run in the browser with no round trip, and `bind` fields keep what people type in the browser until the next event.
- **Each open tab uses memory on the server.** Closed tabs are cleaned up.
- **State does not survive a lost connection or a restart.** Text in bound fields comes back, other state starts again. Keep anything that matters in a database.
- **Several servers need sticky sessions,** because a session lives in one process.
- **An update sends the whole page.** The browser changes only what differs. Sending less is planned in [#25](https://github.com/newoxanamerym/GoVex/issues/25), and running components in the browser in [#87](https://github.com/newoxanamerym/GoVex/discussions/87).

</details>

<details>
<summary><b>How is this different from templ and htmx?</b></summary>
<br />

`templ` and `htmx` are mature and used in production. Choose them if you want stateless HTTP endpoints and proven stability. GoVex takes a different route, closer to Phoenix LiveView:

- A component keeps its own `state` and Go functions, so you do not write an endpoint for each action or match `hx-target` selectors.
- One state change can update several parts of the page, and typed text and focus are kept.
- Go can ask the browser a question and wait for a typed answer: `title := @js[string](window.prompt("Rename:", $current))`.
- The compiler, styles, live updates, dev server and editor support come as one tool.

</details>

## Examples

The [website](website) is built with GoVex and has [thirteen small interactive apps](website/core/demos) with their source. Try them live on the [online site](https://govex-website.onrender.com) (SSR + WebSockets), or run it locally for instant local dev:

```bash
git clone https://github.com/newoxanamerym/GoVex.git
cd GoVex
go run ./cmd/govex dev website
```

| Example | What it shows |
| --- | --- |
| [`hello`](examples/hello) | The smallest app. Start here |
| [`landing`](examples/landing) | A one page site with a filterable grid, a contact form and dark mode |
| [`studio`](examples/studio) | Many pages, with layouts, params, a guarded admin area and a 404 page |
| [`flowcart`](examples/flowcart) | A shop with `govex/flow`, live search and page transitions |
| [`collab-board`](examples/collab-board) | Create, edit, move and delete cards on a board everyone shares, with undo |
| [`notes`](examples/notes) | Persistent notes app backed by an atomic JSON file store |
| [`FieldNotes`](examples/FieldNotes) | A small portfolio in a single component |
| [GoXDemo](https://github.com/newoxanamerym/GoVex) | A complete task manager in its own repository |

## Documentation

| Guide | Read it for |
| --- | --- |
| [Getting Started](docs/getting-started.md) | Installing, the commands and project layout |
| [Syntax and Imports](docs/syntax-and-imports.md) | Everything you can write in a `.gox` file, and what each error means |
| [State](docs/flow-state.md) | Stores, shared state, actions and undo |
| [Context (`ctx`)](docs/context.md) | Async updates, dark mode, viewport and browser effects |
| [Routing](docs/routing.md) | Pages, layouts, params, guards and static files |
| [Styling](docs/styling-and-responsive.md) | Typed styles, breakpoints and dark mode |
| [Testing](docs/testing-components.md) | Testing components without a browser |
| [Creating Extensions](docs/creating-extensions.md) | Building, testing and publishing community GoVex packages |
| [Editors](docs/editors.md) | VS Code, Neovim, Helix and Emacs |
| [Deployment](docs/deployment.md) | Production builds, Docker, Caddy/Nginx WebSockets, and scaling |
| [Architecture](docs/architecture.md) | How the compiler, server and browser script work |

## Contributing

Bug reports, examples, docs and code are all welcome.

1. Read [CONTRIBUTING.md](CONTRIBUTING.md) for a map of the code.
2. Pick a [good first issue](https://github.com/newoxanamerym/GoVex/labels/good%20first%20issue) or something marked [help wanted](https://github.com/newoxanamerym/GoVex/labels/help%20wanted).
3. Run `go vet ./...` and `go test -count=1 -race ./...` before you open a pull request.

The bigger plans are discussed in the open, like [running components in the browser](https://github.com/newoxanamerym/GoVex/discussions/87). Come and join in.

If GoVex looks useful to you, [give it a star](https://github.com/newoxanamerym/GoVex). It helps other Go developers find it.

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

Want to see your name and avatar here? Star the repo and pick any [`good first issue`](https://github.com/newoxanamerym/GoVex/labels/good%20first%20issue) or [`help wanted`](https://github.com/newoxanamerym/GoVex/labels/help%20wanted) issue, report a bug, or share an idea!

## License

[MIT](LICENSE)
