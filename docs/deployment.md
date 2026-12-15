# Deployment Guide

A GoVex application compiles into a single native binary with zero Node.js or
external runtime dependencies. Static assets declared via `app.static` in
`_app.gox` are embedded directly into the binary at build time.

---

## Building for Production

Use `govex build` to transpile `.gox` sources and produce a stripped binary
(`-trimpath -ldflags="-s -w"`):

```bash
govex build . -o dist/my-app
```

Because `govex build` forwards environment variables to `go build`, you can
cross-compile a static Linux binary from macOS or Windows:

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 govex build . -o dist/my-app
```

---

## Port and Listen Address

The generated entrypoint reads `PORT` and defaults to `3000` (or the port
passed to `govex build --port <port>` / `-p <port>`), binding to all interfaces:

```bash
PORT=8080 ./dist/my-app
```

To bind to a specific interface—for example, loopback only when running behind
a reverse proxy on the same host—set `GOX_ADDR`, which takes precedence over
`PORT`:

```bash
GOX_ADDR=127.0.0.1:8080 ./dist/my-app
```

---

## Docker

A multi-stage build with `CGO_ENABLED=0` and a minimal runtime image such as
`gcr.io/distroless/static-debian12:nonroot` (or `scratch`) produces a small,
self-contained container.

Build the Linux binary first (or copy a prebuilt `govex` binary into the
builder stage) and package it into the minimal runtime image:

```dockerfile
FROM golang:1.24-alpine AS builder

WORKDIR /src

# Copy a Linux govex CLI binary (from Releases or built from source)
COPY govex /usr/local/bin/govex
COPY . .

# Compile a static Linux binary
RUN CGO_ENABLED=0 GOOS=linux govex build . -o /out/app

FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=builder /out/app /app

ENV PORT=8080
EXPOSE 8080

ENTRYPOINT ["/app"]
```

If your application makes no outbound TLS requests and you want the smallest
possible image, you can replace the final stage with `FROM scratch` (otherwise
keep `distroless/static`, which bundles CA certificates and runs as a non-root
user).

Add a `.dockerignore` file so local build artifacts are not sent to the Docker
daemon:

```text
.git/
.gox/
dist/
go.work
```

Build and run the container:

```bash
docker build -t my-app .
docker run --rm -p 8080:8080 my-app
```

---

## Reverse Proxy and WebSockets

GoVex serves SSR HTML on your app routes, the ~3 KB client script on
`/_gox/client.js`, and live interactive sessions over WebSocket on `/_gox/ws`.
The browser runtime automatically selects `wss://` when served over HTTPS and
`ws://` over HTTP.

### Same-Origin Check (`Host` and `Origin`)

To protect against Cross-Site WebSocket Hijacking (CSWSH), `/_gox/ws` enforces
a strict same-origin check (`pkg/server/ws.go`): it compares the host in the
browser's `Origin` header against the request's `Host` header.

Your reverse proxy **must**:

1. Forward `Upgrade` and `Connection` headers for WebSocket upgrades.
2. Preserve both `Host` and `Origin` unchanged.

If a proxy rewrites `Host` to the upstream address (for example
`127.0.0.1:8080` instead of `example.com`), the server rejects the WebSocket
handshake with `403 Forbidden` (`websocket origin not allowed`).

### Caddy

Caddy provisions TLS certificates automatically, handles WebSocket upgrades out
of the box, and preserves `Host` and `Origin` by default:

```caddyfile
example.com {
    reverse_proxy 127.0.0.1:8080
}
```

Do not override the upstream `Host` header (for example with
`header_up Host {upstream_hostport}`), as that breaks the same-origin check on
`/_gox/ws`.

### Nginx

Nginx requires explicit HTTP/1.1 upgrade headers and a higher
`proxy_read_timeout` for `/_gox/ws`. By default, Nginx closes idle proxied
connections after `60s`, which drops idle WebSocket sessions prematurely.

Add the `Connection` upgrade map and upstream block inside your `http { ... }`
configuration:

```nginx
map $http_upgrade $connection_upgrade {
    default upgrade;
    ''      close;
}

upstream govex_app {
    server 127.0.0.1:8080;
}
```

Then configure your `server { ... }` block:

```nginx
server {
    listen 443 ssl http2;
    server_name example.com;

    ssl_certificate     /etc/letsencrypt/live/example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/example.com/privkey.pem;

    location /_gox/ws {
        proxy_pass http://govex_app;
        proxy_http_version 1.1;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection $connection_upgrade;
        proxy_set_header Host $http_host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;

        # Nginx defaults to 60s; raise this so idle WebSocket tabs stay open.
        proxy_read_timeout 3600s;
        proxy_send_timeout 3600s;
        proxy_buffering off;
    }

    location / {
        proxy_pass http://govex_app;
        proxy_http_version 1.1;
        proxy_set_header Host $http_host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}
```

Using `$http_host` (rather than `$host`) preserves non-standard ports when
testing or running on a port other than `80`/`443`, keeping `Host` identical to
the browser's `Origin`. Nginx forwards the `Origin` header unchanged by
default.

### Verifying Your Proxy Setup

Test with a real browser rather than `curl` alone:

1. Open the app through the proxy and inspect **DevTools -> Network -> WS**.
2. Confirm `GET /_gox/ws` upgrades with `101 Switching Protocols`.
3. Trigger a server-side interaction (click a button or submit a form) and
   confirm the DOM updates.
4. Leave the tab open for more than 60 seconds and interact again to confirm
   the proxy did not close the idle WebSocket.
5. Verify the origin guard by sending a WebSocket upgrade request whose `Host`
   does not match `Origin`—the server should respond with `403 Forbidden` and
   `websocket origin not allowed`.

---

## Scaling and State

GoVex keeps each open browser tab's component tree and session state in server
memory on the instance that accepted `/_gox/ws`:

- **Single instance**: One GoVex process handles SSR, static files, and live
  WebSocket sessions together. By default, `App.MaxSessions` caps concurrent
  WebSocket sessions at `4096` per instance (returning `503 Service
  Unavailable` once reached).
- **Multiple replicas require sticky sessions**: If you scale horizontally
  across more than one instance, configure your load balancer for session
  affinity (sticky sessions) so a user's requests and WebSocket connection
  route to the same replica. Shared reactive stores (`flow.DefineShared`) are
  also process-local; syncing events across replicas requires an external
  pub/sub layer (such as Redis or PostgreSQL `LISTEN/NOTIFY`).
- **Store durable data in a database**: Component `state` is ephemeral—it lives
  only for the lifetime of the WebSocket session and resets on server restart.
  While the client runtime automatically reconnects with jittered backoff and
  resynchronizes in-DOM `bind=` form inputs, any data that must survive
  restarts or be shared across replicas should be persisted in a database or
  external store.

---

## Graceful Shutdown, Health Checks, and Process Supervision

### Graceful Shutdown

On `SIGINT` or `SIGTERM`, GoVex stops accepting new connections, drains
in-flight HTTP requests, and sends every active WebSocket session a clean
RFC 6455 `1001 Going Away` close frame within a 5-second timeout. Connected
browsers automatically reconnect with jittered backoff.

In Docker or Docker Compose, `docker stop` sends `SIGTERM` by default; ensure
`stop_grace_period` (for example `10s`) is longer than GoVex's 5-second drain
timeout so sessions finish closing before `SIGKILL`.

### Health Checks

`GET /` returns `200 OK` with the server-rendered HTML and can be used directly
as a basic HTTP health check. If your project uses a custom `main.go`, you can
register a dedicated lightweight endpoint on `server.App`:

```go
app.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
    w.WriteHeader(http.StatusOK)
})
```

### Running with systemd

On a Linux VM without containers, run the compiled binary directly under
`systemd` behind Caddy or Nginx:

```ini
[Unit]
Description=My GoVex App
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=www-data
WorkingDirectory=/opt/my-app
Environment=GOX_ADDR=127.0.0.1:8080
ExecStart=/opt/my-app/my-app
Restart=on-failure
RestartSec=2

[Install]
WantedBy=multi-user.target
```

---

## Runtime Defaults Reference

| Setting | Default | Notes |
| --- | --- | --- |
| Listen port (`PORT`) | `3000` | Overridden by `GOX_ADDR` if set |
| WebSocket endpoint | `/_gox/ws` | Same-origin `Host` vs `Origin` check enabled by default |
| Client runtime | `/_gox/client.js` | Served with `ETag`, `Cache-Control: no-cache`, and gzip |
| WebSocket timeouts | `25s` ping / `60s` read / `10s` write | Reaps dead tabs; keep proxy read/send timeouts above `60s` |
| HTTP server timeouts | `10s` read header / `120s` idle | Configured in `server.App.ListenAndServe` |
| Max WebSocket frame | `256 KiB` | Inbound client-to-server frame limit |
| Max concurrent sessions | `4096` | Configurable via `App.MaxSessions` in a custom `main.go` |
| Security headers | `X-Content-Type-Options: nosniff`, `Referrer-Policy: strict-origin-when-cross-origin` | Optional `App.CSP` in a custom `main.go` |
