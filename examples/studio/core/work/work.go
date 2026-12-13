// Package work holds the studio's projects. A real app would read them from a database.
package work

import "strings"

// Project is one piece of work.
type Project struct {
	ID, Name, Summary, About, Cover string
}

// Projects are listed in the order they are shown.
var Projects = []Project{
	{"field-notes", "Field Notes", "A pocket journal for gardeners",
		"Room for what was planted, when it rained and what came up. The cover is printed in one ink on recycled board.", "/covers/field-notes.svg"},
	{"common-ground", "Common Ground", "Identity for a neighbourhood trust",
		"Two circles that meet in the middle, used on signs, letters and the side of a van.", "/covers/common-ground.svg"},
	{"northbank", "Northbank", "Signs and maps for a riverside walk",
		"Nine map boards and a set of arrows that people can follow without stopping to read.", "/covers/northbank.svg"},
}

// Find returns a project by ID. An ID nobody has used yet gets an empty project with a readable name.
func Find(id string) Project {
	for _, p := range Projects {
		if p.ID == id {
			return p
		}
	}
	words := strings.Split(id, "-")
	first := []rune(words[0])
	if len(first) > 0 {
		words[0] = strings.ToUpper(string(first[:1])) + string(first[1:])
	}
	return Project{ID: id, Name: strings.Join(words, " "), Summary: "A new project",
		About: "Nothing has been written about this one yet.", Cover: "/covers/new.svg"}
}

// Match is a route and the component it shows.
type Match struct{ Pattern, Page string }

// Route returns the route that matched a path, for the bar at the bottom of the page.
func Route(path string) Match {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	switch {
	case path == "/":
		return Match{"/", "Home"}
	case path == "/about":
		return Match{"/about", "About"}
	case path == "/projects":
		return Match{"/projects", "ProjectList"}
	case path == "/projects/new":
		return Match{"/projects/new", "ProjectNew"}
	case parts[0] == "projects" && len(parts) == 2:
		return Match{"/projects/{id}", "ProjectDetail"}
	case parts[0] == "projects" && len(parts) == 3 && parts[2] == "edit":
		return Match{"/projects/{id}/edit", "ProjectEdit"}
	case parts[0] == "docs" && len(parts) > 1:
		return Match{"/docs/{path...}", "Docs"}
	case path == "/admin":
		return Match{"/admin", "Dashboard"}
	case path == "/admin/users":
		return Match{"/admin/users", "UserList"}
	case parts[0] == "admin" && len(parts) == 3 && parts[1] == "users":
		return Match{"/admin/users/{id}", "UserDetail"}
	}
	return Match{"_", "NotFound"}
}
