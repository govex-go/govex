# GoVex Studio

Full multi-page GoVex example demonstrating:

- `_app.gox` (`mod __app__`): HTML document config (`lang`, `title`, `titleTemplate`, `src`, `static`, `head (...)`) and root radix-tree `routes { ... }`.
- Explicit `import "govex/router"`: `<router.Link>`, `<router.Outlet />`, and injected `nav *router.Nav` (`nav.Go`, `nav.SetTitle`, `nav.Path`, `nav.Query`).
- Modular sub-routers (`mod __route__` in `core/admin/routes/router.gox`) mounted at `/admin` with nested layout (`AdminShell`) and native Go guard (`auth.RequireAdmin`).
- Compile-time typed route parameters (`id string`, `id int`, catch-all `path string`), redirects (`/home => /`), and 404 fallback (`_ -> NotFound`).
- Embedded static assets (`public/favicon.svg`) bundled into standalone builds.

## Run

From the GoVex repository root:

```bash
go run ./cmd/govex dev examples/studio -port 6543
```

Then open http://localhost:6543 in your browser.
