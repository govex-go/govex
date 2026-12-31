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
    root       -> "./_app.gox"
    layouts    -> "./core/layouts/"
    pages      -> "./core/pages/"
    components -> "./core/components/"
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
    // "none" (default), "fade", "slide", or "custom"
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

// Change these to give the app its own colors.
const (
	ink   = "#0b1120"
	body  = "#3b4559"
	line  = "#d5dce8"
	blue  = "#0057ff"
	paper = "#ffffff"

	darkInk   = "#f1f5fb"
	darkBody  = "#b7c2d6"
	darkLine  = "#2a3550"
	darkBlue  = "#8fb8ff"
	darkPaper = "#0b1120"
)

var (
	Shell = goxstyles.Style{
		MinHeight:  "100vh",
		Bg:         paper,
		Color:      body,
		FontFamily: "system-ui, -apple-system, sans-serif",
		FontSize:   "17px",
		LineHeight: "26px",
		Dark:       &goxstyles.Style{Bg: darkPaper, Color: darkBody},
	}
	Header = goxstyles.Style{
		BorderBottom: "1px solid " + line,
		Dark:         &goxstyles.Style{BorderColor: darkLine},
	}
	HeaderRow = goxstyles.Style{
		Display:        "flex",
		FlexWrap:       "wrap",
		AlignItems:     "center",
		JustifyContent: "space-between",
		Gap:            "0 24px",
		MaxWidth:       "920px",
		Margin:         "0 auto",
		Padding:        "10px 20px",
	}
	Brand = goxstyles.Style{
		Color:          ink,
		FontWeight:     "700",
		TextDecoration: "none",
		Dark:           &goxstyles.Style{Color: darkInk},
	}
	Nav = goxstyles.Style{
		Display: "flex",
		Gap:     "4px",
		Margin:  "0 -10px",
	}
	Link = goxstyles.Style{
		Padding:        "9px 10px",
		Border:         "0",
		Radius:         "8px",
		Bg:             "none",
		Color:          ink,
		FontFamily:     "inherit",
		FontSize:       "16px",
		LineHeight:     "26px",
		TextDecoration: "none",
		Cursor:         "pointer",
		Hover:          &goxstyles.Style{TextDecoration: "underline"},
		Dark:           &goxstyles.Style{Color: darkInk},
	}
	ActiveLink = Link.Merge(goxstyles.Style{
		Color:      blue,
		FontWeight: "700",
		Dark:       &goxstyles.Style{Color: darkBlue},
	})
	TextLink = goxstyles.Style{
		Color: blue,
		Dark:  &goxstyles.Style{Color: darkBlue},
	}
	Main = goxstyles.Style{
		MaxWidth: "920px",
		Margin:   "0 auto",
		Padding:  "56px 20px",
		Md:       &goxstyles.Style{Padding: "88px 20px"},
	}
	Title = goxstyles.Style{
		Margin:        "0 0 16px",
		Color:         ink,
		FontWeight:    "800",
		FontSize:      "40px",
		LineHeight:    "1.05",
		LetterSpacing: "-0.03em",
		OverflowWrap:  "anywhere",
		Md:            &goxstyles.Style{FontSize: "64px"},
		Dark:          &goxstyles.Style{Color: darkInk},
	}
	Counter = goxstyles.Style{
		Display:    "flex",
		FlexWrap:   "wrap",
		AlignItems: "center",
		Gap:        "16px",
		Margin:     "40px 0",
	}
	Count = goxstyles.Style{
		MinWidth:   "80px",
		Color:      ink,
		FontWeight: "800",
		FontSize:   "48px",
		LineHeight: "52px",
		TextAlign:  "center",
		Extra:      map[string]string{"font-variant-numeric": "tabular-nums"},
		Dark:       &goxstyles.Style{Color: darkInk},
	}
	Note = goxstyles.Style{
		Flex:     "1 1 260px",
		MaxWidth: "420px",
		Margin:   "0",
	}
	Btn = goxstyles.Style{
		Width:      "52px",
		Height:     "52px",
		Padding:    "0",
		Border:     "0",
		Radius:     "10px",
		Bg:         blue,
		Color:      "#ffffff",
		FontSize:   "26px",
		LineHeight: "1",
		Cursor:     "pointer",
		Hover:      &goxstyles.Style{Bg: "#0046cc"},
	}
	GhostBtn = Btn.Merge(goxstyles.Style{
		Border: "1px solid #8c9ab5",
		Bg:     "transparent",
		Color:  ink,
		Hover:  &goxstyles.Style{Bg: "#eef2f9"},
		Dark:   &goxstyles.Style{Color: darkInk, Hover: &goxstyles.Style{Bg: "#1a2540"}},
	})
	Steps = goxstyles.Style{
		Margin:    "0",
		BorderTop: "2px solid " + ink,
		Dark:      &goxstyles.Style{BorderColor: darkInk},
		Rules: map[string]*goxstyles.Style{
			" div": {
				Display:      "flex",
				FlexWrap:     "wrap",
				Gap:          "0 24px",
				Padding:      "12px 0",
				BorderBottom: "1px solid " + line,
				Dark:         &goxstyles.Style{BorderColor: darkLine},
			},
			" dt": {
				Width:      "180px",
				Color:      ink,
				FontWeight: "700",
				Dark:       &goxstyles.Style{Color: darkInk},
			},
			" dd": {Flex: "1 1 320px", Margin: "0"},
		},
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
                <div style={theme.HeaderRow}>
                    <router.Link to="/" style={theme.Brand}>%s</router.Link>
                    <nav style={theme.Nav}>
                        <router.Link to="/" style={theme.Link} activeStyle={theme.ActiveLink}>Home</router.Link>
                        <router.Link to="/about" style={theme.Link} activeStyle={theme.ActiveLink}>About</router.Link>
                        <button type="button" style={theme.Link} onClick={@js(document.body.classList.toggle("dark"))}>Theme</button>
                    </nav>
                </div>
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
			relPath: "core/components/Counter.gox",
			content: fmt.Sprintf(`mod components

import "%s/core/theme"

export component Counter() {
    state count = 0

    return (
        <div style={theme.Counter}>
            <button type="button" style={theme.GhostBtn} aria-label="One less" onClick={() => count--}>−</button>
            <output style={theme.Count}>{count}</output>
            <button type="button" style={theme.Btn} aria-label="One more" onClick={() => count++}>+</button>
            <p style={theme.Note}>This is <code>core/components/Counter.gox</code>. Go keeps the count. Build with <code>--client-js</code> and the browser does.</p>
        </div>
    )
}
`, modName),
		},
		{
			relPath: "core/pages/Home.gox",
			content: fmt.Sprintf(`mod pages

from "components" use { Counter }

import (
    "govex/router"
    "%s/core/theme"
)

export component Home(nav *router.Nav) {
    nav.SetTitle("Home")

    return (
        <section>
            <h1 style={theme.Title}>%s is running</h1>
            <p>Change this heading in <code>core/pages/Home.gox</code> and save. The page follows.</p>
            <Counter />
            <dl style={theme.Steps}>
                <div><dt>Add a page</dt><dd>Put <code>Contact.gox</code> in <code>core/pages</code> and give it a route in <code>_app.gox</code></dd></div>
                <div><dt>Add components</dt><dd><code>govex add vexui</code></dd></div>
                <div><dt>Ship it</dt><dd><code>govex build -o dist/app</code></dd></div>
            </dl>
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
        <section>
            <h1 style={theme.Title}>About %s</h1>
            <p>This page is <code>{nav.Path()}</code>. Its route is in <code>_app.gox</code>, next to the title and the other settings of the app.</p>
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
        <section>
            <h1 style={theme.Title}>Page not found</h1>
            <p>No route matches <code>{nav.Path()}</code>. <router.Link to="/" style={theme.TextLink}>Go to the home page</router.Link></p>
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
