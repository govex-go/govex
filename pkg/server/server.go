package server

import (
	"io/fs"
	"net/http"
	"os"
	"sync"
	"sync/atomic"

	goxrouter "github.com/newoxanamerym/GoVex/pkg/router"
	goxrt "github.com/newoxanamerym/GoVex/pkg/runtime"
)

// ComponentFactory creates a fresh component instance bound to a runtime Context.
type ComponentFactory func(ctx *goxrt.Context) goxrt.Component

// App serves a GoX application over HTTP (SSR) + WebSocket (live updates & @js bridge).
type App struct {
	Title           string
	TitleTemplate   string
	Lang            string
	HeadHTML        string
	Styles          string
	StaticDir       string
	StaticFS        fs.FS
	Factory         ComponentFactory
	Router          *goxrouter.Tree
	DevMode         bool
	Transitions     string                     // Page transition mode on SPA route changes: "none" (default), "fade", or "slide"
	CheckOrigin     func(r *http.Request) bool // Optional WebSocket Origin validator (defaults to strict same-origin)
	AllowedOrigins  []string                   // Optional WebSocket Origin allowlist; when set, only these origins may upgrade
	MaxEventRate    int                        // Max incoming WebSocket messages per second per connection (<= 0 disables rate limiting)
	EventBurst      int                        // Burst allowance for MaxEventRate (defaults to MaxEventRate when unset)
	MaxMessageBytes int                        // Max incoming WebSocket message size in bytes (<= 0 uses the 256 KiB default)
	WSCompression   bool                       // Negotiate RFC 7692 permessage-deflate on /_gox/ws when the browser offers it (off by default)
	MaxSessions     int                        // Maximum concurrent WebSocket sessions (<= 0 means unlimited)
	CSP             string                     // Optional Content-Security-Policy response header
	activeSessions  atomic.Int64
	mux             *http.ServeMux
	middlewares     []func(http.Handler) http.Handler
	handler         http.Handler
	// staticCache maps a static file key to its *staticAsset (content-hash
	// ETag and gzip body). It holds at most one entry per static file that is
	// read up front (see serveStaticFile); an entry is replaced when the file's
	// size or modification time changes and dropped when building it fails.
	staticCache sync.Map

	shuttingDown atomic.Bool
	shutdownMu   sync.Mutex
	wsMu         sync.Mutex
	wsSessions   map[*wsSession]struct{} // Active WebSocket sessions eligible for shutdown drain
	httpSrv      atomic.Pointer[http.Server]

	reqMu    sync.Mutex
	inFlight int           // Requests currently being served (HTTP + hijacked WebSocket handlers)
	idleCh   chan struct{} // Closed + cleared when inFlight drops to zero
}

const (
	defaultMaxSessions = 4096
	defaultEventRate   = 500
	defaultEventBurst  = 1000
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
		mux:          http.NewServeMux(),
	}
	app.initRoutes()
	app.rebuildHandler()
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
		mux:          http.NewServeMux(),
	}
	app.initRoutes()
	app.rebuildHandler()
	return app
}

func (a *App) initRoutes() {
	a.mux.HandleFunc("/", a.handleIndex)
	a.mux.HandleFunc("/_gox/client.js", a.handleClientJS)
	a.mux.HandleFunc("/_gox/ws", a.handleWS)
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

	a.applySecurityHeaders(w)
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

func (a *App) applySecurityHeaders(w http.ResponseWriter) {
	h := w.Header()
	if h.Get("X-Content-Type-Options") == "" {
		h.Set("X-Content-Type-Options", "nosniff")
	}
	if h.Get("Referrer-Policy") == "" {
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
	}
	if a.CSP != "" && h.Get("Content-Security-Policy") == "" {
		h.Set("Content-Security-Policy", a.CSP)
	}
}
