# Security Notes

This page summarizes what GoVex escapes or sanitizes automatically, and which APIs are **raw sinks** where untrusted user input must never be passed without validation.

---

## 1. Text & Attribute Escaping (Safe by Default)

- **Interpolated text (`{expr}`)** and **dynamic attributes (`attr={expr}`)** are HTML-escaped at serialization time by the runtime (`pkg/runtime/html.go`).
- Returning `runtime.HTML` from a helper or expression bypasses escaping intentionally for trusted markup (for example, Markdown rendered on the server). **Never** wrap untrusted user input in `runtime.HTML`.
- Boolean attributes (such as `disabled={busy}`) and empty dynamic `aria-*` attributes are omitted when false/empty.

## 2. URL Sanitization (`sanitizeURL`)

- Implemented in `sanitizeURL` ([`pkg/runtime/html.go:373`](https://github.com/govex-go/govex/blob/master/pkg/runtime/html.go#L373)).
- Strips ASCII control bytes (`<= 0x20`, `0x7f`), lowercases the scheme, and enforces an allowlist (`http:`, `https:`, `mailto:`, `tel:`, relative `/`, `#`, `./`, `../`, and `data:image/...` with `,`/`;`).
- Non-allowlisted schemes (such as `javascript:` or `vbscript:`) are dropped.
- Applied automatically to URL attributes (`href`, `src`, `action`, `formaction`, `poster`, `cite`, `data`) via `WriteAttr`, and to `Context.SetCanonical` (`pkg/runtime/head.go`).

## 3. Raw `<head>` Sinks (`SetHeadHTML` / `SetHead`)

- `Context.SetHeadHTML` and `Context.SetHead` ([`pkg/runtime/head.go:65`](https://github.com/govex-go/govex/blob/master/pkg/runtime/head.go#L65)) emit raw HTML fragments directly into `<head>`.
- **Never** pass untrusted user input into `SetHeadHTML` / `SetHead`. Use `SetTitle`, `SetMeta`, `SetProperty`, and `SetCanonical` for user-influenced metadata.

## 4. Raw `style={...}` Sinks (`WriteClassAndStyle`)

- `WriteClassAndStyle` ([`pkg/runtime/style.go:60`](https://github.com/govex-go/govex/blob/master/pkg/runtime/style.go#L60)) HTML-attribute-escapes raw string `style` values, but does **not** sanitize CSS properties or `url(...)` values inside raw strings.
- Prefer typed `styles.Style` structs (`govex/styles`), which validate property names and values at compile time.

## 5. WebSocket Origin Policy

- Implemented in `checkSameOrigin`, `parseWSOrigin`, and `sameOriginSchemeOK` ([`pkg/server/ws.go:51`](https://github.com/govex-go/govex/blob/master/pkg/server/ws.go#L51)).
- By default, WebSocket upgrades require the `Origin` host to match the request `Host` (with deliberate `http` ↔ `https` equivalence when behind a TLS-terminating reverse proxy).
- Ensure your reverse proxy forwards the original `Host` header (or configure `AllowedOrigins` on `server.App` if serving across domains).

## 6. Quick Checklist for Untrusted Data

| Data kind | GoVex behavior | Developer responsibility |
| :--- | :--- | :--- |
| `{text}` / `title={val}` | HTML-escaped | Safe by default |
| `<a href={url}>` / `SetCanonical` | Sanitized by `sanitizeURL` | Validate business rules if needed |
| `runtime.HTML(s)` | **Raw HTML** | Never pass untrusted input |
| `ctx.SetHeadHTML(s)` | **Raw `<head>` HTML** | Never pass untrusted input |
| `style={rawString}` | Attribute-escaped only | Use typed `styles.Style` |
| Event handler args | Come from browser | Always validate on the server |
