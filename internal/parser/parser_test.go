package parser

import (
	"reflect"
	"strings"
	"testing"
)

const taskBoardSource = `mod tasks

from "ui" use { Card, Button, Badge }
from "ui/forms" use Input as TextInput
from "services" use db

import (
    "strings"
)

export component TaskBoard(projectID int) {
    // 1. Chargement serveur & early return idiomatique Go
    tasks, err := db.GetTasks(projectID)
    if err != nil {
        return <p class="error">Impossible de charger les tâches</p>
    }

    // 2. État réactif géré en Go
    state items = tasks
    state input = ""

    // 3. Handlers en Go pur + switch ponctuel @js(...)
    onCreate := func() {
        title := strings.TrimSpace(input)
        if title == "" {
            @js(window.alert("Le titre ne peut pas être vide"))
            return
        }

        created, err := db.CreateTask(projectID, title)
        if err != nil {
            @js(console.error("Erreur:", $err.Error()))
            return
        }

        items = append(items, created)
        input = ""
    }

    onRename := func(id int, current string) {
        newTitle := @js[string](window.prompt("Nouveau titre :", $current))
        if newTitle != "" {
            db.RenameTask(id, newTitle)
            @js(navigator.clipboard.writeText($newTitle))
        }
    }

    // 4. Vue HTML (return obligatoire)
    return (
        <Card title="Tâches du projet">
            <form onSubmit={onCreate}>
                <input bind={input} placeholder="Nouvelle tâche..." />
                <Button type="submit">Ajouter</Button>
            </form>

            <ul>
                @go(
                    for _, item := range items {
                        <li class={item.Done ? "done" : ""}>
                            <span>{item.Title}</span>
                            <Badge label={item.Status} />
                            <button onClick={() => onRename(item.ID, item.Title)}>
                                Renommer
                            </button>
                        </li>
                    }
                )
            </ul>

            <button onClick={@js(window.scrollTo(0, 0))}>
                Haut de page
            </button>
        </Card>
    )
}
`

func TestParseTaskBoard(t *testing.T) {
	file, err := Parse(taskBoardSource)
	if err != nil {
		t.Fatalf("Parse(TaskBoard) failed: %v", err)
	}

	if file.Module != "tasks" {
		t.Fatalf("Module = %q, want %q", file.Module, "tasks")
	}

	if len(file.GoxImports) != 3 {
		t.Fatalf("GoxImports len = %d, want 3", len(file.GoxImports))
	}
	if file.GoxImports[1].Items[0].Name != "Input" || file.GoxImports[1].Items[0].Alias != "TextInput" {
		t.Errorf("unexpected aliased import: %+v", file.GoxImports[1])
	}

	if len(file.GoImports) != 1 || file.GoImports[0].Path != "strings" {
		t.Fatalf("GoImports = %+v, want [strings]", file.GoImports)
	}

	if len(file.Components) != 1 {
		t.Fatalf("Components len = %d, want 1", len(file.Components))
	}

	comp := file.Components[0]
	if !comp.Exported || comp.Name != "TaskBoard" {
		t.Errorf("unexpected component header: exported=%v name=%q", comp.Exported, comp.Name)
	}
	if len(comp.Params) != 1 || comp.Params[0].Name != "projectID" || comp.Params[0].Type != "int" {
		t.Errorf("unexpected params: %+v", comp.Params)
	}

	if len(comp.States) != 2 {
		t.Fatalf("States len = %d, want 2", len(comp.States))
	}
	if comp.States[0].Name != "items" || comp.States[0].Init != "tasks" {
		t.Errorf("unexpected state[0]: %+v", comp.States[0])
	}
	if comp.States[1].Name != "input" || comp.States[1].Init != `""` {
		t.Errorf("unexpected state[1]: %+v", comp.States[1])
	}

	if len(comp.EarlyReturns) != 1 {
		t.Fatalf("EarlyReturns len = %d, want 1", len(comp.EarlyReturns))
	}
	earlyEl, ok := comp.EarlyReturns[0].View.(*ElementNode)
	if !ok || earlyEl.Tag != "p" {
		t.Errorf("unexpected early return node: %#v", comp.EarlyReturns[0].View)
	}

	// 4 @js calls in Go handlers + 1 inline @js in JSX button onClick
	if len(comp.JSCalls) != 5 {
		t.Fatalf("JSCalls len = %d, want 5; got %+v", len(comp.JSCalls), comp.JSCalls)
	}
	if !reflect.DeepEqual(comp.JSCalls[1].InjectedVars, []string{"err.Error()"}) {
		t.Errorf("JSCalls[1].InjectedVars = %v, want [err.Error()]", comp.JSCalls[1].InjectedVars)
	}
	if !comp.JSCalls[2].HasReturn || comp.JSCalls[2].ReturnType != "string" {
		t.Errorf("JSCalls[2] expected HasReturn=true ReturnType=string, got %+v", comp.JSCalls[2])
	}
	if !reflect.DeepEqual(comp.JSCalls[2].InjectedVars, []string{"current"}) {
		t.Errorf("JSCalls[2].InjectedVars = %v, want [current]", comp.JSCalls[2].InjectedVars)
	}
	if !comp.JSCalls[4].InlineClient {
		t.Errorf("JSCalls[4] expected InlineClient=true, got %+v", comp.JSCalls[4])
	}

	// Verify root View AST
	root, ok := comp.View.(*ElementNode)
	if !ok || root.Tag != "Card" || !root.IsComponent {
		t.Fatalf("expected root <Card> component element, got %#v", comp.View)
	}
	if len(root.Children) != 3 {
		t.Fatalf("Card children len = %d, want 3 (form, ul, button)", len(root.Children))
	}

	ul, ok := root.Children[1].(*ElementNode)
	if !ok || ul.Tag != "ul" {
		t.Fatalf("expected <ul>, got %#v", root.Children[1])
	}
	if len(ul.Children) != 1 {
		t.Fatalf("<ul> children len = %d, want 1 (GoBlockNode)", len(ul.Children))
	}
	goBlock, ok := ul.Children[0].(*GoBlockNode)
	if !ok {
		t.Fatalf("expected GoBlockNode, got %#v", ul.Children[0])
	}
	hasLi := false
	for _, seg := range goBlock.Segments {
		if seg.Element != nil && seg.Element.Tag == "li" {
			hasLi = true
		}
	}
	if !hasLi {
		t.Fatalf("expected <li> element inside @go(...) block, got %+v", goBlock.Segments)
	}
}

func TestPreserveInlineSpacesAroundExpressions(t *testing.T) {
	src := `mod demo
export component Counter(a int, b int) {
    return (
        <span>{a} / {b} terminées</span>
    )
}
`
	f, err := Parse(src)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	span := f.Components[0].View.(*ElementNode)
	if len(span.Children) != 4 {
		t.Fatalf("expected 4 children ({a}, ' / ', {b}, ' terminées'), got %d: %#v", len(span.Children), span.Children)
	}
	t1, ok1 := span.Children[1].(*TextNode)
	t2, ok2 := span.Children[3].(*TextNode)
	if !ok1 || t1.Text != " / " {
		t.Errorf("child[1] = %#v, want TextNode(' / ')", span.Children[1])
	}
	if !ok2 || t2.Text != " terminées" {
		t.Errorf("child[3] = %#v, want TextNode(' terminées')", span.Children[3])
	}
}

func TestParseTopLevelGoDeclsAndOrdering(t *testing.T) {
	src := `mod app

import (
	"fmt"
	"govex/styles"
)

const defaultLabel = "Task"

type (
	Status string
	Item struct {
		ID    int
		Title string
	}
)

type Renderer interface {
	RenderLabel() string
}

var cardStyle = styles.Style{
	Padding: styles.Px(12),
	Hover:   &styles.Style{Bg: styles.Colors.Gray100},
}

func (i Item) Label() string {
	return fmt.Sprintf("#%d %s", i.ID, i.Title)
}

func formatSum(a int) int {
	return (a + 1)
}

export component App() {
	return <div style={cardStyle}>{formatSum(1)}</div>
}
`
	f, err := Parse(src)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if len(f.GoDecls) != 6 {
		t.Fatalf("expected 6 GoDecls, got %d: %#v", len(f.GoDecls), f.GoDecls)
	}

	// Reject import placed after top-level Go declarations
	badOrder := `mod app
type Item struct { ID int }
import "fmt"
export component App() { return <div /> }
`
	if _, err := Parse(badOrder); err == nil {
		t.Fatalf("expected ordering error when import appears after top-level type")
	}
}

func TestParseDerivedDecl(t *testing.T) {
	src := `mod app

export component App() {
	state selected = 0
	projects := []string{"A", "B"}
	derived current = projects[selected]
	derived label string = current
	derived := 1
	_ = derived
	return <div>{label}</div>
}
`
	f, err := Parse(src)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if len(f.Components) != 1 {
		t.Fatalf("Components len = %d, want 1", len(f.Components))
	}
	comp := f.Components[0]
	if len(comp.Derived) != 2 {
		t.Fatalf("Derived len = %d, want 2; got %+v", len(comp.Derived), comp.Derived)
	}
	if comp.Derived[0].Name != "current" || comp.Derived[0].Type != "" || comp.Derived[0].Expr != "projects[selected]" || comp.Derived[0].Line != 6 {
		t.Errorf("unexpected Derived[0]: %+v", comp.Derived[0])
	}
	if comp.Derived[1].Name != "label" || comp.Derived[1].Type != "string" || comp.Derived[1].Expr != "current" || comp.Derived[1].Line != 7 {
		t.Errorf("unexpected Derived[1]: %+v", comp.Derived[1])
	}
	if comp.GoLogicLine != 5 {
		t.Errorf("GoLogicLine = %d, want 5", comp.GoLogicLine)
	}
	if !strings.Contains(comp.GoLogic, "derived := 1") {
		t.Errorf("expected plain Go `derived := 1` preserved in GoLogic, got:\n%s", comp.GoLogic)
	}
}

func TestParseAppAndRoutesBlocks(t *testing.T) {
	src := `mod __app__

from "pages" use { Home, Detail, NotFound }
from "layouts" use { Main }

app {
	lang          = "en"
	title         = "Studio"
	titleTemplate = "%s | Studio"
	src           = "./core"
	static        = "./public"
	transitions   = "fade"

	head (
		<link rel="icon" href="/favicon.svg" />
		<meta name="description" content="Demo" />
	)
}

routes {
	layout Main

	"/" -> Home
	"/projects" {
		guard auth.RequireAdmin
		"/{id}" -> Detail
	}
	"/old" => "/"
	_ -> NotFound
}

export routes SubRoutes {
	"/" -> Home
}
`
	f, err := Parse(src)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if f.App == nil {
		t.Fatalf("expected App config block to be parsed")
	}
	if f.App.Lang != "en" || f.App.Title != "Studio" || f.App.TitleTemplate != "%s | Studio" || f.App.Src != "./core" || f.App.Static != "./public" || f.App.Transitions != "fade" {
		t.Errorf("unexpected App config: %+v", f.App)
	}
	if len(f.App.Head) != 2 || f.App.Head[0].Tag != "link" || f.App.Head[1].Tag != "meta" {
		t.Errorf("unexpected App.Head: %+v", f.App.Head)
	}
	if len(f.Routes) != 2 {
		t.Fatalf("expected 2 RouteBlocks, got %d", len(f.Routes))
	}
	root := f.Routes[0]
	if root.Exported || len(root.Layouts) != 1 || root.Layouts[0] != "Main" || len(root.Entries) != 4 {
		t.Fatalf("unexpected root RouteBlock: %+v", root)
	}
	if root.Entries[1].Kind != RouteGroup || len(root.Entries[1].Guards) != 1 || len(root.Entries[1].Children) != 1 {
		t.Fatalf("unexpected group entry: %+v", root.Entries[1])
	}
	if root.Entries[2].Kind != RouteRedirect || root.Entries[2].Target != "/" {
		t.Fatalf("unexpected redirect entry: %+v", root.Entries[2])
	}
	if root.Entries[3].Kind != RouteFallback || root.Entries[3].Target != "NotFound" {
		t.Fatalf("unexpected fallback entry: %+v", root.Entries[3])
	}
	sub := f.Routes[1]
	if !sub.Exported || sub.Name != "SubRoutes" {
		t.Fatalf("unexpected exported SubRoutes: %+v", sub)
	}
}

func TestParseScopedLayoutAndGuardBlocks(t *testing.T) {
	src := `mod __app__

routes {
	"/" -> Home
	layout Main {
		"/docs" -> Docs
		guard auth.Require {
			layout AdminShell {
				"/admin" -> Admin
			}
		}
		_ -> NotFound
	}
}
`
	f, err := Parse(src)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if len(f.Routes) != 1 {
		t.Fatalf("expected 1 RouteBlock, got %d", len(f.Routes))
	}
	rb := f.Routes[0]
	if len(rb.Layouts) != 0 || len(rb.Guards) != 0 || len(rb.Entries) != 2 {
		t.Fatalf("unexpected top-level RouteBlock: %+v", rb)
	}
	mainGroup := rb.Entries[1]
	if mainGroup.Kind != RouteGroup || mainGroup.Pattern != "" || len(mainGroup.Layouts) != 1 || mainGroup.Layouts[0] != "Main" {
		t.Fatalf("unexpected scoped layout group: %+v", mainGroup)
	}
	if len(mainGroup.Children) != 3 {
		t.Fatalf("expected 3 children inside layout Main { ... }, got %d", len(mainGroup.Children))
	}
	guardGroup := mainGroup.Children[1]
	if guardGroup.Kind != RouteGroup || len(guardGroup.Guards) != 1 || guardGroup.Guards[0] != "auth.Require" {
		t.Fatalf("unexpected scoped guard group: %+v", guardGroup)
	}
	innerLayout := guardGroup.Children[0]
	if innerLayout.Kind != RouteGroup || len(innerLayout.Layouts) != 1 || innerLayout.Layouts[0] != "AdminShell" {
		t.Fatalf("unexpected nested scoped layout group: %+v", innerLayout)
	}
}

func TestParseFlowAndDerivedFlowDecls(t *testing.T) {
	src := `mod ui

import (
	"govex/flow"
	"demo/store"
)

export component CartBadge() {
	flow cart = store.Cart
	derived flow count = store.CartCount
	localFlow := 1
	flow.Batch(nil, func() {})
	_ = localFlow

	return <span>{count}</span>
}
`
	f, err := Parse(src)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if len(f.Components) != 1 {
		t.Fatalf("expected 1 component, got %d", len(f.Components))
	}
	comp := f.Components[0]
	if len(comp.Flows) != 2 {
		t.Fatalf("expected 2 FlowDecls, got %d: %+v", len(comp.Flows), comp.Flows)
	}
	if comp.Flows[0].Name != "cart" || comp.Flows[0].Expr != "store.Cart" || comp.Flows[0].Derived || comp.Flows[0].Line != 9 {
		t.Errorf("unexpected Flows[0]: %+v", comp.Flows[0])
	}
	if comp.Flows[1].Name != "count" || comp.Flows[1].Expr != "store.CartCount" || !comp.Flows[1].Derived || comp.Flows[1].Line != 10 {
		t.Errorf("unexpected Flows[1]: %+v", comp.Flows[1])
	}
	if !strings.Contains(comp.GoLogic, "localFlow := 1") || !strings.Contains(comp.GoLogic, "flow.Batch(nil, func() {})") {
		t.Errorf("expected plain Go statements with 'flow' preserved in GoLogic:\n%s", comp.GoLogic)
	}
}

func TestParseServerFunc(t *testing.T) {
	src := `mod notes

server func SaveNote(title string, count int) (string, error) {
	return title, nil
}

export component App() {
	return <p>hi</p>
}
`
	f, err := Parse(src)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if len(f.ServerFuncs) != 1 {
		t.Fatalf("expected 1 ServerFunc, got %d", len(f.ServerFuncs))
	}
	if !strings.HasPrefix(f.ServerFuncs[0].Code, "func SaveNote(") {
		t.Fatalf("unexpected ServerFunc code: %q", f.ServerFuncs[0].Code)
	}

	if _, err := Parse("mod app\nserver component Bad() { return <p>x</p> }\n"); err == nil {
		t.Fatal("expected error for 'server component'")
	}
}

func TestParseFromReExports(t *testing.T) {
	src := `mod vex_toast

from "components" use { InternalWrapper }
from "components" export { Toast, ToastGroup }
from "components" export { Toast as AlertToast }
from "components" export *
from "styles" export "toast.css"
from "styles" export { "a.css", "b.css", }
from "components" /* c1 */ export /* c2 */ { /* c3 */ Badge, }

export component Banner() {
	return <div />
}

export routes Main {
	"/" -> Banner
}
`
	f, err := Parse(src)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}

	want := []GoxImport{
		{
			From:    "components",
			IsNamed: true,
			Items:   []ImportItem{{Name: "InternalWrapper"}},
			Line:    3,
			Start:   38,
			End:     55,
		},
		{
			From:     "components",
			IsExport: true,
			IsNamed:  true,
			Items:    []ImportItem{{Name: "Toast"}, {Name: "ToastGroup"}},
			Line:     4,
			Start:    83,
			End:      102,
		},
		{
			From:     "components",
			IsExport: true,
			IsNamed:  true,
			Items:    []ImportItem{{Name: "Toast", Alias: "AlertToast"}},
			Line:     5,
			Start:    130,
			End:      151,
		},
		{
			From:       "components",
			IsExport:   true,
			IsWildcard: true,
			Line:       6,
		},
		{
			From:     "styles",
			IsExport: true,
			IsCSS:    true,
			Files:    []string{"toast.css"},
			Line:     7,
		},
		{
			From:     "styles",
			IsExport: true,
			IsNamed:  true,
			IsCSS:    true,
			Files:    []string{"a.css", "b.css"},
			Line:     8,
			Start:    235,
			End:      254,
		},
		{
			From:     "components",
			IsExport: true,
			IsNamed:  true,
			Items:    []ImportItem{{Name: "Badge"}},
			Line:     9,
			Start:    300,
			End:      317,
		},
	}

	if !reflect.DeepEqual(f.GoxImports, want) {
		t.Fatalf("GoxImports mismatch:\ngot:  %+v\nwant: %+v", f.GoxImports, want)
	}
	if len(f.Components) != 1 || !f.Components[0].Exported || f.Components[0].Name != "Banner" {
		t.Fatalf("unexpected Components after from-export: %+v", f.Components)
	}
	if len(f.Routes) != 1 || !f.Routes[0].Exported || f.Routes[0].Name != "Main" {
		t.Fatalf("unexpected Routes after from-export: %+v", f.Routes)
	}

	eofFile, err := Parse("mod vex_toast\nfrom \"components\" export *")
	if err != nil {
		t.Fatalf("Parse wildcard at EOF failed: %v", err)
	}
	wantEOF := []GoxImport{{
		From:       "components",
		IsExport:   true,
		IsWildcard: true,
		Line:       2,
	}}
	if !reflect.DeepEqual(eofFile.GoxImports, wantEOF) {
		t.Fatalf("EOF wildcard mismatch:\ngot:  %+v\nwant: %+v", eofFile.GoxImports, wantEOF)
	}
}

func TestParseFromReExportsErrors(t *testing.T) {
	cases := []struct {
		name    string
		src     string
		wantErr string
	}{
		{
			name:    "wildcard_with_use",
			src:     "mod app\nfrom \"components\" use *\n",
			wantErr: "wildcard '*' is only supported with 'export'",
		},
		{
			name:    "invalid_keyword",
			src:     "mod app\nfrom \"components\" share { Toast }\n",
			wantErr: "expected 'use' or 'export' in from-import",
		},
		{
			name:    "eof_after_path",
			src:     "mod app\nfrom \"components\"",
			wantErr: "expected 'use' or 'export' in from-import",
		},
		{
			name:    "star_without_keyword",
			src:     "mod app\nfrom \"components\" *\n",
			wantErr: "expected 'use' or 'export' in from-import",
		},
		{
			name:    "wildcard_in_braces",
			src:     "mod app\nfrom \"components\" export { * }\n",
			wantErr: "expected imported symbol name",
		},
		{
			name:    "wildcard_with_alias",
			src:     "mod app\nfrom \"components\" export * as All\n",
			wantErr: "wildcard export '*' cannot have an 'as' alias",
		},
		{
			name:    "bare_ident_with_export",
			src:     "mod app\nfrom \"components\" export Toast\n",
			wantErr: "expected '*', '{', or quoted CSS path after 'export'",
		},
		{
			name:    "missing_target_before_export_component",
			src:     "mod app\nfrom \"components\" export\nexport component App() { return <div /> }\n",
			wantErr: "expected '*', '{', or quoted CSS path after 'export'",
		},
		{
			name:    "eof_after_export",
			src:     "mod app\nfrom \"components\" export",
			wantErr: "expected '*', '{', or quoted CSS path after 'export'",
		},
		{
			name:    "invalid_token_after_export",
			src:     "mod app\nfrom \"components\" export 123\n",
			wantErr: "expected '*', '{', or quoted CSS path after 'export'",
		},
		{
			name:    "empty_export_braces",
			src:     "mod app\nfrom \"components\" export {}\n",
			wantErr: "expected at least one symbol or CSS file in export list",
		},
		{
			name:    "empty_export_braces_with_comment",
			src:     "mod app\nfrom \"components\" export { /* empty */ }\n",
			wantErr: "expected at least one symbol or CSS file in export list",
		},
		{
			name:    "unterminated_export_braces",
			src:     "mod app\nfrom \"components\" export { Toast\n",
			wantErr: "expected ',' or '}' in import list",
		},
		{
			name:    "export_after_decl",
			src:     "mod app\nexport component App() { return <div /> }\nfrom \"components\" export *\n",
			wantErr: "must appear before top-level",
		},
		{
			name:    "reversed_export_from",
			src:     "mod app\nexport from \"components\" { Toast }\n",
			wantErr: "expected 'component' or 'routes' after 'export'",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse(tc.src)
			if err == nil {
				t.Fatalf("expected parse error %q for %s, got nil", tc.wantErr, tc.name)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("unexpected error for %s: got %q, want substring %q", tc.name, err.Error(), tc.wantErr)
			}
		})
	}
}

func TestParseComponentDefaultParams(t *testing.T) {
	src := `mod icons

export component Check(size int = 24, color string = "currentColor", strokeWidth int = 2, title string = "a = b") {
	return <svg width={size}>{title}</svg>
}
`
	f, err := Parse(src)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if len(f.Components) != 1 {
		t.Fatalf("expected 1 component, got %d", len(f.Components))
	}
	want := []Param{
		{Name: "size", Type: "int", Default: "24"},
		{Name: "color", Type: "string", Default: `"currentColor"`},
		{Name: "strokeWidth", Type: "int", Default: "2"},
		{Name: "title", Type: "string", Default: `"a = b"`},
	}
	if !reflect.DeepEqual(f.Components[0].Params, want) {
		t.Fatalf("params mismatch:\ngot:  %+v\nwant: %+v", f.Components[0].Params, want)
	}

	if _, err := Parse(`mod bad
export component Bad(size int =) { return <div /> }
`); err == nil {
		t.Fatal("expected parse error for missing default expression after '='")
	}
}

func TestParseComponentParamTypes(t *testing.T) {
	const prefix = "mod app\nexport component Item("
	const suffix = ") { return <div /> }\n"

	for _, tt := range []struct {
		name   string
		params string
	}{
		{"trailing name without a type", "a int = 1, b"},
		{"block comment after untyped name", "a int, b /* note */"},
		{"line comment after untyped name", "a int, b // note\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse(prefix + tt.params + suffix)
			if err == nil || !strings.Contains(err.Error(), `expected type for component parameter "b"`) {
				t.Fatalf("Parse error = %v, want missing type for b", err)
			}
		})
	}

	t.Run("grouped types and default with comments in the signature", func(t *testing.T) {
		file, err := Parse(prefix + `a /* = , ) */, b int, label string = "/* // */"` + suffix)
		if err != nil {
			t.Fatal(err)
		}
		want := []Param{{Name: "a", Type: "int"}, {Name: "b", Type: "int"}, {Name: "label", Type: "string", Default: `"/* // */"`}}
		if got := file.Components[0].Params; !reflect.DeepEqual(got, want) {
			t.Fatalf("params = %+v, want %+v", got, want)
		}
	})
}

func TestParseMultiValueDerived(t *testing.T) {
	src := `mod app

func pair() (string, bool) { return "ok", true }

export component App() {
	derived val, ok = pair()
	return <div>{val}</div>
}
`
	f, err := Parse(src)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if len(f.Components) != 1 || len(f.Components[0].Derived) != 1 {
		t.Fatalf("expected 1 derived decl, got %+v", f.Components)
	}
	d := f.Components[0].Derived[0]
	if d.Name != "val" || !reflect.DeepEqual(d.Names, []string{"val", "ok"}) || d.Expr != "pair()" {
		t.Fatalf("unexpected DerivedDecl: %+v", d)
	}
}

func TestParseAppHeadRawStyleAndScript(t *testing.T) {
	src := `mod __app__

app {
	head(
		<style>body > div { margin: 0; font-family: "Inter"; }</style>
		<script>if (1 < 2) { console.log("ok"); }</script>
	)
}
`
	f, err := Parse(src)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if f.App == nil || len(f.App.Head) != 2 {
		t.Fatalf("expected 2 head elements, got %+v", f.App)
	}
	styleText, ok := f.App.Head[0].Children[0].(*TextNode)
	if !ok || styleText.Text != `body > div { margin: 0; font-family: "Inter"; }` {
		t.Fatalf("unexpected style text node: %+v", f.App.Head[0].Children)
	}
	scriptText, ok := f.App.Head[1].Children[0].(*TextNode)
	if !ok || scriptText.Text != `if (1 < 2) { console.log("ok"); }` {
		t.Fatalf("unexpected script text node: %+v", f.App.Head[1].Children)
	}
}
