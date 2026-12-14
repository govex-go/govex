// Package catalog lists the examples shown on the site and loads their source.
package catalog

import (
	"io/fs"
	"strings"
	"sync"

	"website/core/code"
	"website/core/demos"
	"website/core/play"

	"github.com/newoxanamerym/GoVex/pkg/runtime"
)

// File is one highlighted source file.
type File struct {
	Name  string
	Lines int
	Code  runtime.HTML
}

// Example is a small app that runs on its own page.
type Example struct {
	Slug   string
	Title  string
	Icon   string // pixel icon name
	Ground string // tile colour class
	Wide   bool   // spans two columns and shows its own board instead of the icon
	// BoardWidth and BoardHeight are the intrinsic size of the wide card art.
	// They give the card image its aspect ratio before the SVG loads, so the
	// card box is reserved on first paint instead of resizing when it arrives.
	BoardWidth  int
	BoardHeight int
	Summary     string
	Detail      string
	Topic       string
	Guide       string // slug of the guide that explains it
	Names       []string
	Files       []File
}

// Topic is a filter in the gallery.
type Topic struct {
	Name  string
	Count int
}

// App is a full project in the repository's examples directory.
type App struct{ Name, Does string }

const (
	shared = "Shared"
	state  = "State"
	forms  = "Forms and keys"
	onGo   = "Go on the server"
	styles = "Styles"
)

var examples = []Example{
	{Slug: "pixel-wall", Title: "Pixel wall", Icon: "wall", Ground: "cobalt", Wide: true, BoardWidth: 1000, BoardHeight: 600, Topic: shared, Guide: "flow-state",
		Summary: "Paint a square and every open tab sees it.",
		Detail:  "Every visitor paints the same grid. One shared flow holds it in memory, and each change re-renders the tabs that are watching.",
		Names:   []string{"PixelWall.gox", "wall.go"}},
	{Slug: "worker-pool", Title: "Worker pool", Icon: "jobs", Ground: "sun", Topic: onGo, Guide: "syntax-and-imports",
		Summary: "Watch goroutines work through a queue, live.",
		Detail:  "Choose how many workers share 48 slow jobs. They are goroutines reading from a channel, and ctx.Update sends their progress to the page.",
		Names:   []string{"WorkerPool.gox", "jobs.go"}},
	{Slug: "tiny-sheet", Title: "Tiny sheet", Icon: "sheet", Ground: "ice", Topic: forms, Guide: "syntax-and-imports",
		Summary: "A spreadsheet that reads its formulas with Go's own parser.",
		Detail:  "Change a price or a formula and the totals follow. The parser is go/parser from the standard library, so there was no parser to write.",
		Names:   []string{"TinySheet.gox", "sheet.go"}},
	{Slug: "split-bill", Title: "Split the bill", Icon: "bill", Ground: "sun", Topic: state, Guide: "syntax-and-imports",
		Summary: "Two sliders and a value worked out from both.",
		Detail:  "Drag either slider. The server receives the new value, works out each share and sends the result back.",
		Names:   []string{"SplitBill.gox"}},
	{Slug: "package-search", Title: "Package search", Icon: "search", Ground: "cyan", Topic: forms, Guide: "syntax-and-imports",
		Summary: "Results follow your typing, filtered in Go.",
		Detail:  "Search the standard library by name or by what it does. The filter is an ordinary Go function over a slice.",
		Names:   []string{"PackageSearch.gox", "packages.go"}},
	{Slug: "reading-list", Title: "Reading list", Icon: "books", Ground: "ice", Topic: forms, Guide: "syntax-and-imports",
		Summary: "Enter adds a title. Escape clears the field.",
		Detail:  "A small list with a text field that listens for keys, checkboxes that remember, and rows that keep their place when others go.",
		Names:   []string{"ReadingList.gox"}},
	{Slug: "minesweeper", Title: "Minesweeper", Icon: "mine", Ground: "cyan", Wide: true, BoardWidth: 464, BoardHeight: 212, Topic: onGo, Guide: "testing-components",
		Summary: "The mines never leave the server.",
		Detail:  "View source will not help you. The browser receives the squares you have opened and nothing about the rest.",
		Names:   []string{"Minesweeper.gox", "mines.go"}},
	{Slug: "regex-lab", Title: "Regex lab", Icon: "regex", Ground: "blush", Topic: onGo, Guide: "syntax-and-imports",
		Summary: "Test a Go regular expression as you write it.",
		Detail:  "The pattern runs on the server with the regexp package, so what matches here matches in your program.",
		Names:   []string{"RegexLab.gox", "regex.go"}},
	{Slug: "fractal", Title: "Fractal", Icon: "fractal", Ground: "blush", Topic: onGo, Guide: "architecture",
		Summary: "Every click draws a new picture in Go.",
		Detail:  "Choose a spot to look closer. The server splits the picture between goroutines, encodes a PNG and sends it inside the next update.",
		Names:   []string{"Fractal.gox", "fractal.go"}},
	{Slug: "undo-board", Title: "Undo board", Icon: "undo", Ground: "sun", Topic: state, Guide: "flow-state",
		Summary: "Move cards, then step back through every move.",
		Detail:  "The board is a session flow with history turned on. Undo and redo come from the framework, so the component only moves cards.",
		Names:   []string{"UndoBoard.gox", "board.go"}},
	{Slug: "gofmt", Title: "Gofmt", Icon: "format", Ground: "ice", Topic: onGo, Guide: "syntax-and-imports",
		Summary: "Paste untidy Go and get it back formatted.",
		Detail:  "The button calls go/format, the package behind gofmt. Syntax errors come back with the line they are on.",
		Names:   []string{"Gofmt.gox"}},
	{Slug: "auto-grid", Title: "Auto grid", Icon: "grid", Ground: "blush", Topic: styles, Guide: "styling-and-responsive",
		Summary: "A responsive grid from one Go call.",
		Detail:  "Change the narrowest column and the gap. The grid refits itself with no breakpoints to write.",
		Names:   []string{"AutoGrid.gox"}},
	{Slug: "browser-bridge", Title: "Browser bridge", Icon: "bridge", Ground: "sun", Topic: onGo, Guide: "syntax-and-imports",
		Summary: "Go asks the browser a question and waits for the answer.",
		Detail:  "A click handler calls JavaScript, gets typed values back and carries on in Go.",
		Names:   []string{"BrowserBridge.gox"}},
}

// Apps are the larger projects, run from a clone.
var Apps = []App{
	{"hello", "One file with a counter. Start here."},
	{"landing", "A marketing page with a project filter and a contact form"},
	{"studio", "Many pages, nested layouts, typed route parameters and a guarded admin area"},
	{"flowcart", "A shop with a cart, live search and activity shared between tabs"},
	{"collab-board", "A task board that several people edit at once, with undo"},
	{"notes", "Notes saved to a JSON file that survive a server restart"},
	{"taskboard", "Create, edit and delete tasks in a modular project"},
}

var load = sync.OnceValue(func() []Example {
	for i := range examples {
		for _, name := range examples[i].Names {
			var from fs.FS = demos.Sources
			if strings.HasSuffix(name, ".go") {
				from = play.Sources
			}
			src, err := fs.ReadFile(from, name)
			if err != nil {
				panic(err) // The file list is fixed at build time.
			}
			text := strings.TrimSpace(strings.ReplaceAll(string(src), "\r\n", "\n"))
			examples[i].Files = append(examples[i].Files, File{
				Name:  name,
				Lines: strings.Count(text, "\n") + 1,
				Code:  code.Highlight("go", strings.ReplaceAll(text, "\t", "    ")),
			})
		}
	}
	return examples
})

// All returns every example in gallery order.
func All() []Example { return load() }

// ByTopic returns the examples of one topic, or all of them when topic is empty.
func ByTopic(topic string) []Example {
	if topic == "" {
		return load()
	}
	var out []Example
	for _, e := range load() {
		if e.Topic == topic {
			out = append(out, e)
		}
	}
	return out
}

// Topics returns the filters in the order they first appear.
func Topics() []Topic {
	var out []Topic
next:
	for _, e := range load() {
		for i := range out {
			if out[i].Name == e.Topic {
				out[i].Count++
				continue next
			}
		}
		out = append(out, Topic{Name: e.Topic, Count: 1})
	}
	return out
}

// Find returns an example and its neighbours. The gallery wraps around.
func Find(slug string) (e, prev, next Example, ok bool) {
	all := load()
	for i := range all {
		if all[i].Slug == slug {
			n := len(all)
			return all[i], all[(i+n-1)%n], all[(i+1)%n], true
		}
	}
	return Example{}, Example{}, Example{}, false
}

// Excerpt is the part of SplitBill.gox shown beside the running copy on the home page.
var Excerpt = code.Highlight("go", `state bill = 84.0
state people = 4
derived each = bill / float64(max(people, 1))

<input type="range" bind:live:30={bill} />
<input type="range" bind:live:30={people} />

<strong>{fmt.Sprintf("%.2f", each)}</strong>`)
