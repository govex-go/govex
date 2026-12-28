package parser

// File represents a parsed .gox source file.
type File struct {
	Module      string
	GoxImports  []GoxImport
	GoImports   []GoImport
	GoDecls     []GoDecl
	ServerFuncs []GoDecl // `server func Name(...) ... { ... }` declarations
	Styles      []StyleBlock
	App         *AppConfig
	Routes      []*RouteBlock
	Components  []*Component
}

// AppConfig represents `app { lang, title, titleTemplate, src, static, transitions, head (...) }` in `_app.gox`.
type AppConfig struct {
	Lang            string
	Title           string
	TitleTemplate   string
	Src             string
	SrcLine         int
	Static          string
	StaticLine      int
	Transitions     string
	TransitionsLine int
	Head            []*ElementNode
	Line            int

	Start, End int
}

// RouteBlock represents `routes { ... }` in `_app.gox` or `export routes Name { ... }` in `mod __route__`.
type RouteBlock struct {
	Exported bool
	Name     string
	Layouts  []string
	Guards   []string
	Entries  []RouteEntry
	Line     int

	Start, End int
}

// RouteEntryKind identifies the entry type inside a `routes` block or prefix group.
type RouteEntryKind int

const (
	RouteTarget RouteEntryKind = iota
	RouteGroup
	RouteRedirect
	RouteFallback
)

// RouteEntry represents a single route mapping, prefix group, redirect, or `_` fallback.
type RouteEntry struct {
	Kind     RouteEntryKind
	Pattern  string
	Target   string // Component name, sub-router name, or redirect URL
	Layouts  []string
	Guards   []string
	Children []RouteEntry
	Line     int
}

// GoDecl represents a top-level reusable Go declaration (type, const, var, func)
// placed outside components and after imports.
type GoDecl struct {
	Code string
	Line int
}

// StyleBlock represents a `@style(...)` CSS block.
type StyleBlock struct {
	CSS  string
	Line int
}

// GoxImport represents:
//
//	from "ui" use { Card, Button, Badge }            (IsNamed: true)
//	from "ui" use ui                                 (IsNamed: false -> imports `mod ui` namespace)
//	from "css" use "app.css"                         (IsCSS: true, Files: ["app.css"])
//	from "css" use { "a.css", "b.css" }              (IsNamed: true, IsCSS: true, Files: ["a.css", "b.css"])
//	from "components" export { Toast, ToastGroup }   (IsExport: true, IsNamed: true)
//	from "components" export { Toast as AlertToast } (IsExport: true, IsNamed: true)
//	from "components" export *                       (IsExport: true, IsWildcard: true)
//	from "styles" export "toast.css"                 (IsExport: true, IsCSS: true, Files: ["toast.css"])
//	from "styles" export { "a.css", "b.css" }        (IsExport: true, IsNamed: true, IsCSS: true, Files: ["a.css", "b.css"])
type GoxImport struct {
	From       string
	IsExport   bool
	IsWildcard bool
	IsNamed    bool
	IsCSS      bool
	Items      []ImportItem
	Files      []string
	Line       int
	Start, End int // Byte offsets of the contents between braces, excluding the braces.
}

// ImportItem is a single imported or re-exported symbol with an optional alias.
type ImportItem struct {
	Name  string
	Alias string
}

// GoImport represents a standard Go import entry inside `import (...)` or `import "..."`.
type GoImport struct {
	Alias string
	Path  string
	Line  int
}

// Component represents `export component Name(params...) { ... }`.
type Component struct {
	Exported     bool
	Name         string
	Params       []Param
	States       []StateDecl
	Derived      []DerivedDecl
	Flows        []FlowDecl
	JSCalls      []JSCall
	Styles       []StyleBlock
	Return       ReturnSite
	EarlyReturns []EarlyReturn
	GoLogic      string // Raw Go logic (excluding top-level state/derived decls and final return view)
	GoLogicLine  int    // 1-based starting line of GoLogic in source
	PlainGoStart int    // Byte offset of the start of the plain Go region.
	PlainGoEnd   int    // Byte offset immediately after the plain Go region.
	View         Node   // The main returned HTML/JSX root node
	Line         int
}

// Param represents a component parameter like `projectID int` or `size int = 24`.
type Param struct {
	Name    string
	Type    string
	Default string
}

// StateDecl represents `state items = tasks` or `state count int = 0`.
type StateDecl struct {
	Name string
	Type string // Optional explicit type
	Init string // Initializer Go expression
	Line int
}

// DerivedDecl represents `derived selectedProject = projects[selected]` or `derived a, b = fn()`.
// Derived values are initialized once at mount and automatically recomputed at the start of every render.
type DerivedDecl struct {
	Name  string   // Primary variable name (first in Names)
	Names []string // All declared variable names for multi-value derived declarations
	Type  string   // Optional explicit type
	Expr  string   // Go expression recomputed on every render
	Line  int
}

// AllNames returns all variable names declared by d.
func (d DerivedDecl) AllNames() []string {
	if len(d.Names) > 0 {
		return d.Names
	}
	if d.Name != "" {
		return []string{d.Name}
	}
	return nil
}

// FlowDecl represents `flow cart = store.Cart` or `derived flow count = store.CartCount`.
type FlowDecl struct {
	Name    string
	Expr    string
	Derived bool
	Line    int
}

// JSCall represents `@js(...)` or `@js[ReturnType](...)`.
type JSCall struct {
	ID           int
	ReturnType   string   // Optional generic return type, e.g. "string" in @js[string](...)
	Code         string   // Raw JS expression inside @js(...)
	InjectedVars []string // Go expressions referenced via $var (e.g. "current", "err.Error()")
	HasReturn    bool     // True if assigned (e.g. `x := @js(...)`) or explicitly typed
	InlineClient bool     // True if used directly in a JSX event attribute (zero server round-trip)
	Line         int
}

// ReturnSite locates a JSX return in its enclosing Go body.
type ReturnSite struct {
	Start, End int // Byte offsets, end exclusive.
	Depth      int // Number of enclosing Go blocks.
}

// EarlyReturn represents an inline `return <tag>...</tag>` inside Go control flow.
type EarlyReturn struct {
	Return ReturnSite
	ID     int
	View   Node
	Line   int
}

// Node is a node in the HTML/JSX view tree.
type Node interface {
	nodeKind() string
}

// ElementNode represents `<Tag attr=...>children</Tag>` or `<Tag ... />`.
type ElementNode struct {
	Tag         string
	IsComponent bool // True if Tag starts with an uppercase letter (e.g. Card, Button)
	SelfClosing bool
	Attrs       []Attr
	Children    []Node
	Line        int
	EndLine     int

	Start, End int   // Source byte offsets, end exclusive.
	OpenClose  int   // Offset of > or /> in the opening tag.
	Close      int   // Offset of </ in a paired element.
	Comments   []int // Child HTML and JSX comment offsets.
}

func (*ElementNode) nodeKind() string { return "element" }

// Attr represents an HTML/JSX attribute on an ElementNode.
type Attr struct {
	Name   string
	Kind   AttrKind
	Value  string  // Raw string value or Go expression
	JSCall *JSCall // Non-nil when Kind == AttrJS
	Line   int

	Start, End int
}

type AttrKind int

const (
	AttrBool   AttrKind = iota // e.g. disabled
	AttrString                 // e.g. class="error"
	AttrExpr                   // e.g. onSubmit={onCreate}, bind={input}
	AttrJS                     // e.g. onClick={@js(window.scrollTo(0, 0))}
)

// TextNode represents literal text inside an element.
type TextNode struct {
	Text string
	Line int
}

func (*TextNode) nodeKind() string { return "text" }

// ExprNode represents an interpolated Go expression `{item.Title}` inside an element.
type ExprNode struct {
	Expr string
	Line int

	Start int
}

func (*ExprNode) nodeKind() string { return "expr" }

// GoBlockNode represents `@go(...)` inside HTML/JSX, allowing arbitrary native Go code
// (for, if/else, switch, local vars) interleaved with HTML/JSX elements.
type GoBlockNode struct {
	Segments []GoSegment
	Line     int

	Start, End             int // From @go up to and including its closing parenthesis.
	BracedStart, BracedEnd int // Optional surrounding { and } offsets.
}

func (*GoBlockNode) nodeKind() string { return "goblock" }

// GoSegment is either a chunk of raw Go code or an embedded HTML/JSX ElementNode inside `@go(...)`.
type GoSegment struct {
	Code    string       // Non-empty when this segment is raw Go code
	Element *ElementNode // Non-nil when this segment is an embedded HTML/JSX element
}
