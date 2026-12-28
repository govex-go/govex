package cli

import "strings"

// buildFlowTemplate scaffolds a multi-page app wired with a pkg/flow store
// (`flow` / `derived flow` / Actions) and a modular theme package.
// The "{{MOD}}" placeholder is replaced with the project module name.
func buildFlowTemplate(modName, appTitle string) []scaffoldFile {
	render := func(s string) string {
		return strings.ReplaceAll(s, "{{MOD}}", modName)
	}
	return []scaffoldFile{
		{
			relPath: ".gitignore",
			content: ".gox/\ndist/\n*.exe\n",
		},
		{
			relPath: "go.mod",
			content: "module " + modName + "\n\ngo " + defaultGoVersion(sdkMinGoVersion) + "\n",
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
			content: render(`mod __app__

from "layouts" use { Main }
from "pages"   use { Home, About, NotFound }

app {
    lang          = "en"
    title         = "` + appTitle + `"
    titleTemplate = "%s | ` + appTitle + `"
    src           = "./core"
    static        = "./public"
    transitions   = "fade"

    head (
        <link rel="icon" href="/favicon.svg" />
        <meta name="description" content="Built with GoVex: flow store, derived state, and modular theme." />
    )
}

routes {
    layout Main

    "/"      -> Home
    "/about" -> About
    _        -> NotFound
}
`),
		},
		{
			relPath: "public/favicon.svg",
			content: `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32">
  <rect width="32" height="32" rx="8" fill="#0b1120" />
  <path d="M8 16.5l5 5 11-11" fill="none" stroke="#00d4ff" stroke-width="3" stroke-linecap="round" stroke-linejoin="round" />
</svg>
`,
		},
		{
			relPath: "core/store/tasks.go",
			content: render(`package store

import "github.com/govex-go/govex/pkg/flow"

// Task is a single item in the shared task list.
type Task struct {
	ID   int
	Text string
	Done bool
}

// TasksState is the session-scoped state behind the "tasks" flow.
type TasksState struct {
	Items  []Task
	NextID int
}

// TasksActions are the business operations exposed as tasks.Actions.*.
type TasksActions struct {
	Add    func(text string)
	Toggle func(id int)
	Remove func(id int)
	Clear  func()
}

// Tasks is session-isolated: each browser tab owns its own Vault entry.
// Pages bind it with ` + "`flow tasks = store.Tasks`" + ` and read it without prop drilling.
var Tasks = flow.DefineWithActions("tasks", TasksState{
	Items: []Task{
		{ID: 1, Text: "Explore the core/store flow", Done: true},
		{ID: 2, Text: "Customize core/theme/styles.go", Done: false},
	},
	NextID: 3,
}, func(ctrl flow.Controller[TasksState]) TasksActions {
	return TasksActions{
		Add: func(text string) {
			if text == "" {
				return
			}
			ctrl.Mutate(func(s *TasksState) {
				s.Items = append(s.Items, Task{ID: s.NextID, Text: text})
				s.NextID++
			})
		},
		Toggle: func(id int) {
			ctrl.Mutate(func(s *TasksState) {
				for i := range s.Items {
					if s.Items[i].ID == id {
						s.Items[i].Done = !s.Items[i].Done
						return
					}
				}
			})
		},
		Remove: func(id int) {
			ctrl.Mutate(func(s *TasksState) {
				for i := range s.Items {
					if s.Items[i].ID == id {
						s.Items = append(s.Items[:i], s.Items[i+1:]...)
						return
					}
				}
			})
		},
		Clear: func() {
			ctrl.Reset()
		},
	}
})

// OpenCount is derived from Tasks and recomputes whenever the list changes.
var OpenCount = flow.Derived(Tasks, func(s TasksState) int {
	n := 0
	for _, t := range s.Items {
		if !t.Done {
			n++
		}
	}
	return n
})

// DoneCount is derived from Tasks and recomputes whenever the list changes.
var DoneCount = flow.Derived(Tasks, func(s TasksState) int {
	n := 0
	for _, t := range s.Items {
		if t.Done {
			n++
		}
	}
	return n
})
`),
		},
		{
			relPath: "core/theme/styles.go",
			content: `package theme

import goxstyles "github.com/govex-go/govex/pkg/styles"

// Design tokens live in one Go package so .gox files stay readable.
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
	Row = goxstyles.Style{
		Display:    "flex",
		FlexWrap:   "wrap",
		AlignItems: "center",
		Gap:        "10px",
	}
	Muted = goxstyles.Style{
		Color:    "#64748b",
		FontSize: "14px",
		Dark:     &goxstyles.Style{Color: "#94a3b8"},
	}
	Pill = goxstyles.Style{
		Padding:    "4px 10px",
		Radius:     "999px",
		Bg:         "rgba(0,87,255,.1)",
		Color:      "#0057ff",
		FontSize:   "13px",
		FontWeight: "600",
		Dark:       &goxstyles.Style{Bg: "rgba(0,212,255,.14)", Color: "#7dd3fc"},
	}
	Input = goxstyles.Style{
		Padding: "8px 12px",
		Border:  "1px solid rgba(0,87,255,.24)",
		Radius:  "8px",
		Width:   "260px",
		MaxWidth: "100%",
		Dark:    &goxstyles.Style{Border: "1px solid rgba(125,211,252,.26)", Bg: "#0b1120", Color: "#ecf4ff"},
	}
	Btn = goxstyles.Style{
		Padding:    "8px 14px",
		Radius:     "8px",
		Border:     "none",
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
		Border:     "1px solid rgba(0,87,255,.24)",
		Bg:         "transparent",
		Color:      "#0057ff",
		FontWeight: "600",
		Cursor:     "pointer",
		Hover:      &goxstyles.Style{Bg: "rgba(0,180,240,.08)"},
		Dark:       &goxstyles.Style{Border: "1px solid rgba(125,211,252,.28)", Color: "#7dd3fc"},
	}
	ItemCard = goxstyles.Style{
		Padding:    "12px 14px",
		Radius:     "10px",
		Border:     "1px solid rgba(0,87,255,.1)",
		Display:    "flex",
		AlignItems: "center",
		Gap:        "10px",
		Dark:       &goxstyles.Style{Border: "1px solid rgba(56,189,248,.16)"},
	}
)
`,
		},
		{
			relPath: "core/layouts/Main.gox",
			content: render(`mod layouts

import (
    "govex/router"
    "{{MOD}}/core/store"
    "{{MOD}}/core/theme"
)

export component Main() {
    derived flow openCount = store.OpenCount

    return (
        <div style={theme.Shell}>
            <header style={theme.Header}>
                <router.Link to="/" style={theme.Brand}>` + appTitle + `</router.Link>
                <nav style={theme.Nav}>
                    <router.Link to="/" style={theme.Link} activeStyle={theme.ActiveLink}>Tasks</router.Link>
                    <router.Link to="/about" style={theme.Link} activeStyle={theme.ActiveLink}>About</router.Link>
                    <span style={theme.Pill}>Open: {openCount}</span>
                    <button type="button" style={theme.ThemeBtn} onClick={@js(document.body.classList.toggle("dark"))}>Theme</button>
                </nav>
            </header>
            <main style={theme.Main}>
                <router.Outlet />
            </main>
        </div>
    )
}
`),
		},
		{
			relPath: "core/pages/Home.gox",
			content: render(`mod pages

import (
    "govex/router"
    "{{MOD}}/core/store"
    "{{MOD}}/core/theme"
)

export component Home(nav *router.Nav) {
    nav.SetTitle("Tasks")

    state draft = ""

	flow tasks = store.Tasks
	derived flow openCount = store.OpenCount
	derived flow doneCount = store.DoneCount

	addTask := func() {
		tasks.Actions.Add(draft)
		draft = ""
	}

	return (
		<section style={theme.Card}>
			<div style={theme.Row}>
				<div>
					<h1>Tasks</h1>
					<p style={theme.Muted}>Open: {openCount} - Done: {doneCount}. State lives in core/store and is shared across pages.</p>
				</div>
			</div>

			<div style={theme.Row}>
				<input
					style={theme.Input}
					bind:live={draft}
					placeholder="New task..."
					aria-label="New task"
					onKeyDown={(key string) => {
						if key == "Enter" {
							addTask()
						}
					}}
				/>
				<button type="button" style={theme.Btn} onClick={addTask}>Add</button>
				<button type="button" style={theme.GhostBtn} onClick={() => tasks.Actions.Clear()}>Reset</button>
			</div>

            @go(
                for _, item := range tasks.Data.Items {
                    it := item
                    <article style={theme.ItemCard}>
                        <button type="button" style={theme.GhostBtn} onClick={() => tasks.Actions.Toggle(it.ID)}>
                            Toggle
                        </button>
                        <span>{it.Text}</span>
                        <button type="button" style={theme.GhostBtn} onClick={() => tasks.Actions.Remove(it.ID)}>Remove</button>
                    </article>
                }
            )
        </section>
    )
}
`),
		},
		{
			relPath: "core/pages/About.gox",
			content: render(`mod pages

import (
    "govex/router"
    "{{MOD}}/core/store"
    "{{MOD}}/core/theme"
)

export component About(nav *router.Nav) {
    nav.SetTitle("About")

    derived flow doneCount = store.DoneCount

    return (
        <section style={theme.Card}>
            <h1>About ` + appTitle + `</h1>
            <p>
                This starter wires a <code>flow</code> store in <code>core/store</code> and
                reads a <code>derived flow</code> here: {doneCount} task(s) completed so far.
            </p>
            <p style={theme.Muted}>Routes are set in <code>_app.gox</code>; styles live in <code>core/theme/styles.go</code>.</p>
            <router.Link to="/" style={theme.GhostBtn}>Back to tasks</router.Link>
        </section>
    )
}
`),
		},
		{
			relPath: "core/pages/NotFound.gox",
			content: render(`mod pages

import (
    "govex/router"
    "{{MOD}}/core/theme"
)

export component NotFound(nav *router.Nav) {
    nav.SetTitle("Not Found")

    return (
        <section style={theme.Card}>
            <h1>Page not found</h1>
            <p style={theme.Muted}>The page you requested does not exist.</p>
            <router.Link to="/" style={theme.Btn}>Go home</router.Link>
        </section>
    )
}
`),
		},
	}
}
