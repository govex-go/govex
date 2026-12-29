// Package guides serves the repository's docs/*.md files as pages of the site.
package guides

import (
	"regexp"
	"strings"
	"sync"

	"github.com/govex-go/govex/docs"
)

// Guide is one rendered documentation page.
type Guide struct {
	Slug    string
	Group   string // heading in the sidebar
	Icon    string // pixel icon name
	Title   string
	Summary string
	Doc     Document
}

// Some guides number their headings, which means nothing in a short list.
var numberRE = regexp.MustCompile(`^\d+\. `)

// Guides of one group are next to each other.
var index = []Guide{
	{Slug: "getting-started", Group: "Start", Icon: "start", Title: "Getting started", Summary: "Install the CLI, create a project and run it."},
	{Slug: "editors", Group: "Start", Icon: "editors", Title: "Editors", Summary: "Set up the language server in VS Code, Neovim and others."},
	{Slug: "syntax-and-imports", Group: "Build", Icon: "syntax", Title: "Syntax and imports", Summary: "How a .gox file is put together, and every compiler diagnostic."},
	{Slug: "context", Group: "Build", Icon: "syntax", Title: "Component context (ctx)", Summary: "Async updates, dark mode, viewport detection, and browser effects."},
	{Slug: "flow-state", Group: "Build", Icon: "flow", Title: "Shared and session state", Summary: "Flows for state that outlives a component, with undo and derived values."},
	{Slug: "routing", Group: "Build", Icon: "routing", Title: "Routing", Summary: "Routes, layouts, guards, parameters and static files."},
	{Slug: "styling-and-responsive", Group: "Build", Icon: "styling", Title: "Styling", Summary: "Typed Go styles with breakpoints, states and dark mode."},
	{Slug: "testing-components", Group: "Build", Icon: "testing", Title: "Testing", Summary: "Mount components and routers in memory and assert on the HTML."},
	{Slug: "deployment", Group: "Ship", Icon: "build", Title: "Deployment", Summary: "Put your app online with Docker, Caddy or Nginx."},
	{Slug: "security-notes", Group: "Ship", Icon: "bridge", Title: "Security notes", Summary: "What GoVex escapes for you, and what you have to check yourself."},
	{Slug: "benchmarks", Group: "Ship", Icon: "grid", Title: "Benchmarks", Summary: "How the numbers are measured, and how to run them yourself."},
	{Slug: "creating-extensions", Group: "Go further", Icon: "syntax", Title: "Creating extensions", Summary: "Build, test and publish reusable community GoVex packages."},
	{Slug: "architecture", Group: "Go further", Icon: "architecture", Title: "Architecture", Summary: "What happens between a .gox file and a patched page."},
}

var load = sync.OnceValue(func() []Guide {
	all := make([]Guide, len(index))
	for i, g := range index {
		src, err := docs.Files.ReadFile(g.Slug + ".md")
		if err != nil {
			panic(err) // The file list is fixed at build time.
		}
		g.Doc = Render(strings.ReplaceAll(string(src), "\r\n", "\n"))
		all[i] = g
	}
	return all
})

// All returns every guide in reading order.
func All() []Guide { return load() }

// Group is a part of the guide list with its heading.
type Group struct {
	Name   string
	Guides []Guide
}

// Groups returns every guide in reading order under its group's heading.
func Groups() []Group {
	var out []Group
	for _, g := range load() {
		if len(out) == 0 || out[len(out)-1].Name != g.Group {
			out = append(out, Group{Name: g.Group})
		}
		last := &out[len(out)-1]
		last.Guides = append(last.Guides, g)
	}
	return out
}

// Find returns the guide for slug and its neighbours in reading order.
func Find(slug string) (g, prev, next Guide, ok bool) {
	all := load()
	for i := range all {
		if all[i].Slug != slug {
			continue
		}
		if i > 0 {
			prev = all[i-1]
		}
		if i+1 < len(all) {
			next = all[i+1]
		}
		return all[i], prev, next, true
	}
	return Guide{}, Guide{}, Guide{}, false
}

// Filter returns the guides whose title, summary or headings contain query.
func Filter(query string) []Guide {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return load()
	}
	var out []Guide
	for _, g := range load() {
		text := g.Title + "\n" + g.Summary
		for _, h := range g.Doc.Headings {
			text += "\n" + h.Text
		}
		if strings.Contains(strings.ToLower(text), query) {
			out = append(out, g)
		}
	}
	return out
}

// Sections returns up to n of the guide's main headings.
func (g Guide) Sections(n int) []Heading {
	var out []Heading
	for _, h := range g.Doc.Headings {
		if h.Level == 2 && len(out) < n {
			h.Text = numberRE.ReplaceAllString(h.Text, "")
			out = append(out, h)
		}
	}
	return out
}

// Outline returns the headings for the side of the page. Subheadings are left
// out when they would make the list too long to scan.
func (g Guide) Outline() []Heading {
	deepest := 3
	if len(g.Doc.Headings) > 16 {
		deepest = 2
	}
	var out []Heading
	for _, h := range g.Doc.Headings {
		if h.Level <= deepest {
			out = append(out, h)
		}
	}
	return out
}
