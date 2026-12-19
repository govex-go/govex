package clientjs

// The translator turns the Go that Vex generates for a component into JavaScript that
// returns the same HTML, so the component can run in the browser.
//
// It works on whole components and fails closed: anything whose JavaScript could
// behave differently from the Go is refused with a reason, and the component stays on
// the server. Checks that depend on values, such as a number JavaScript cannot hold
// exactly, happen in runtime.js, which throws instead of returning a wrong answer.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/types"
	"slices"
	"strings"
)

// Component is the outcome for one component constructor.
type Component struct {
	Name string // Constructor name, such as NewCounter
	JS   string // JavaScript function of the same name, empty when Reasons is not

	// Styles are Go expressions, such as theme.Card, that the JavaScript reads from
	// its styles argument by index. Their value does not depend on component state.
	Styles []string
	// Imports are the packages Styles need, by the name the expressions use.
	Imports map[string]string

	Type  string // Name of the Go type, such as CounterComponent
	Props int    // Number of parameters besides ctx
	// PlainProps is true when every parameter is a bool, a whole number, a float64 or a
	// string, so the server can send their values and the browser can start the component.
	PlainProps bool

	// Children lists child component keys ("importpath.Comp", see Key) invoked via RenderChild.
	Children []string

	// Reasons say why the component has to stay on the server, in source order.
	Reasons []string
}

type serverFuncInfo struct {
	rpcName   string
	returns   int
	returnsGo bool // true when return signature is (T, error)
}

const maxSafeInt = 1<<53 - 1

type translator struct {
	info *types.Info
	pkg  *types.Package

	out     bytes.Buffer
	literal strings.Builder // HTML waiting to be written as one string
	names   map[types.Object]string
	taken   map[string]bool
	labels  []string // Target of an unlabelled break: "" is the innermost loop
	temps   int

	styles  []string
	imports map[string]string
	local   map[types.Object]string // Go text of local styles that never change
	del     ast.Expr                // The slices.Delete call whose result replaces its argument
	reasons []string

	serverFuncs   map[types.Object]serverFuncInfo
	children      []string
	asyncHandlers map[*ast.FuncLit]bool
	inHandler     *ast.FuncLit

	styleWrites bool // Some local style is changed after it was made

	written map[string]bool                 // Slice types written in place anywhere in the component
	assigns map[types.Object]*ast.FuncLit   // Local closures by variable
	ranged  []types.Object                  // Slice variables of the enclosing range loops
	exits   map[*ast.AssignStmt]bool        // Assignments directly followed by break or return
	owner   map[types.Object]*ast.FuncLit   // Innermost function that declares a variable
	shared  map[types.Object]bool           // Variables also used by a function nested in their owner
	writers map[*ast.FuncLit][]types.Object // Variables a closure assigns, directly or through calls
}

// Translate translates every component constructor in files.
func Translate(files []*ast.File, pkg *types.Package, info *types.Info) []Component {
	sfs := collectServerFuncs(files, info)
	var out []Component
	for _, f := range files {
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || !isConstructor(fn) {
				continue
			}
			t := &translator{
				info:          info,
				pkg:           pkg,
				names:         map[types.Object]string{},
				taken:         map[string]bool{},
				imports:       map[string]string{},
				local:         map[types.Object]string{},
				serverFuncs:   sfs,
				asyncHandlers: map[*ast.FuncLit]bool{},
			}
			out = append(out, t.component(fn))
		}
	}
	return out
}

func collectServerFuncs(files []*ast.File, info *types.Info) map[types.Object]serverFuncInfo {
	out := map[types.Object]serverFuncInfo{}
	for _, f := range files {
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Doc == nil {
				continue
			}
			for _, comment := range fn.Doc.List {
				if rpcName, found := strings.CutPrefix(strings.TrimSpace(comment.Text), "//gox:serverfunc "); found {
					obj := info.Defs[fn.Name]
					if obj == nil {
						continue
					}
					nRes := 0
					if fn.Type.Results != nil {
						nRes = fn.Type.Results.NumFields()
					}
					out[obj] = serverFuncInfo{
						rpcName:   strings.TrimSpace(rpcName),
						returns:   nRes,
						returnsGo: nRes == 2,
					}
				}
			}
		}
	}
	return out
}

func isConstructor(fn *ast.FuncDecl) bool {
	if fn.Recv != nil || fn.Body == nil || fn.Type.Results == nil || len(fn.Type.Results.List) != 1 {
		return false
	}
	star, ok := fn.Type.Results.List[0].Type.(*ast.StarExpr)
	if !ok {
		return false
	}
	id, ok := star.X.(*ast.Ident)
	return ok && strings.HasSuffix(id.Name, "Component") && strings.HasPrefix(strings.ToLower(fn.Name.Name), "new")
}

func (t *translator) component(fn *ast.FuncDecl) Component {
	t.analyse(fn)
	params := []string{"$rt", "$styles", "ctx"}
	plain := true
	for i, f := range fn.Type.Params.List {
		if i == 0 {
			continue // ctx
		}
		if !plainParam(t.typeOf(f.Type)) {
			plain = false
		}
		for _, n := range f.Names {
			t.usable(n)
			params = append(params, t.declare(n))
		}
	}
	for _, s := range fn.Body.List {
		if i, ok := s.(*ast.IfStmt); ok && i.Init == nil && types.ExprString(i.Cond) == "ctx == nil" {
			continue
		}
		t.stmt(s, nil)
	}
	t.flush()

	c := Component{Name: fn.Name.Name, Type: fn.Type.Results.List[0].Type.(*ast.StarExpr).X.(*ast.Ident).Name, Props: len(params) - 3, Children: t.children, Styles: t.styles, Imports: t.imports, Reasons: t.reasons, PlainProps: plain}
	if len(c.Reasons) == 0 {
		c.JS = fmt.Sprintf("function %s(%s) {\nconst $comp = {};\n%s}\n", c.Name, strings.Join(params, ", "), t.out.String())
	}
	return c
}

// refuse records why the component cannot run in the browser.
func (t *translator) refuse(format string, args ...any) string {
	reason := fmt.Sprintf(format, args...)
	if !slices.Contains(t.reasons, reason) {
		t.reasons = append(t.reasons, reason)
	}
	return "undefined"
}

func (t *translator) emit(format string, args ...any) {
	t.flush()
	fmt.Fprintf(&t.out, format, args...)
}

// html adds fixed HTML to the output. Neighbouring pieces become one string.
func (t *translator) html(s string) { t.literal.WriteString(s) }

func (t *translator) flush() {
	if t.literal.Len() > 0 {
		fmt.Fprintf(&t.out, "w.s += %s;\n", quote(t.literal.String()))
		t.literal.Reset()
	}
}

func quote(s string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.TrimSpace(b.String())
}

// ---- Names ----

// Reserve JavaScript keywords, component parameters and globals called by
// the generated code, so Go locals cannot shadow them.
var reserved = map[string]bool{
	"arguments": true, "await": true, "catch": true, "class": true, "debugger": true, "delete": true, "do": true,
	"enum": true, "eval": true, "export": true, "extends": true, "finally": true, "function": true, "implements": true,
	"in": true, "instanceof": true, "let": true, "new": true, "null": true, "private": true, "protected": true,
	"public": true, "static": true, "super": true, "this": true, "throw": true, "try": true, "typeof": true,
	"undefined": true, "void": true, "while": true, "with": true, "yield": true, "NaN": true, "Infinity": true,
	"true": true, "false": true, "ctx": true, "w": true,
	"String": true, "Math": true, "JSON": true,
}

// declare gives a Go variable its own JavaScript name. Go allows `x := x`, where the
// new variable is filled from the old one; in JavaScript both names would be the new
// one, so variables never share a name.
func (t *translator) declare(id *ast.Ident) string {
	if id.Name == "_" {
		t.temps++
		return fmt.Sprintf("$%d", t.temps)
	}
	obj := t.info.Defs[id]
	if obj == nil {
		return t.name(id)
	}
	name := id.Name
	for n := 2; t.taken[name] || reserved[name]; n++ {
		name = fmt.Sprintf("%s$%d", id.Name, n)
	}
	t.taken[name] = true
	t.names[obj] = name
	return name
}

func (t *translator) name(id *ast.Ident) string {
	if n, ok := t.names[t.object(id)]; ok {
		return n
	}
	return t.refuse("uses the package variable %s", id.Name)
}

func (t *translator) object(id *ast.Ident) types.Object {
	if o := t.info.Defs[id]; o != nil {
		return o
	}
	return t.info.Uses[id]
}

func (t *translator) temp() string {
	t.temps++
	return fmt.Sprintf("$%d", t.temps)
}

// ---- Types ----

func (t *translator) typeOf(e ast.Expr) types.Type {
	if x := t.info.TypeOf(e); x != nil {
		return x
	}
	return types.Typ[types.Invalid]
}

func basic(x types.Type) *types.Basic {
	b, _ := x.Underlying().(*types.Basic)
	return b
}

func isString(x types.Type) bool { b := basic(x); return b != nil && b.Info()&types.IsString != 0 }
func isInt(x types.Type) bool    { b := basic(x); return b != nil && b.Info()&types.IsInteger != 0 }
func isFloat(x types.Type) bool  { b := basic(x); return b != nil && b.Info()&types.IsFloat != 0 }
func isSlice(x types.Type) bool  { _, ok := x.Underlying().(*types.Slice); return ok }

func typeName(x types.Type) string {
	return types.TypeString(x, func(p *types.Package) string { return p.Name() })
}

// unsupported returns the part of x that has no exact JavaScript counterpart, or nil.
func unsupported(x types.Type) types.Type { return unsupportedIn(x, map[types.Type]bool{}) }

func unsupportedIn(x types.Type, seen map[types.Type]bool) types.Type {
	if seen[x] {
		return nil
	}
	seen[x] = true
	switch u := x.Underlying().(type) {
	case *types.Basic:
		switch u.Kind() {
		case types.Bool, types.Int, types.Int64, types.Float64, types.String, types.UntypedBool, types.UntypedInt,
			types.UntypedFloat, types.UntypedString, types.UntypedNil:
			return nil
		}
	case *types.Slice:
		if i, ok := u.Elem().Underlying().(*types.Interface); ok && i.Empty() {
			return nil // The arguments of an event handler
		}
		return unsupportedIn(u.Elem(), seen)
	case *types.Struct:
		for i := 0; i < u.NumFields(); i++ {
			if u.Field(i).Embedded() {
				return x
			}
			if bad := unsupportedIn(u.Field(i).Type(), seen); bad != nil {
				return bad
			}
		}
		return nil
	case *types.Signature:
		return nil
	case *types.Interface:
		if types.Identical(x, types.Universe.Lookup("error").Type()) {
			return nil // Only comparing with nil is translated
		}
	}
	return x
}

// plainParam reports whether values of x can be sent to the browser as JSON and read
// back as the same value.
func plainParam(x types.Type) bool {
	b, ok := x.Underlying().(*types.Basic)
	if !ok {
		return false
	}
	switch b.Kind() {
	case types.Bool, types.Int, types.Int64, types.Float64, types.String:
		return true
	}
	return false
}

func (t *translator) usable(e ast.Expr) bool {
	if bad := unsupported(t.typeOf(e)); bad != nil {
		t.refuse("uses the type %s", typeName(bad))
		return false
	}
	return true
}

// printable reports whether writing a value of type x prints its plain value. A String
// or Error method would change what Go prints.
func printable(x types.Type) bool {
	if basic(x) == nil || unsupported(x) != nil {
		return false
	}
	if n, ok := types.Unalias(x).(*types.Named); ok {
		for i := 0; i < n.NumMethods(); i++ {
			switch n.Method(i).Name() {
			case "String", "Error", "Format", "GoString":
				return false
			}
		}
	}
	return true
}

func isRuntimeType(x types.Type, name string) bool {
	n, ok := types.Unalias(x).(*types.Named)
	return ok && n.Obj().Name() == name && n.Obj().Pkg() != nil && strings.HasSuffix(n.Obj().Pkg().Path(), "pkg/runtime")
}

func isStyle(x types.Type) bool {
	if p, ok := x.(*types.Pointer); ok {
		x = p.Elem()
	}
	n, ok := types.Unalias(x).(*types.Named)
	return ok && n.Obj().Pkg() != nil && strings.HasSuffix(n.Obj().Pkg().Path(), "pkg/styles")
}
