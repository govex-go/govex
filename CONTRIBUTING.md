# Contributing to GoVex

Thank you for your interest in contributing to GoVex. GoVex is an early-stage project, and bug reports, design discussions, tests, documentation improvements, and pull requests are all welcome.

---

## Core Design Rule: Zero External Go Dependencies

The CLI, compiler (`internal/parser`, `internal/vex`), LSP (`internal/lsp`), runtime (`pkg/runtime`), server (`pkg/server`), and styling engine (`pkg/styles`) rely strictly on the **Go standard library**. Avoid introducing third-party runtime dependencies unless clearly justified and discussed in an issue first.

Note that `pkg/embed.go` embeds `pkg/router`, `pkg/runtime`, `pkg/server`, and `pkg/styles` into standalone CLI binaries. Any changes in those packages must remain self-contained and build cleanly in isolation (verified by `TestEmbeddedSDKStandaloneBuild`).

---

## Architecture Overview

A change typically touches one of these stages in the pipeline:

```text
internal/parser  ->  internal/vex  ->  pkg/runtime  ->  pkg/server (+ client.js)
       \                 ^
        +--> internal/lsp (shadow .go + gopls proxy + Vex/modfile diagnostics)
```

- `internal/parser`: Tokenizes `.gox` files (`mod`, `from`, `import`, `component`, `state`, HTML/JSX, `@go`, `@js`, `@style`).
- `internal/modfile`: Parses and validates `_mod.gox` / `_mods.gox` path aliases.
- `internal/vex`: Validates imports and module cycles (`E001`–`E032`), generates Go source, and emits `WriteClassAndStyle` / event hooks.
- `pkg/router`: Radix-tree multi-page router, persistent layout chains, `<router.Link>`, `<router.Outlet />`, and `*router.Nav`.
- `pkg/runtime`: Manages `Context`, child component reconciliation, state binders, and compiled responsive CSS tracking.
- `pkg/server`: Serves SSR HTML, WebSocket state patching (`ws.go`), and DOM morphing (`client.js`).
- `pkg/styles`: Typed CSS structs (`Style`), `CompileClass()`, responsive breakpoints, pseudo-states, `@container` rules, and layout helpers.
- `internal/cli`: Incremental builder, `.gox/_sdk` extraction, hot-reload dev proxy (`govex dev`), and static site export (`govex export`).
- `internal/lsp`: Built-in LSP server and line-preserving Go shadow translator.

---

## Development Setup & Verification

Prerequisites: **Go 1.22+** (optional `gopls` on `PATH` for full LSP proxy tests).

```bash
git clone https://github.com/govex-go/govex.git
cd GoVex

# Run vetting and the full test suite with the race detector
go vet ./...
go test -count=1 -race ./...

# Build standalone cross-platform binaries + VS Code extension artifact
bash scripts/release.sh
```

To smoke-test an example app locally:

```bash
go run ./cmd/govex dev examples/taskboard --port 3000
```

---

## Open Areas for Contribution

If you are looking for a first contribution, here are high-impact areas:

- **Router & CLI testing (`pkg/router`, `cmd/govex`, `internal/cli`, `pkg/server/ws.go`)**: In-memory router test harness (`MountTestRouter`), CLI/RFC 6455 unit tests, and dev-server tests.
- **CLI & router UX (`cmd/govex`, `pkg/router`, `pkg/server/client/`)**: Project scaffolding (`govex init`), fast compile checks (`govex check`), scroll restoration, `#hash` anchors, and `<router.Link exact={...} />`.
- **Typed CSS coverage (`pkg/styles`)**: Additional layout properties (`Position`, `ZIndex`, `Overflow`, `BoxSizing`) and unit tests.
- **DOM morphing (`pkg/server/client/`)**: Edge cases for keyed elements, focus preservation, form controls, and SVG attributes.
- **LSP & editor ecosystem (`internal/lsp`, `docs/`)**: Code actions / quick fixes (`E001`–`E032`), better `@js(...)` diagnostics, and setup guides for Neovim, Zed, and Helix.
- **Persistence & deployment guides (`examples/`, `docs/`)**: Durable store examples and reverse-proxy deployment guides (Docker, Caddy, Nginx).

---

## Pull Request Checklist

1. Keep changes focused and well-scoped.
2. Add or update unit tests covering new behavior or bug fixes.
3. Ensure `go vet ./...` and `go test -count=1 -race ./...` pass locally.
4. Keep documentation in `README.md` / `docs/` in sync if user-facing behavior changes.
5. **AI-assisted contributions**: If you use an AI coding agent, you are responsible for manually reviewing every changed line, running the tests yourself, and confirming in the PR description that the work has been tested and reviewed before opening the PR.
