package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// InitOptions configures project scaffolding via InitProject.
type InitOptions struct {
	Dir      string
	Template string // "app" (default) or "minimal"
	Force    bool
}

// InitResult reports the directory, template, module name, and files created.
type InitResult struct {
	Dir      string
	Template string
	Module   string
	Files    []string
}

type scaffoldFile struct {
	relPath string
	content string
}

// InitProject scaffolds a new GoVex starter project inside opts.Dir.
func InitProject(opts InitOptions) (*InitResult, error) {
	dir := strings.TrimSpace(opts.Dir)
	if dir == "" {
		dir = "."
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}

	if info, statErr := os.Stat(absDir); statErr == nil && !info.IsDir() {
		return nil, fmt.Errorf("target path %q exists and is not a directory", opts.Dir)
	}

	tmpl := strings.ToLower(strings.TrimSpace(opts.Template))
	if tmpl == "" {
		tmpl = "app"
	}

	baseName := filepath.Base(absDir)
	modName := sanitizeModuleName(baseName)
	appTitle := humanizeAppTitle(baseName)

	var files []scaffoldFile
	switch tmpl {
	case "app":
		files = buildAppTemplate(modName, appTitle)
	case "minimal":
		files = buildMinimalTemplate(modName, appTitle)
	case "flow":
		files = buildFlowTemplate(modName, appTitle)
	case "fullstack":
		files = buildFullstackTemplate(modName, appTitle)
	case "ext":
		files = buildExtTemplate(modName, appTitle)
	default:
		return nil, fmt.Errorf("unknown template %q (valid: \"app\", \"minimal\", \"flow\", \"fullstack\", \"ext\")", opts.Template)
	}
	files = appendAIGuideFiles(files)

	if !opts.Force {
		if conflicts := findScaffoldConflicts(absDir, files); len(conflicts) > 0 {
			return nil, fmt.Errorf("refusing to overwrite existing file(s): %s (pass --force to overwrite)", strings.Join(conflicts, ", "))
		}
	}

	if err := os.MkdirAll(absDir, 0o755); err != nil {
		return nil, err
	}

	written := make([]string, 0, len(files))
	for _, f := range files {
		target := filepath.Join(absDir, filepath.FromSlash(f.relPath))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(target, []byte(f.content), 0o644); err != nil {
			return nil, err
		}
		written = append(written, f.relPath)
	}

	return &InitResult{
		Dir:      absDir,
		Template: tmpl,
		Module:   modName,
		Files:    written,
	}, nil
}

func findScaffoldConflicts(absDir string, files []scaffoldFile) []string {
	candidates := make(map[string]struct{}, len(files)+3)
	for _, f := range files {
		candidates[f.relPath] = struct{}{}
	}
	for _, sentinel := range []string{"_mod.gox", "_app.gox", "core/App.gox"} {
		candidates[sentinel] = struct{}{}
	}

	var conflicts []string
	for rel := range candidates {
		target := filepath.Join(absDir, filepath.FromSlash(rel))
		if _, err := os.Stat(target); err == nil {
			conflicts = append(conflicts, rel)
		}
	}
	slices.Sort(conflicts)
	return conflicts
}

func sanitizeModuleName(base string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(base) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-':
			b.WriteRune(r)
			prevDash = false
		default:
			if !prevDash && b.Len() > 0 {
				b.WriteByte('-')
				prevDash = true
			}
		}
	}
	name := strings.Trim(b.String(), "-.")
	if name == "" || name[0] < 'a' || name[0] > 'z' {
		return "govex-app"
	}
	return name
}

func humanizeAppTitle(base string) string {
	parts := strings.FieldsFunc(base, func(r rune) bool {
		return r == '-' || r == '_' || r == '.' || r == ' '
	})
	words := make([]string, 0, len(parts))
	for _, p := range parts {
		if p == "" {
			continue
		}
		words = append(words, strings.ToUpper(p[:1])+p[1:])
	}
	if len(words) == 0 {
		return "GoVex App"
	}
	return strings.Join(words, " ")
}

func buildAppTemplate(modName, appTitle string) []scaffoldFile {
	return []scaffoldFile{
		{
			relPath: ".gitignore",
			content: ".gox/\ndist/\n*.exe\n",
		},
		{
			relPath: "go.mod",
			content: fmt.Sprintf("module %s\n\ngo %s\n", modName, defaultGoVersion(sdkMinGoVersion)),
		},
		{
			relPath: "_mod.gox",
			content: `// _mod.gox
map {
    root    -> "./_app.gox"
    layouts -> "./core/layouts/"
    pages   -> "./core/pages/"
}
`,
		},
		{
			relPath: "_app.gox",
			content: fmt.Sprintf(`mod __app__

from "layouts" use { Main }
from "pages"   use { Home, About, NotFound }

app {
    lang          = "en"
    title         = %q
    titleTemplate = %q
    src           = "./core"
    static        = "./public"
    // "none" (default), "fade", or "slide"
    transitions   = "none"

    head (
        <link rel="icon" href="/favicon.svg" />
        <meta name="description" content="Built with GoVex: 100%% pure Go fullstack UI." />
    )
}

routes {
    layout Main

    "/"      -> Home
    "/about" -> About
    _        -> NotFound
}
`, appTitle, "%s | "+appTitle),
		},
		{
			relPath: "public/favicon.svg",
			content: `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32">
  <defs>
    <linearGradient id="gv" x1="0" y1="0" x2="1" y2="1">
      <stop offset="0%" stop-color="#00d4ff" />
      <stop offset="100%" stop-color="#0057ff" />
    </linearGradient>
  </defs>
  <rect width="32" height="32" rx="8" fill="#0b1120" />
  <path d="M21 12.5A6 6 0 1 0 22 16h-5.5" fill="none" stroke="url(#gv)" stroke-width="2.8" stroke-linecap="round" stroke-linejoin="round" />
</svg>
`,
		},
		{
			relPath: "core/theme/styles.go",
			content: `package theme

import goxstyles "github.com/govex-go/govex/pkg/styles"

// When splitting styles across files, use named fields like Home HomeStyles
// in a theme.Set struct so pages can reuse field names without ambiguity.

// Official GoVex brand palette (cyan #00d4ff -> royal blue #0057ff + midnight navy #0b1120).
// Keeping design tokens and reusable styles in a dedicated Go package keeps .gox components clean and readable.
var (
	Shell = goxstyles.Style{
		MinHeight:  "100vh",
		Margin:     "0",
		Padding:    "16px 0 40px",
		Bg:         "#f3f7fc",
		Color:      "#0f172a",
		FontFamily: "system-ui, -apple-system, sans-serif",
		Extra: map[string]string{
			"box-sizing":       "border-box",
			"background-image": "radial-gradient(circle 260px at 10% 14%, rgba(0,212,255,.32) 0%, rgba(0,212,255,.16) 50%, transparent 74%), radial-gradient(circle 300px at 88% 78%, rgba(0,87,255,.22) 0%, rgba(0,87,255,.10) 50%, transparent 74%), radial-gradient(circle 180px at 84% 16%, rgba(56,189,248,.22) 0%, rgba(56,189,248,.09) 48%, transparent 72%)",
		},
		Dark: &goxstyles.Style{
			Bg:    "#0b1120",
			Color: "#ecf4ff",
			Extra: map[string]string{
				"box-sizing":       "border-box",
				"background-image": "radial-gradient(circle 260px at 10% 14%, rgba(0,212,255,.26) 0%, rgba(0,212,255,.11) 50%, transparent 74%), radial-gradient(circle 300px at 88% 78%, rgba(0,87,255,.32) 0%, rgba(0,87,255,.14) 50%, transparent 74%), radial-gradient(circle 180px at 84% 16%, rgba(56,189,248,.18) 0%, rgba(56,189,248,.07) 48%, transparent 72%)",
			},
		},
	}
	Header = goxstyles.Style{
		Display:        "flex",
		FlexWrap:       "wrap",
		AlignItems:     "center",
		JustifyContent: "space-between",
		Gap:            "12px",
		Width:          "calc(100% - 32px)",
		MaxWidth:       "920px",
		Margin:         "0 auto",
		Padding:        "12px 18px",
		Border:         "1px solid rgba(0,87,255,.12)",
		Radius:         "12px",
		Bg:             "#ffffff",
		Dark:           &goxstyles.Style{Border: "1px solid rgba(56,189,248,.16)", Bg: "#111b2e"},
	}
	Brand = goxstyles.Style{
		FontWeight: "700",
		FontSize:   "18px",
		Color:      "#0b1120",
		Extra:      map[string]string{"text-decoration": "none"},
		Dark:       &goxstyles.Style{Color: "#ecf4ff"},
	}
	Nav = goxstyles.Style{
		Display:    "flex",
		AlignItems: "center",
		Gap:        "8px",
	}
	Link = goxstyles.Style{
		Padding:    "6px 12px",
		Radius:     "8px",
		Color:      "#0369a1",
		FontSize:   "14px",
		FontWeight: "600",
		Extra:      map[string]string{"text-decoration": "none"},
		Hover:      &goxstyles.Style{Bg: "rgba(0,180,240,.1)"},
		Dark:       &goxstyles.Style{Color: "#7dd3fc"},
	}
	ActiveLink = Link.Merge(goxstyles.Style{
		Bg:    "#0057ff",
		Color: "#ffffff",
		Hover: &goxstyles.Style{Bg: "#0044cc", Color: "#ffffff"},
		Dark:  &goxstyles.Style{Bg: "#0284c7", Color: "#ffffff"},
	})
	ThemeBtn = goxstyles.Style{
		Padding: "6px 10px",
		Border:  "1px solid rgba(0,87,255,.24)",
		Radius:  "8px",
		Bg:      "transparent",
		Color:   "#0057ff",
		Cursor:  "pointer",
		Dark:    &goxstyles.Style{Border: "1px solid rgba(125,211,252,.26)", Color: "#7dd3fc"},
	}
	Main = goxstyles.Style{
		Width:    "calc(100% - 32px)",
		MaxWidth: "920px",
		Margin:   "24px auto 0",
	}
	Card = goxstyles.Style{
		Padding: "28px",
		Radius:  "12px",
		Border:  "1px solid rgba(0,87,255,.1)",
		Bg:      "#ffffff",
		Dark:    &goxstyles.Style{Border: "1px solid rgba(56,189,248,.16)", Bg: "#111b2e"},
	}
	CenterCard = Card.Merge(goxstyles.Style{
		Padding:   "32px",
		TextAlign: "center",
	})
	Row = goxstyles.Style{
		Display:    "flex",
		FlexWrap:   "wrap",
		AlignItems: "center",
		Gap:        "10px",
		Margin:     "16px 0 0",
	}
	Btn = goxstyles.Style{
		Padding:    "8px 14px",
		Radius:     "8px",
		Border:     "0",
		Bg:         "#0057ff",
		Color:      "#ffffff",
		FontWeight: "600",
		Cursor:     "pointer",
		Hover:      &goxstyles.Style{Bg: "#0044cc"},
		Dark:       &goxstyles.Style{Bg: "#0284c7", Hover: &goxstyles.Style{Bg: "#0ea5e9"}},
	}
	GhostBtn = goxstyles.Style{
		Padding:    "8px 14px",
		Radius:     "8px",
		Border:     "1px solid rgba(0,87,255,.26)",
		Bg:         "transparent",
		Color:      "#0057ff",
		FontWeight: "600",
		Cursor:     "pointer",
		Extra:      map[string]string{"text-decoration": "none"},
		Hover:      &goxstyles.Style{Bg: "rgba(0,180,240,.08)"},
		Dark:       &goxstyles.Style{Border: "1px solid rgba(125,211,252,.28)", Color: "#7dd3fc"},
	}
)
`,
		},
		{
			relPath: "core/layouts/Main.gox",
			content: fmt.Sprintf(`mod layouts

import (
    "govex/router"
    "%s/core/theme"
)

export component Main() {
    return (
        <div style={theme.Shell}>
            <header style={theme.Header}>
                <router.Link to="/" style={theme.Brand}>%s</router.Link>
                <nav style={theme.Nav}>
                    <router.Link to="/" style={theme.Link} activeStyle={theme.ActiveLink}>Home</router.Link>
                    <router.Link to="/about" style={theme.Link} activeStyle={theme.ActiveLink}>About</router.Link>
                    <button type="button" style={theme.ThemeBtn} onClick={@js(document.body.classList.toggle("dark"))}>Theme</button>
                </nav>
            </header>
            <main style={theme.Main}>
                <router.Outlet />
            </main>
        </div>
    )
}
`, modName, appTitle),
		},
		{
			relPath: "core/pages/Home.gox",
			content: fmt.Sprintf(`mod pages

import (
    "govex/router"
    "%s/core/theme"
)

export component Home(nav *router.Nav) {
    nav.SetTitle("Home")
    state count = 0

    return (
        <section style={theme.Card}>
            <h1>Welcome to %s</h1>
            <p>Fullstack Go-First UI compiled with Vex. Edit <code>core/pages/Home.gox</code> or customize <code>core/theme/styles.go</code>.</p>
            <div style={theme.Row}>
                <button type="button" style={theme.Btn} onClick={() => count--}>-1</button>
                <span>Count: <strong>{count}</strong></span>
                <button type="button" style={theme.Btn} onClick={() => count++}>+1</button>
                <button type="button" style={theme.GhostBtn} onClick={() => count = 0}>Reset</button>
                <router.Link to="/about" style={theme.GhostBtn}>About page</router.Link>
            </div>
        </section>
    )
}
`, modName, appTitle),
		},
		{
			relPath: "core/pages/About.gox",
			content: fmt.Sprintf(`mod pages

import (
    "govex/router"
    "%s/core/theme"
)

export component About(nav *router.Nav) {
    nav.SetTitle("About")

    return (
        <section style={theme.Card}>
            <h1>About %s</h1>
            <p>Current route: <code>{nav.Path()}</code></p>
            <p>Routes and HTML metadata are configured in <code>_app.gox</code>.</p>
            <router.Link to="/">Back home</router.Link>
        </section>
    )
}
`, modName, appTitle),
		},
		{
			relPath: "core/pages/NotFound.gox",
			content: fmt.Sprintf(`mod pages

import (
    "govex/router"
    "%s/core/theme"
)

export component NotFound(nav *router.Nav) {
    nav.SetTitle("Page not found")

    return (
        <section style={theme.CenterCard}>
            <h1>404 - Page Not Found</h1>
            <p>No route matched <code>{nav.Path()}</code>.</p>
            <router.Link to="/">Back home</router.Link>
        </section>
    )
}
`, modName),
		},
	}
}

func buildMinimalTemplate(modName, appTitle string) []scaffoldFile {
	return []scaffoldFile{
		{
			relPath: ".gitignore",
			content: ".gox/\ndist/\n*.exe\n",
		},
		{
			relPath: "go.mod",
			content: fmt.Sprintf("module %s\n\ngo %s\n", modName, defaultGoVersion(sdkMinGoVersion)),
		},
		{
			relPath: "_mod.gox",
			content: `// _mod.gox
map {
    root -> "./core/App.gox"
    css  -> "./core/styles/"
}
`,
		},
		{
			relPath: "core/App.gox",
			content: fmt.Sprintf(`mod app

from "css" use "app.css"

export component App() {
    state count = 0

    return (
        <main class="container">
            <section class="card">
                <h1>%s</h1>
                <p class="subtitle">Minimal GoVex starter powered by pure Go and external CSS.</p>
                <div class="row">
                    <button type="button" onClick={() => count--}>-1</button>
                    <span class="count">{count}</span>
                    <button type="button" onClick={() => count++}>+1</button>
                    <button type="button" class="ghost" onClick={() => count = 0}>Reset</button>
                    <button type="button" class="ghost" onClick={@js(document.body.classList.toggle("dark"))}>Theme</button>
                </div>
            </section>
        </main>
    )
}
`, appTitle),
		},
		{
			relPath: "core/styles/app.css",
			content: `* { box-sizing: border-box; }
body {
    margin: 0;
    padding: 2.5rem 1.25rem;
    font-family: system-ui, -apple-system, sans-serif;
    background: #f3f7fc;
    color: #0f172a;
}
body.dark {
    background: #0b1120;
    color: #ecf4ff;
}
.container {
    max-width: 680px;
    margin: 0 auto;
}
.card {
    background: #ffffff;
    border: 1px solid rgba(0, 87, 255, 0.12);
    border-radius: 12px;
    padding: 1.75rem;
}
body.dark .card {
    background: #111b2e;
    border-color: rgba(56, 189, 248, 0.18);
}
.subtitle {
    opacity: 0.78;
    margin-bottom: 1.25rem;
}
.row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.65rem;
}
.count {
    min-width: 2rem;
    text-align: center;
    font-weight: 700;
    font-size: 1.25rem;
}
button {
    padding: 0.5rem 0.9rem;
    border-radius: 8px;
    border: none;
    background: #0057ff;
    color: #ffffff;
    font-weight: 600;
    cursor: pointer;
}
button.ghost {
    background: transparent;
    color: #0057ff;
    border: 1px solid rgba(0, 87, 255, 0.28);
}
body.dark button.ghost {
    color: #7dd3fc;
    border-color: rgba(125, 211, 252, 0.28);
}
`,
		},
	}
}

func buildFullstackTemplate(modName, appTitle string) []scaffoldFile {
	return []scaffoldFile{
		{
			relPath: "go.mod",
			content: fmt.Sprintf("module %s\n\ngo %s\n", modName, defaultGoVersion("1.24")),
		},
		{
			relPath: "_mod.gox",
			content: `map {
    layouts    -> "./core/layouts/"
    pages      -> "./core/pages/"
    components -> "./core/components/"
    css        -> "./core/styles/"
}
`,
		},
		{
			relPath: "_app.gox",
			content: fmt.Sprintf(`mod __app__

from "layouts" use { Main }
from "pages"   use { Home, NotFound }

app {
    lang          = "en"
    title         = %q
    titleTemplate = %q
    src           = "./core"
    static        = "./public"
    transitions   = "fade"
    head (
        <link rel="icon" type="image/svg+xml" href="/favicon.svg" />
    )
}

routes {
    layout Main

    "/" -> Home
    _   -> NotFound
}
`, appTitle, "%s | "+appTitle),
		},
		{
			relPath: ".gitignore",
			content: `.gox/
dist/
app
go.work
`,
		},
		{
			relPath: "public/favicon.svg",
			content: `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64">
  <rect width="64" height="64" rx="14" fill="#0f172a"/>
  <path d="M18 22h28v6H26v6h16v6H26v10h-8V22z" fill="#38bdf8"/>
</svg>
`,
		},
		{
			relPath: "main.go",
			content: fmt.Sprintf(`package main

import (
	"context"
	"embed"
	"io/fs"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	rootpkg "%s/.gox/gen/__app__"
	"%s/server/api"
	"github.com/govex-go/govex/pkg/server"
)

//go:embed public
var publicFS embed.FS

func main() {
	sub, _ := fs.Sub(publicFS, "public")
	app := server.NewFromConfig(rootpkg.AppConfig(), rootpkg.BuildRouter(), sub)
	api.Register(app)

	port := os.Getenv("PORT")
	if port == "" {
		port = "3000"
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	log.Printf("listening on http://127.0.0.1:%%s", port)
	if err := app.ListenAndServeContext(ctx, ":"+port, 10*time.Second); err != nil {
		log.Fatal(err)
	}
}
`, modName, modName),
		},
		{
			relPath: "server/services/status.go",
			content: "package services\n\nimport (\n\t\"runtime\"\n\t\"time\"\n)\n\n// StatusSnapshot holds backend runtime metadata shared between UI flows and HTTP handlers.\ntype StatusSnapshot struct {\n\tService   string `json:\"service\"`\n\tGoVersion string `json:\"goVersion\"`\n\tCheckedAt string `json:\"checkedAt\"`\n}\n\n// GetStatus returns the current backend status snapshot.\nfunc GetStatus(name string) StatusSnapshot {\n\treturn StatusSnapshot{\n\t\tService:   name,\n\t\tGoVersion: runtime.Version(),\n\t\tCheckedAt: time.Now().UTC().Format(time.RFC3339),\n\t}\n}\n",
		},
		{
			relPath: "server/api/routes.go",
			content: fmt.Sprintf(`package api

import (
	"encoding/json"
	"net/http"

	"%s/server/services"
	"github.com/govex-go/govex/pkg/server"
)

// Register attaches custom HTTP API endpoints alongside GoVex routes.
func Register(app *server.App) {
	app.HandleFunc("/api/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(services.GetStatus("ok"))
	})
}
`, modName),
		},
		{
			relPath: "core/theme/styles.go",
			content: `package theme

import "govex/styles"

// When splitting styles across files, use named fields like Home HomeStyles
// in a theme.Set struct so pages can reuse field names without ambiguity.

var Page = styles.Style{
	MaxWidth: styles.Px(760),
	Margin:   "0 auto",
	Padding:  styles.Rem(2),
}

var Card = styles.Style{
	Bg:        styles.Colors.White,
	Border:    "1px solid #e2e8f0",
	Radius:    styles.Px(12),
	Padding:   styles.Rem(1.5),
	MarginTop: styles.Rem(1),
}

var Btn = styles.Style{
	Bg:         styles.Colors.Blue600,
	Color:      styles.Colors.White,
	Padding:    "0.5rem 1rem",
	Radius:     styles.Px(8),
	Border:     "none",
	Cursor:     "pointer",
	FontWeight: "600",
}
`,
		},
		{
			relPath: "core/store/status.go",
			content: fmt.Sprintf(`package store

import (
	"%s/server/services"
	"github.com/govex-go/govex/pkg/flow"
)

type StatusState struct {
	Snapshot services.StatusSnapshot
	Clicks   int
}

type StatusActions struct {
	Refresh func()
}

var Status = flow.DefineSharedWithActions("app-status", StatusState{
	Snapshot: services.GetStatus("ready"),
}, func(c flow.Controller[StatusState]) StatusActions {
	return StatusActions{
		Refresh: func() {
			c.Mutate(func(s *StatusState) {
				s.Clicks++
				s.Snapshot = services.GetStatus("ready")
			})
		},
	}
})
`, modName),
		},
		{
			relPath: "core/components/StatusCard.gox",
			content: fmt.Sprintf(`mod components

import (
    "govex/runtime"
    "%s/core/theme"
)

export component StatusCard(title string, children runtime.Children = nil) {
    return (
        <section style={theme.Card}>
            <h2>{title}</h2>
            @go(if children != nil {
                <div>{children}</div>
            })
        </section>
    )
}
`, modName),
		},
		{
			relPath: "core/layouts/Main.gox",
			content: `mod layouts

import "govex/router"

from "css" use "app.css"

export component Main() {
    return (
        <div class="shell">
            <header class="topbar">
                <nav class="nav">
                    <router.Link to="/">Home</router.Link>
                    <a href="/api/health" target="_blank" rel="noopener noreferrer">/api/health</a>
                </nav>
            </header>
            <main class="main">
                <router.Outlet />
            </main>
        </div>
    )
}
`,
		},
		{
			relPath: "core/pages/Home.gox",
			content: fmt.Sprintf(`mod pages

import (
    "govex/router"
    "%s/core/store"
    "%s/core/theme"
)

from "components" use { StatusCard }

export component Home(nav *router.Nav) {
    nav.SetTitle("Home")
    flow status = store.Status

    return (
        <div style={theme.Page}>
            <h1>%s</h1>
            <StatusCard title="Fullstack Ready">
                <p>Backend Go: {status.Data.Snapshot.GoVersion} · Refreshes: {status.Data.Clicks}</p>
                <button type="button" style={theme.Btn} onClick={status.Actions.Refresh}>Refresh Status</button>
            </StatusCard>
        </div>
    )
}
`, modName, modName, appTitle),
		},
		{
			relPath: "core/pages/NotFound.gox",
			content: `mod pages

import "govex/router"

export component NotFound(nav *router.Nav) {
    ctx.SetStatus(404)
    nav.SetTitle("Not Found")
    return (
        <div>
            <h1>404</h1>
            <p>Page not found. <router.Link to="/">Go home</router.Link></p>
        </div>
    )
}
`,
		},
		{
			relPath: "core/styles/app.css",
			content: `body {
    font-family: system-ui, -apple-system, sans-serif;
    background: #f8fafc;
    color: #0f172a;
}
.topbar {
    border-bottom: 1px solid #e2e8f0;
    background: #ffffff;
    padding: 0.75rem 1.5rem;
}
.nav {
    display: flex;
    gap: 1rem;
}
.nav a {
    color: #2563eb;
    text-decoration: none;
    font-weight: 500;
}
`,
		},
	}
}

func sanitizePkgIdent(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9' && b.Len() > 0) || r == '_' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "ext"
	}
	return b.String()
}

func buildExtTemplate(modName, appTitle string) []scaffoldFile {
	pkgName := sanitizePkgIdent(modName)
	return []scaffoldFile{
		{
			relPath: ".gitignore",
			content: ".gox/\ndist/\n*.exe\n",
		},
		{
			relPath: "go.mod",
			content: fmt.Sprintf("module %s\n\ngo %s\n", modName, defaultGoVersion(sdkMinGoVersion)),
		},
		{
			relPath: "_mod.gox",
			content: fmt.Sprintf(`pkg {
    name -> %q
    entry -> "./entry.gox"
}

map {
    components -> "./components/"
}
`, pkgName),
		},
		{
			relPath: "entry.gox",
			content: fmt.Sprintf(`mod %s

from "components" export { Button }
`, pkgName),
		},
		{
			relPath: "components/Button.gox",
			content: fmt.Sprintf(`mod components

import (
    "govex/runtime"
    "govex/styles"
)

var btnStyle = styles.Style{
    Display:    "inline-flex",
    AlignItems: "center",
    Padding:    "0.55rem 1rem",
    Radius:     "0.5rem",
    Bg:         "#2563eb",
    Color:      "#ffffff",
    FontWeight: "600",
    Border:     "none",
    Cursor:     "pointer",
}

/**
 * Primary action button from %s.
 */
export component Button(onClick func() = nil, children runtime.Children = nil) {
    return (
        <button type="button" style={btnStyle} onClick={onClick}>
            {children}
        </button>
    )
}
`, appTitle),
		},
		{
			relPath: "examples/playground/go.mod",
			content: fmt.Sprintf("module %s-playground\n\ngo %s\n", modName, defaultGoVersion(sdkMinGoVersion)),
		},
		{
			relPath: "examples/playground/_mod.gox",
			content: fmt.Sprintf(`map {
    %s -> local "../../"
    root -> "./App.gox"
}
`, pkgName),
		},
		{
			relPath: "examples/playground/App.gox",
			content: fmt.Sprintf(`mod app

from %q use { Button }

export component App() {
    state clicks = 0

    return (
        <main style="padding: 2rem; font-family: system-ui, sans-serif;">
            <h1>%s Playground</h1>
            <p>Clicks: {clicks}</p>
            <Button onClick={() => clicks += 1}>Click me</Button>
        </main>
    )
}
`, pkgName, appTitle),
		},
		{
			relPath: "README.md",
			content: fmt.Sprintf(`# %s

A reusable [GoVex](https://github.com/govex-go/govex) extension package.

## Develop & Preview

`+"```bash"+`
govex check
govex dev examples/playground
`+"```"+`

## Install in a GoVex App

`+"```bash"+`
govex add github.com/your-name/%s
`+"```"+`
`, appTitle, modName),
		},
	}
}
