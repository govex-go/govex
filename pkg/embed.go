package pkg

import "embed"

// EmbeddedSDK holds the minimal GoX runtime, server, and styles packages so the
// `gox` binary is 100% standalone on any machine without needing the GoX source repo.
//
//go:embed runtime/runtime.go runtime/events.go runtime/client.go runtime/rpc.go runtime/html.go runtime/reconcile.go runtime/style.go runtime/head.go runtime/harness.go
//go:embed router/radix.go router/nav.go router/components.go
//go:embed flow/flow.go flow/history.go
//go:embed server/server.go server/render.go server/rpc.go server/session.go server/session_events.go server/session_patch.go server/diff.go server/session_bridge.go server/shutdown.go server/static.go server/ws.go server/ws_deflate.go server/client.js
//go:embed styles/styles.go styles/compile.go styles/helpers.go styles/merge.go
var EmbeddedSDK embed.FS
