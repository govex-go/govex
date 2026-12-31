# GoVex Client Micro-Runtime (`pkg/server/client/`)

This directory contains the modular JavaScript sources that assemble the `/_gox/client.js` browser micro-runtime.

> **Important:** There is **no** monolithic `pkg/server/client.js` file on disk and **no** Node.js bundler or `go generate` step.
> At startup, [`pkg/server/clientjs.go`](../clientjs.go) embeds `client/*.js` via `//go:embed`, sorts filenames in **lexical order**, wraps them inside a single IIFE (`(() => { const root = document.getElementById("gox-root"); if (!root) return; ... })();`), normalizes line endings to `\n`, and precomputes the gzipped payload and `ETag` once in memory.

---

## Module Map (Lexical Order)

Because all files share the same enclosing IIFE scope, **numeric filename prefixes control declaration order**:

| File | Responsibility |
| --- | --- |
| `01_bootstrap.js` | Shared runtime state (`isStatic`, `isDev`, `transitionMode`, `ws`, `pageHTML`, `pageGen`, `clientSeq`, viewport tracking flags). `root` (`#gox-root`) is already bound and non-null by the IIFE header. |
| `02_patch_queue.js` | `requestAnimationFrame` patch coalescing (`waiting`, `waitForFrame`, `applyWaiting`, `joinParts`) and `NEVER_WAITS` ordering barriers. |
| `03_echo_pending.js` | Optimistic UI intent echo (`pendingIntents`, `drawEchoes`, `restoreEchoes`), input debounce map (`debounceTimers`), and in-flight control restoration (`acknowledgeEvents`). |
| `04_head_routing.js` | Managed `<head>` tag reconciliation (`applyHead`), accessible SPA route announcements (`#gox-route-live-region`), focus management (`focusRouteTarget`), and scroll restoration (`saveScroll`, `applyRouteScroll`). |
| `05_effects.js` | Scoped `ctx.ClientEffect` / `ctx.ClientEffectKey` lifecycle (`syncClientEffects`, mount & cleanup callbacks). |
| `06_ws.js` | Per-tab `clientSessionID`, WebSocket connection & reconnect/recovery loop (`connect`), incoming server frame dispatch (`patch`, `mount`, `js_exec`, `js_eval`, `error`), and `@js(...)` evaluator (`runJS`). |
| `07_client_components.js` | Hydration, local event dispatch, and state handoff for `--client-js` browser-compiled components (`/_gox/components.js`). |
| `08_events_upload.js` | Delegated DOM event listeners (`click`, `submit`, `input`, `change`, `keydown`/`keyup`, `focusin`/`focusout`, hover enter/leave, SPA `<a data-gox-link>`), buffered `data-gox-bind` collection, and `/_gox/upload` multipart XHR with progress/error hooks. |
| `09a_morph_patch.js` | High-level patch application (`applyPatch`, `morphRoot`, View Transitions wrapper, dynamic `<style id="gox-dynamic-styles">` updates). |
| `09b_morph_exit.js` | `[data-gox-leaving]` CSS exit-animation coordination before removing unmounted DOM nodes. |
| `09c_morph_dom.js` | Targeted DOM tree locator (`locate`) and fine-grained element/attribute/input morphing (`morphChildren`, `syncElement`, `syncInputState`). |
| `10_devtools_dev.js` | Draggable in-browser DevTools overlay (`--devtools`) and `govex dev` live static-asset/CSS hot-refresh polling. |

---

## Rules for Contributors

1. **Edit `pkg/server/client/*.js` only** — never create `pkg/server/client.js` on disk (`TestClientJSModulesParse` enforces this so contributions cannot bypass the modular layout).
2. **Do not wrap individual files in an IIFE or ES `import`/`export`** — all files are concatenated inside the outer IIFE in [`clientjs.go`](../clientjs.go) and must remain valid plain scripts individually (`node --check` is run on every file and on the assembled bundle).
3. **Indent top-level declarations by 2 spaces** to match the outer IIFE body, and avoid leaking globals onto `window` unless explicitly part of the documented GoVex runtime bridge.
4. **Respect lexical ordering** when adding a new module:
   - Pick a numeric prefix (e.g. `08b_pointer_vars.js` or `11_feature.js`) placed **after** any state/helpers it reads and **before** any module that calls it synchronously at startup.
   - Because [`pkg/embed.go`](../../embed.go) embeds `server/client/*.js`, new `.js` files in this folder are automatically bundled into both `pkg/server` and standalone `govex` binaries.
5. **Keep the runtime dependency-free, fast, and accessible**:
   - Zero external npm packages or build steps.
   - Guard motion/animation features with `matchMedia("(prefers-reduced-motion: reduce)")` where appropriate.
   - Never send high-frequency DOM events (`mousemove`, `scroll`) over the WebSocket unless explicitly requested and throttled.

---

## Testing Your Changes

Run all client runtime checks before opening a Pull Request:

```bash
# 1. Syntax check every module + assembled bundle, and run Node VM unit tests
go test -v -race ./pkg/server -run "TestClientJS"

# 2. Run real headless Chrome browser integration pages (pkg/server/testdata/*.html)
go test -v ./pkg/server -run "TestBrowserPages"

# 3. Run the full server & standalone embedded SDK test suites
go test -count=1 -race ./pkg/server/... ./internal/cli -run "TestInitProjectMinimalTemplate"
go vet ./...
```

When adding non-trivial browser behavior (DOM morphing edge cases, uploads, optimistic intents, DevTools), add either a Node VM test in [`pkg/server/clientjs_test.go`](../clientjs_test.go) or a self-contained HTML test page in [`pkg/server/testdata/`](../testdata/).
