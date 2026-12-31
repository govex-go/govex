package server

import (
	"io/fs"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"

	goxrouter "github.com/govex-go/govex/pkg/router"
	goxrt "github.com/govex-go/govex/pkg/runtime"
)

// ComponentFactory creates a fresh component instance bound to a runtime Context.
type ComponentFactory func(ctx *goxrt.Context) goxrt.Component

// App serves a GoX application over HTTP (SSR) + WebSocket (live updates & @js bridge).
type App struct {
	Title                   string
	TitleTemplate           string
	Lang                    string
	HeadHTML                string
	Styles                  string
	StaticDir               string
	StaticFS                fs.FS
	Factory                 ComponentFactory
	Router                  *goxrouter.Tree
	DevMode                 bool
	Transitions             string                     // Page transition mode on SPA route changes: "none" (default), "fade", "slide", or "custom"
	CheckOrigin             func(r *http.Request) bool // Optional WebSocket Origin validator (defaults to strict same-origin)
	AllowedOrigins          []string                   // Optional WebSocket Origin allowlist; when set, only these origins may upgrade
	MaxEventRate            int                        // Max incoming WebSocket frames per second per connection, counting data, continuation, ping and pong frames (close frames are exempt; <= 0 disables rate limiting)
	EventBurst              int                        // Burst allowance for MaxEventRate (defaults to MaxEventRate when unset)
	MaxMessageBytes         int                        // Max incoming WebSocket message size in bytes (<= 0 uses the 256 KiB default)
	WSCompression           bool                       // Negotiate RFC 7692 permessage-deflate on /_gox/ws when the browser offers it (off by default)
	MaxSessions             int                        // Maximum concurrent WebSocket sessions (<= 0 means unlimited)
	MaxUploadBytes          int64                      // Maximum multipart body size for /_gox/upload (<= 0 defaults to 32 MiB)
	CSP                     string                     // Content-Security-Policy response header (New defaults to "object-src 'none'; base-uri 'self'; frame-ancestors 'self'"; empty disables it)
	XFrameOptions           string                     // X-Frame-Options response header (New defaults to "SAMEORIGIN"; empty or "-" disables it)
	ReferrerPolicy          string                     // Referrer-Policy header value (New defaults it to strict-origin-when-cross-origin; empty disables it)
	PermissionsPolicy       string                     // Permissions-Policy header value (New defaults it to camera=(), microphone=(), geolocation=(), payment=(); empty disables it)
	CrossOriginOpenerPolicy string                     // Cross-Origin-Opener-Policy header value (New defaults it to same-origin; empty disables it)
	HSTS                    string                     // Strict-Transport-Security header value, sent on HTTPS requests only (New defaults it to max-age=31536000; includeSubDomains; empty disables it)
	XContentTypeOptions     string                     // X-Content-Type-Options header value (New defaults it to nosniff; empty disables it)
	TrustProxy              bool                       // Trust X-Forwarded-Proto/X-Forwarded-Host from any peer; only enable when a trusted reverse proxy strips client-supplied headers
	TrustedProxies          []string                   // Trusted proxy IPs or CIDRs (or "*") that may set X-Forwarded-Proto/X-Forwarded-Host; forwarded headers are honoured only from matching peers
	activeSessions          atomic.Int64
	cookies                 cookieStore
	mux                     *http.ServeMux
	middlewares             []func(http.Handler) http.Handler
	handler                 http.Handler
	// staticCache maps a static file key to its *staticAsset (content-hash
	// ETag and gzip body). It holds at most one entry per static file that is
	// read up front (see serveStaticFile); an entry is replaced when the file's
	// size or modification time changes and dropped when building it fails.
	staticCache sync.Map

	headMu         sync.Mutex
	cachedHeadHTML string
	cachedHeadTags []goxrt.HeadTag

	shuttingDown atomic.Bool
	shutdownMu   sync.Mutex
	wsMu         sync.Mutex
	wsSessions   map[*wsSession]struct{} // Active WebSocket sessions eligible for shutdown drain
	wsByID       map[string]*wsSession   // Active WebSocket sessions keyed by tab session ID
	httpSrv      atomic.Pointer[http.Server]

	reqMu    sync.Mutex
	inFlight int           // Requests currently being served (HTTP + hijacked WebSocket handlers)
	idleCh   chan struct{} // Closed + cleared when inFlight drops to zero

	rpcRateMu   sync.Mutex
	rpcLimiters map[string]*rpcRateEntry
}

const (
	defaultMaxSessions = 4096
	defaultEventRate   = 500
	defaultEventBurst  = 1000

	defaultCSP                     = "object-src 'none'; base-uri 'self'; frame-ancestors 'self'"
	defaultXFrameOptions           = "SAMEORIGIN"
	defaultReferrerPolicy          = "strict-origin-when-cross-origin"
	defaultPermissionsPolicy       = "camera=(), microphone=(), geolocation=(), payment=()"
	defaultCrossOriginOpenerPolicy = "same-origin"
	defaultHSTS                    = "max-age=31536000; includeSubDomains"
	defaultXContentTypeOptions     = "nosniff"
)

// New creates a new GoX HTTP/WebSocket server for the given root component factory.
func New(title string, factory ComponentFactory) *App {
	app := &App{
		Title:        title,
		Lang:         "en",
		Factory:      factory,
		DevMode:      os.Getenv("GOX_DEV") == "1",
		MaxEventRate: defaultEventRate,
		EventBurst:   defaultEventBurst,
		MaxSessions:  defaultMaxSessions,

		CSP:                     defaultCSP,
		XFrameOptions:           defaultXFrameOptions,
		ReferrerPolicy:          defaultReferrerPolicy,
		PermissionsPolicy:       defaultPermissionsPolicy,
		CrossOriginOpenerPolicy: defaultCrossOriginOpenerPolicy,
		HSTS:                    defaultHSTS,
		XContentTypeOptions:     defaultXContentTypeOptions,
		mux:                     http.NewServeMux(),
	}
	app.initRoutes()
	app.rebuildHandler()
	return app
}

// Manifest mirrors the compiled `_app.gox` `app { ... }` configuration so custom
// `main.go` entrypoints can construct an *App without copying fields manually.
type Manifest struct {
	Lang          string
	Title         string
	TitleTemplate string
	Src           string
	Static        string
	Transitions   string
	HeadHTML      string
}

// NewFromConfig creates a router-backed *App from a compiled `app { ... }` manifest
// (for example `server.NewFromConfig(rootpkg.AppConfig(), rootpkg.BuildRouter())`)
// and optionally mounts an embedded or OS static filesystem.
func NewFromConfig(cfg Manifest, tree *goxrouter.Tree, staticFS ...fs.FS) *App {
	title := cfg.Title
	if title == "" {
		title = "GoVex"
	}
	app := NewWithRouter(title, tree)
	if cfg.Lang != "" {
		app.Lang = cfg.Lang
	}
	app.TitleTemplate = cfg.TitleTemplate
	app.Transitions = cfg.Transitions
	app.HeadHTML = cfg.HeadHTML
	if len(staticFS) > 0 && staticFS[0] != nil {
		app.StaticFS = staticFS[0]
	} else if cfg.Static != "" {
		app.StaticDir = cfg.Static
	}
	return app
}

// NewWithRouter creates a new GoX HTTP/WebSocket server backed by a radix-tree router.
func NewWithRouter(title string, tree *goxrouter.Tree) *App {
	app := &App{
		Title:        title,
		Lang:         "en",
		Router:       tree,
		DevMode:      os.Getenv("GOX_DEV") == "1",
		MaxEventRate: defaultEventRate,
		EventBurst:   defaultEventBurst,
		MaxSessions:  defaultMaxSessions,

		CSP:                     defaultCSP,
		XFrameOptions:           defaultXFrameOptions,
		ReferrerPolicy:          defaultReferrerPolicy,
		PermissionsPolicy:       defaultPermissionsPolicy,
		CrossOriginOpenerPolicy: defaultCrossOriginOpenerPolicy,
		HSTS:                    defaultHSTS,
		XContentTypeOptions:     defaultXContentTypeOptions,
		mux:                     http.NewServeMux(),
	}
	app.initRoutes()
	app.rebuildHandler()
	return app
}

func (a *App) initRoutes() {
	a.mux.HandleFunc("/", a.handleIndex)
	a.mux.HandleFunc("/_gox/client.js", a.handleClientJS)
	a.mux.HandleFunc("/_gox/ws", a.handleWS)
	a.mux.HandleFunc("/_gox/components.js", a.handleComponentsJS)
	a.mux.HandleFunc("/_gox/rpc", a.handleRPC)
	a.mux.HandleFunc("/_gox/upload", a.handleUpload)
	a.mux.HandleFunc("/_gox/cookie", a.handleCookie)
}

func (a *App) rebuildHandler() {
	var h http.Handler = a.mux
	for i := len(a.middlewares) - 1; i >= 0; i-- {
		h = a.middlewares[i](h)
	}
	a.handler = h
}

// Use appends standard Go HTTP middleware wrapping SSR, static, WebSocket, and custom handlers.
// Middleware executes in registration order (the first added runs outermost).
func (a *App) Use(mw ...func(http.Handler) http.Handler) {
	for _, m := range mw {
		if m != nil {
			a.middlewares = append(a.middlewares, m)
		}
	}
	a.rebuildHandler()
}

// Handle registers a custom HTTP handler for pattern on the underlying ServeMux.
func (a *App) Handle(pattern string, handler http.Handler) {
	a.mux.Handle(pattern, handler)
}

// HandleFunc registers a custom HTTP handler function for pattern on the underlying ServeMux.
func (a *App) HandleFunc(pattern string, fn http.HandlerFunc) {
	a.mux.HandleFunc(pattern, fn)
}

func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.beginRequest()
	defer a.endRequest()

	a.applySecurityHeaders(w, r)
	h := a.handler
	if h == nil {
		h = a.mux
	}
	h.ServeHTTP(w, r)
}

// ActiveSessions returns the number of currently active WebSocket tab sessions.
func (a *App) ActiveSessions() int64 {
	return a.activeSessions.Load()
}

func (a *App) applySecurityHeaders(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	set := func(name, value string) {
		if value = strings.TrimSpace(value); value != "" && h.Get(name) == "" {
			h.Set(name, value)
		}
	}
	setOptOut := func(name, value string) {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" || trimmed == "-" || h.Get(name) != "" {
			return
		}
		h.Set(name, trimmed)
	}
	if a == nil {
		set("X-Content-Type-Options", defaultXContentTypeOptions)
		set("X-Frame-Options", defaultXFrameOptions)
		set("Referrer-Policy", defaultReferrerPolicy)
		set("Permissions-Policy", defaultPermissionsPolicy)
		set("Cross-Origin-Opener-Policy", defaultCrossOriginOpenerPolicy)
		set("Content-Security-Policy", defaultCSP)
		return
	}
	set("X-Content-Type-Options", a.XContentTypeOptions)
	setOptOut("X-Frame-Options", a.XFrameOptions)
	set("Referrer-Policy", a.ReferrerPolicy)
	set("Permissions-Policy", a.PermissionsPolicy)
	set("Cross-Origin-Opener-Policy", a.CrossOriginOpenerPolicy)
	set("Content-Security-Policy", a.CSP)
	// Browsers ignore Strict-Transport-Security on plain HTTP, and sending it
	// there can mask a misconfigured deployment, so only send it when the
	// effective (direct or trusted-proxy) scheme is HTTPS.
	if value := strings.TrimSpace(a.HSTS); value != "" && h.Get("Strict-Transport-Security") == "" && a.requestIsHTTPS(r) {
		h.Set("Strict-Transport-Security", value)
	}
}

// trustsForwardedHeaders reports whether X-Forwarded-Proto/X-Forwarded-Host
// may be honoured for r. By default they are ignored, so clients cannot spoof
// their scheme or host. TrustProxy trusts any peer (only safe when a reverse
// proxy strips client-supplied forwarded headers); TrustedProxies restricts
// trust to the listed IPs/CIDRs (or "*" for any peer).
func (a *App) trustsForwardedHeaders(r *http.Request) bool {
	if a == nil || r == nil {
		return false
	}
	if a.TrustProxy {
		return true
	}
	if len(a.TrustedProxies) == 0 {
		return false
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(strings.TrimSpace(host))
	if ip == nil {
		return false
	}
	for _, raw := range a.TrustedProxies {
		raw = strings.TrimSpace(raw)
		switch {
		case raw == "":
			continue
		case raw == "*":
			return true
		case strings.Contains(raw, "/"):
			if _, cidr, err := net.ParseCIDR(raw); err == nil && cidr.Contains(ip) {
				return true
			}
		default:
			if peer := net.ParseIP(raw); peer != nil && peer.Equal(ip) {
				return true
			}
		}
	}
	return false
}

// forwardedProto returns the client-facing scheme from a trusted
// X-Forwarded-Proto header, or "" when untrusted or not http/https. When a
// proxy appends hops ("https, http") the first value is the original scheme.
func (a *App) forwardedProto(r *http.Request) string {
	if !a.trustsForwardedHeaders(r) {
		return ""
	}
	value, _, _ := strings.Cut(r.Header.Get("X-Forwarded-Proto"), ",")
	switch proto := strings.ToLower(strings.TrimSpace(value)); proto {
	case "http", "https":
		return proto
	}
	return ""
}

// forwardedHost returns the client-facing host from a trusted
// X-Forwarded-Host header, or "" when untrusted or malformed.
func (a *App) forwardedHost(r *http.Request) string {
	if !a.trustsForwardedHeaders(r) {
		return ""
	}
	value, _, _ := strings.Cut(r.Header.Get("X-Forwarded-Host"), ",")
	host := strings.TrimSpace(value)
	if !validForwardedHost(host) {
		return ""
	}
	return host
}

func validForwardedHost(host string) bool {
	if host == "" || len(host) > 253 {
		return false
	}
	for _, ch := range host {
		switch {
		case ch >= 'a' && ch <= 'z', ch >= 'A' && ch <= 'Z', ch >= '0' && ch <= '9':
		case ch == '.' || ch == '-' || ch == ':' || ch == '[' || ch == ']':
		default:
			return false
		}
	}
	return true
}

// effectiveHost is the host the client used: the trusted forwarded host when
// present, otherwise the request Host.
func (a *App) effectiveHost(r *http.Request) string {
	if r == nil {
		return ""
	}
	if host := a.forwardedHost(r); host != "" {
		return host
	}
	return r.Host
}

// effectiveScheme is the scheme the client used: trusted X-Forwarded-Proto
// when present, otherwise HTTPS when the connection (or test request) is TLS.
func (a *App) effectiveScheme(r *http.Request) string {
	if r == nil {
		return ""
	}
	if proto := a.forwardedProto(r); proto != "" {
		return proto
	}
	if r.TLS != nil {
		return "https"
	}
	if r.URL != nil && strings.EqualFold(r.URL.Scheme, "https") {
		return "https"
	}
	return "http"
}

func (a *App) requestIsHTTPS(r *http.Request) bool {
	return a.effectiveScheme(r) == "https"
}
