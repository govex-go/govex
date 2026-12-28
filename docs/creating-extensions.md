# Creating Community Extensions

GoVex packages (extensions) let you share reusable `.gox` components, icon packs, layouts, and Go helpers so any app can install them with a single command:

```bash
govex add github.com/your-name/your-govex-pkg
```

Only the components a project actually imports are compiled (**import-level tree-shaking**).

---

## 1. Quick Start & Package Layout

Scaffold a ready-to-publish extension repository in one command:

```bash
govex init my-govex-ui --template ext
cd my-govex-ui
govex dev --preview examples/playground.gox
```

A minimal GoVex package repository looks like this:

```text
my-govex-ui/
  _mod.gox
  entry.gox
  components/
    Alert.gox
    Badge.gox
  README.md
```

- **`_mod.gox`** declares the package metadata (`pkg { ... }`) and any internal module aliases (`map { ... }`).
- **`entry.gox`** is the public surface of your package (what consumers import via `from "myui" use { ... }`).
- **`components/`** holds your `.gox` components (internal modules stay encapsulated inside your package).

---

## 2. Declare `_mod.gox`

In the package root's `_mod.gox`, add a `pkg` block pointing to your entrypoint file, plus a `map` block for your internal folders:

```go
pkg {
    name -> "my-govex-ui"
    entry -> "./entry.gox"
}

map {
    components -> "./components/"
}
```

- `name` sets the default alias used when someone runs `govex add` without `--as`.
- `entry` points to the `.gox` file that defines your package's public exports.

---

## 3. Write & Export Components

Each component file declares a `mod` matching its directory and exports one or more components.

Add `/** ... */` JSDoc comments above exported components so the GoVex LSP displays rich hover documentation in VS Code and other editors:

```go
mod components

import "govex/runtime"

/**
 * Alert renders a status banner with optional child content.
 */
export component Alert(kind string = "info", children runtime.Children = nil) {
    return (
        <div class={"alert alert-" + kind} role="status">
            {children}
        </div>
    )
}
```

Tips for great extension components:
- Provide sensible **default prop values** (`kind string = "info"`).
- Accept **`children runtime.Children = nil`** whenever callers should be able to nest markup inside `<Alert>...</Alert>`.
- Follow GoVex accessibility rules (`type` on `<button>`, `alt` on `<img>`, labels on form controls) so consumers get zero `govex check` warnings.

---

## 4. Re-export from `entry.gox`

Your `entry.gox` exposes components from your internal modules using `from ... export`:

```go
mod entry

// Re-export specific symbols:
from "components" export { Alert, Badge }

// Or re-export everything exported by "components":
// from "components" export *
```

Consumers can then install your package and use it directly:

```go
from "my-govex-ui" use { Alert, Badge }
```

Because Vex resolves imports per symbol, if a consumer only imports `Alert`, `Badge` and any unused files in your package are not compiled into their app.

### Importing pure Go sub-packages via the extension alias

`from "..." use { ... }` stays reserved for `.gox` components (and `.css` files), while pure Go sub-packages inside your extension use standard Go `import "..."`. When your extension declares a `go.mod` (e.g. `module github.com/acme/my-govex-ui`), consumers can import its Go packages directly through the alias in `_mod.gox` (including renamed aliases from `govex add ... --as ui`) without repeating the full module URL:

```go
from "myui" use { Alert, Badge }
import "myui/toast" // rewritten to "github.com/acme/my-govex-ui/toast" by vex and LSP
```

Extension authors can also use their own `pkg.name` alias (e.g. `import "myui/toast"`) inside the extension's `.gox` files. Keep private Go helpers under `internal/` — Go and Vex (`E040`) enforce visibility normally.

You can optionally set `go_import` inside `pkg { ... }` to choose a different short Go import prefix than `pkg.name` (when omitted, it defaults to `pkg.name`):

```go
pkg {
    name      -> "my-govex-ui"
    go_import -> "myui"
    entry     -> "./entry.gox"
}
```

---

## 5. Test Locally Before Publishing

### Option A — Preview a `.gox` file directly from the extension root (recommended)

Inside an extension repo whose `_mod.gox` declares `pkg { ... }`, you can preview any `.gox` file (such as `examples/playground.gox` exporting `component App()`) without creating a separate `go.mod`:

```bash
govex dev --preview examples/playground.gox
```

GoVex automatically mounts your extension under its `pkg.name` alias and watches both the preview file and your extension components. (`--preview` only works inside a `pkg { ... }` extension repository.)

### Option B — Full consumer test app

In a separate test GoVex app's `_mod.gox`, mark the alias with `local` so GoVex and the IDE LSP know it points to a local extension (`pkg { ... }`) outside the app root:

```go
map {
    myui -> local "../my-govex-ui/"
}
```

GoVex verifies that `../my-govex-ui/_mod.gox` declares a `pkg { ... }` block and permits the relative path without `E021` in `govex check`, `govex dev`, and your editor. (You can also pass `--allow-local-ext` on the CLI if you prefer not to edit `_mod.gox`.)

```bash
govex check
govex dev
```

Verify that:
- `govex check` reports zero errors and zero warnings.
- Components render cleanly and work with both SSR and WebSocket updates.
- Editor hover / `Ctrl+Click` resolves your exported components cleanly.

---

## 6. Publish & Tag a Release

1. Push your repository to GitHub (or GitLab / Codeberg).
2. Create a clean **SemVer tag** such as `v0.1.0`:
   ```bash
   git tag v0.1.0
   git push origin v0.1.0
   ```
   > **Note:** `govex add <repo>` picks the first tag returned by the host (or the default branch if no tags exist), and `govex add <repo>@v0.1.0` clones that specific tag. Avoid pre-release suffixes on your main tag so `@latest` and default installs resolve smoothly.
3. Add a clear `README.md` showing the install command (`govex add ...`) and a short usage snippet.

---

## 7. Register in the Official Registry & Share

Once your extension is tagged and published:

1. **Register a short name** in [`govex-go/registry`](https://github.com/govex-go/registry) by opening a PR adding a single `packages/<name>.json` manifest:
   ```json
   {
     "name": "myui",
     "repo": "https://github.com/your-org/myui",
     "description": "Short description of your GoVex extension",
     "author": "your-github-handle",
     "tags": ["ui", "components"]
   }
   ```
   Once merged, anyone can discover and install your extension by short name:
   ```bash
   govex search myui
   govex add myui
   ```
2. Share the repository in [GitHub Discussions](https://github.com/govex-go/govex/discussions) — we love helping contributors polish community extensions and featuring useful ones in the official GoVex documentation!

You can also start from the official [`govex-go/extension-template`](https://github.com/govex-go/extension-template) repository and add the official badge to your `README.md`:

```markdown
[![Built for GoVex](https://img.shields.io/badge/Built%20for-GoVex-0057FF?style=flat-square)](https://github.com/govex-go/govex)
```
