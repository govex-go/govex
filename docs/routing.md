# Routing and Multi-Page Apps

GoVex includes a zero-dependency, standard-library radix-tree router (`govex/router`, backed by `pkg/router`), declarative app manifests (`_app.gox`), persistent layouts (`<router.Outlet />`), modular sub-routers (`mod __route__`), native Go route guards, and bundled static assets.

Run the complete multi-page example in [`examples/studio`](../examples/studio):

```bash
go run ./cmd/govex dev examples/studio --port 6543
```

---

## 1. App Manifest (`_app.gox` / `mod __app__`)

Multi-page projects use `_app.gox` at the project root as their entrypoint (instead of `core/App.gox`). It declares the HTML shell metadata, static directory, and route tree:

```go
mod __app__

from "pages"   use { Home, About, ProjectList, ProjectNew, ProjectDetail, ProjectEdit, Docs, NotFound }
from "layouts" use { Main }
from "admin"   use { AdminRoutes }

app {
    lang          = "en"
    title         = "GoVex Studio"
    titleTemplate = "%s | GoVex Studio"
    src           = "./core"
    static        = "./public"
    transitions   = "fade"

    head (
        <link rel="icon" href="/favicon.svg" />
        <meta name="description" content="Multi-page radix-tree routing, persistent layouts, and responsive styles in pure Go." />
        <meta name="theme-color" content="#171c18" />
    )
}
```

### `app { ... }` configuration fields

| Field           | Purpose                                                                                                                |
| --------------- | ---------------------------------------------------------------------------------------------------------------------- |
| `lang`          | Sets the `<html lang="...">` attribute on SSR responses.                                                               |
| `title`         | Default document title when a route does not call `nav.SetTitle(...)`.                                                 |
| `titleTemplate` | Format string using `%s` to wrap page titles (e.g. `"Projects"` becomes `"Projects \| GoVex Studio"`).                 |
| `src`           | Source root directory for project `.gox` / Go modules (e.g. `"./core"`).                                               |
| `static`        | Directory of static files served at `/...` in `govex dev` and embedded via `//go:embed` in `govex build`.              |
| `transitions`   | SPA page transition mode on route changes: `"none"` (default), `"fade"` (crossfade), `"slide"` (crossfade + slide), or `"custom"` (app-defined CSS). |
| `head (...)`    | Raw HTML tags injected into `<head>` (links, meta tags, favicons, fonts).                                              |

---

## 2. Route Declarations (`routes { ... }`)

Routes match URL segments using radix-tree precedence:

1. **Static segments** (`/projects/new`) take highest priority.
2. **Named parameters** (`/{id}`) match a single path segment.
3. **Catch-all wildcards** (`/{path...}`) match the remainder of the path.

You can also group routes under a path prefix, declare redirects with `=>`, and define a 404 fallback with `_`:

```go
routes {
    layout Main

    "/"               -> Home
    "/about"          -> About

    "/projects" {
        "/"           -> ProjectList
        "/new"        -> ProjectNew
        "/{id}"       -> ProjectDetail
        "/{id}/edit"  -> ProjectEdit
    }

    "/admin"          -> AdminRoutes
    "/docs/{path...}" -> Docs

    "/home"           => "/"
    _                 -> NotFound
}
```

- **Redirects (`=>`)**: Redirects return HTTP `302` on initial SSR requests and transition cleanly over WebSocket during SPA navigation.
- **Fallback (`_`)**: Renders the fallback component (for example `NotFound`) inside the active layout and sends HTTP status `404` on initial SSR requests.

---

## 3. Persistent Layouts & `<router.Outlet />`

Declaring `layout Main` in a `routes` block keeps `Main` mounted across route changes while swapping only the matched child route inside `<router.Outlet />`. Local `state` inside `Main` survives SPA navigation.

To scope a layout (or `guard`) to only a subset of routes—without adding a URL prefix, and while allowing nested layouts—use a `{ ... }` block:

```go
routes {
    "/" -> Home // rendered without Main

    layout Main {
        "/docs" -> Docs
        layout DocsShell {
            "/components/button" -> ButtonDoc // Main -> DocsShell -> ButtonDoc
        }
        _ -> NotFound
    }
}
```

```go
mod layouts

from "ui" use { Navbar }

import (
    "govex/router"
    "govex/styles"
)

export component Main() {
    state shellClicks = 0

    return (
        <div>
            <Navbar shellClicks={shellClicks} />
            <main>
                <router.Outlet />
            </main>
            <footer>
                <span>Persistent layout state (clicks: {shellClicks})</span>
                <button type="button" onClick={() => shellClicks++}>Increment</button>
            </footer>
        </div>
    )
}
```

Layout components cannot require non-injection parameters; they may accept only optional `*router.Nav` or `*runtime.Context` parameters.

---

## 4. Navigation (`<router.Link>` and `*router.Nav`)

### Declarative links with `<router.Link>`

Internal links render an `<a>` tag wired for History API (`pushState` / `replaceState`) and WebSocket DOM morphing without a full page reload. When active, `<router.Link>` automatically sets `aria-current="page"`:

```go
<router.Link to="/projects" style={linkStyle} activeStyle={activeStyle}>Projects</router.Link>
<router.Link to="/projects" class="nav-link" activeClass="is-active" replace={true}>Projects</router.Link>
```

Supported props on `<router.Link>`:

- `to` (`string`): Target path (defaults to `"/"`). External URLs (`http://`, `https://`, `//`, `mailto:`, `tel:`), `#` anchors, and links with `target` behave as standard browser links. These links and query-only links such as `?tab=2` never receive active styles or `aria-current`.
- `class`, `activeClass` (`string`): Base CSS class and extra class added when the link is active.
- `style`, `activeStyle` (`any`): Typed `styles.Style` or inline style applied by default or when active.
- `replace` (`bool`): Uses `history.replaceState` instead of `pushState`.
- `target` (`string`): Standard `target` attribute (for example `"_blank"`).
- `exact` (`bool`): Marks the link active only on its own path, so `/projects` stays inactive on `/projects/123`.
- `noFocus` (`bool`): Keeps keyboard focus where it is on SPA navigation instead of moving it to the new page content (the new title is still announced; see below).

Navigating forward scrolls to the element named by the `#hash`, or to the top when there is none. Back and forward return to the position the visitor left.

### Page transitions

Set `transitions` in the `app` block of `_app.gox` or set `app.Transitions` in Go. The default `"none"` updates the page immediately. The `"fade"` and `"slide"` presets use the View Transitions API with a Web Animations fallback.

Use `transitions = "custom"` to call `document.startViewTransition` without injecting preset CSS. For example, give the logo on both pages the same unique name and use a class to share timing across several named elements.

```go
logo := styles.Style{ViewTransitionName: "brand-mark", ViewTransitionClass: "brand"}
```

In your stylesheet, target the name or the class. The browser applies its default styles to any parts you leave unspecified.

```css
::view-transition-group(.brand) { animation-duration: 300ms; }
::view-transition-new(brand-mark) { animation-timing-function: ease-out; }
```

Custom mode updates the page immediately if the browser lacks the View Transitions API. All modes skip animations when the visitor prefers reduced motion.

### Programmatic navigation & route state with `*router.Nav`

Any routed component can declare `nav *router.Nav` in its parameter list to read route info, inspect query strings, update the document title, or navigate from Go event handlers:

```go
mod pages

import "govex/router"

export component ProjectList(nav *router.Nav) {
    nav.SetTitle("Projects")
    filter := nav.Query("q")

    return (
        <section>
            <h1>Projects</h1>
            <p>Current path: {nav.Path()} (filter: {filter})</p>
            <button type="button" onClick={() => nav.Go("/projects/field-notes")}>
                Open Field Notes
            </button>
        </section>
    )
}
```

Available `*router.Nav` methods:

- `Go(target string)`: Push a new route into browser history and re-render. A full `http://` or `https://` address on another site opens that site instead.
- `Replace(target string)`: Replace the current history entry and re-render.
- `Path() string`: Normalized current route path.
- `Query(key string) string` / `QueryValues() url.Values`: Current URL query parameters. As with Go’s `url.URL.Query`, malformed pairs are skipped and valid pairs are retained.
- `IsActive(target string) bool`: Matches `"/"` strictly and other targets by exact path or subpath (`target + "/..."`).
- `SetTitle(title string)`: Updates `<title>` for both SSR and SPA updates (wrapped by `titleTemplate` if configured).
- `SetMeta(name, content string)`: Sets or replaces a `<meta name="...">` tag (for example `description`).
- `SetProperty(property, content string)`: Sets or replaces a `<meta property="...">` tag such as `og:title`, `og:description`, or `og:image`.
- `SetCanonical(href string)`: Sets or replaces the route's `<link rel="canonical">`.
- `SetHeadHTML(html string)` / `SetHead(html string)`: Appends raw `<head>` markup. Matching tags replace the shared tag from `_app.gox` with the same meta `name`/`property` or link `rel`.
- `Context() *runtime.Context`: Returns the underlying runtime `Context`.

### Per-route head metadata

Each routed page can override the shared `head (...)` tags from `_app.gox` for its own URL. The same tags are rendered into the initial SSR document and sent over the WebSocket during `<router.Link>` navigation, so social previews and canonical URLs stay accurate without a full reload:

```go
export component Docs(nav *router.Nav, slug string) {
    nav.SetTitle("Docs: " + slug)
    nav.SetMeta("description", "GoVex documentation guide: "+slug)
    nav.SetProperty("og:title", "GoVex Docs: "+slug)
    nav.SetProperty("og:image", "https://example.com/logo-dark.png")
    nav.SetCanonical("https://example.com/docs/" + slug)
    return <h1>Docs: {slug}</h1>
}
```

A tag from `_app.gox` is replaced when its identity matches a page tag: meta `property`, meta `name`, meta `http-equiv`, or link `rel`. Unmatched shared tags (favicons, theme color, and so on) are preserved. Tags recorded through `nav` are scoped to the current render, so a route that does not set metadata falls back to the shared `_app.gox` head.

### SPA navigation accessibility (title announcement & focus management)

An SPA transition has no full page load, so without help a screen-reader user would not hear that the page changed and keyboard focus would stay on the clicked nav link. The client runtime (`pkg/server/client/04_head_routing.js`) therefore handles each route change (a `<router.Link>` click, `nav.Go(...)` / `nav.Replace(...)`, or browser back/forward) in two steps, and only for route changes: ordinary state patches keep focus exactly where morphing leaves it.

1. **Title announcement.** The new document title (the patch title when it changed, otherwise the current `<title>`) is written to a visually hidden live region, `<div id="gox-route-live-region" aria-live="polite" aria-atomic="true">`, which the server renders next to `#gox-root` and `client.js` manages (recreating it if missing). The region text is cleared and rewritten on a tick so revisiting a route with the same title is announced again. Set a distinct title per route with `nav.SetTitle(...)` for the most useful announcement.
2. **Focus management.** Focus moves to the start of the new page content, in this priority order:
   - the first element marked `data-gox-focus-target` inside `#gox-root` (put it on a heading, a search input, or any element that should receive focus; a value of `none` opts the page out of focus movement entirely);
   - otherwise the first `<main>` in the page (this is normally the layout's `<main>` around `<router.Outlet />`);
   - otherwise the first `<h1>`;
   - otherwise `#gox-root` itself.

   Targets receive `tabindex="-1"` only when they are not already focusable and have no `tabindex`, so nothing new joins the tab order and skip-to-content links keep working exactly as authored: a skip link is still the first tab stop on page load, and after an SPA navigation the next `Tab` continues from the focused target into the page content. To opt a single link out while keeping the title announcement, use `noFocus`:

   ```go
   <router.Link to="/projects" noFocus>Projects</router.Link>
   ```

   ```go
   // Opt in to a specific focus landing spot on the destination page:
   <main data-gox-focus-target>
       <h1>Projects</h1>
       ...
   </main>
   ```

---

## 5. Typed Route Parameters

Route parameters declared in patterns like `"/projects/{id}"` or `"/users/{id}"` are passed directly as Go parameters to the matched component:

```go
export component ProjectDetail(nav *router.Nav, id string) {
    nav.SetTitle("Project " + id)
    return <h1>Project: {id}</h1>
}
```

A page prop with a default can be omitted from the route pattern. For example,
`User(id int, tab string = "profile")` receives `"profile"` on `"/users/{id}"`
and the captured tab on `"/users/{id}/{tab}"`. Omitting a required prop still
produces `E040`.

Supported parameter types in routed page components:

- `string`
- `int`
- `int64`
- `*router.Nav` (injected automatically)
- `*runtime.Context` (injected automatically)

If a route expects an `int` or `int64` parameter and the URL segment fails numeric parsing, the route falls through cleanly to the 404 fallback.

---

## 6. Modular Sub-Routers (`mod __route__`)

Feature folders can encapsulate their own layouts, guards, and sub-routes in a `mod __route__` file:

```go
// core/admin/routes/router.gox
mod __route__

from "admin_pages"   use { Dashboard, UserList, UserDetail }
from "admin_layouts" use { AdminShell }

import "studio/core/auth"

export routes AdminRoutes {
    layout AdminShell
    guard  auth.RequireAdmin

    "/"           -> Dashboard
    "/users"      -> UserList
    "/users/{id}" -> UserDetail
}
```

Connect the exported route group in `_app.gox` via `from "<alias>" use { AdminRoutes }` and mount it at a prefix such as `"/admin" -> AdminRoutes`. Nested `<router.Outlet />` calls chain cleanly from outer layouts (`Main`) to inner layouts (`AdminShell`) to the matched page (`UserDetail`).

---

## 7. Native Go Route Guards

Guards are ordinary Go functions with the signature:

```go
func(ctx context.Context) (redirect string, ok bool)
```

Example from [`examples/studio/core/auth/guard.go`](../examples/studio/core/auth/guard.go):

```go
package auth

import (
    "context"
    "sync/atomic"
)

var adminEnabled atomic.Bool

func init() {
    adminEnabled.Store(true)
}

func RequireAdmin(_ context.Context) (redirect string, ok bool) {
    if !adminEnabled.Load() {
        return "/about?guard=blocked", false
    }
    return "", true
}
```

Guards execute on both initial HTTP SSR requests (issuing an HTTP redirect to `redirect`) and SPA WebSocket navigation (updating the URL and rendering the redirect target).

---

## 7b. Preserving Page State (`keepAlive`)

By default, navigating away from a route unmounts its page component and clears its local `state`. Add `keepAlive` (or `keepAlive(max)` with an explicit positive LRU limit) to a `layout` in `routes { ... }` to keep visited pages alive while that layout stays mounted:

```go
routes {
    "/login"  -> Login
    "/signup" -> Signup

    layout Main keepAlive {          // default: keeps up to 8 pages (LRU)
        "/"             -> Dashboard
        "/transactions" -> Transactions
        "/assistant"    -> Assistant
    }

    layout AdminShell keepAlive(4) { // custom LRU limit: 4 pages
        "/admin"       -> AdminHome
        "/admin/users" -> AdminUsers
    }
}
```

- **Fresh data, preserved drafts:** Local `state` (such as an unsent chat draft or active filter) stays intact in session memory, while `derived` and `flow` declarations recompute automatically when you return to the page.
- **Page metadata** set when a page mounts is restored on return, including its title, meta tags, canonical link and raw head elements. Calls such as `nav.SetMeta` during rendering can replace the restored values.
- **Safe logout / layout exit:** Leaving the layout (for example redirecting to `/login` outside `Main`) unmounts `Main` and immediately purges all pages kept alive under it.
- **Memory bounded:** Each `keepAlive` layout enforces an LRU cap per session (`8` by default, or the explicit positive integer passed to `keepAlive(n)`).

---

## 8. Static Assets

Set `static = "./public"` inside `app { ... }` to expose static assets such as `/favicon.svg`, images, or fonts:

- During `govex dev`, files in the `static` directory are served directly with live updates.
- During `govex build`, the generated standalone Go binary embeds the `static` directory with `//go:embed`, preserving zero-dependency single-binary deployment.
- Static responses carry `Cache-Control: no-cache` and an `ETag` that answers `If-None-Match` with `304 Not Modified`. `.css`, `.js`, `.svg`, `.json` and `.txt` files up to 8 MiB get a content-hash `ETag` and are gzip-compressed when the client sends `Accept-Encoding: gzip` (never for `Range` requests). Other files get a weak `ETag` from their size and modification time and are not read up front; embedded files, which have no modification time, get a content-hash `ETag` up to 8 MiB and no `ETag` above that.

---

## 9. Compile-Time Router Diagnostics

Vex validates `_app.gox` and `mod __route__` files at build time and in the LSP:

| Code   | Meaning                                                                                                         |
| ------ | --------------------------------------------------------------------------------------------------------------- |
| `E040` | A required page parameter is missing from its route pattern.                                                    |
| `E041` | Unknown route/layout component, unsupported route parameter type, or invalid parameter on a layout.             |
| `E042` | Conflicting or duplicate route patterns within the same `routes` block.                                         |
| `E043` | Configured `app.src` or `app.static` path does not exist / is not a directory, or `app.transitions` is invalid. |
