package clientjs

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/printer"
	"go/token"
	"go/types"
	"strings"

	goxrt "github.com/newoxanamerym/GoVex/pkg/runtime"
)

func (t *translator) constString(e ast.Expr) (string, bool) {
	if v := t.info.Types[e].Value; v != nil && v.Kind() == constant.String {
		return constant.StringVal(v), true
	}
	return "", false
}

func (t *translator) write(x *ast.CallExpr) {
	path, name := t.packageFunc(x.Fun)
	if path == "io" && name == "WriteString" {
		if s, ok := t.constString(x.Args[1]); ok {
			t.html(s)
			return
		}
		v := t.expr(x.Args[1])
		t.emit("w.s += %s;\n", v)
		return
	}
	if sel, ok := x.Fun.(*ast.SelectorExpr); ok {
		if p, isPtr := t.typeOf(sel.X).(*types.Pointer); isPtr && isRuntimeType(p.Elem(), "Context") && (sel.Sel.Name == "RenderChild" || sel.Sel.Name == "RenderChildProps") {
			t.emit("%s;\n", t.emitRenderChild(x))
			return
		}
	}
	if !strings.HasSuffix(path, "pkg/runtime") {
		t.expr(x) // Records why it cannot be translated
		return
	}
	switch name {
	case "WriteEscaped":
		v := x.Args[1]
		typ := t.typeOf(v)
		if isRuntimeType(typ, "HTML") {
			js := t.expr(v)
			t.emit("w.s += %s;\n", js)
			return
		}
		if t.info.Types[v].IsNil() {
			return
		}
		if !printable(typ) {
			t.expr(v)
			t.refuse("prints a %s", typeName(typ))
			return
		}
		js := t.text(v)
		t.emit("w.s += $rt.escape(%s);\n", js)

	case "WriteAttr":
		attr, _ := t.constString(x.Args[1])
		v := x.Args[2]
		if s, ok := t.constString(v); ok {
			var b strings.Builder
			if err := goxrt.WriteAttr(&b, attr, s); err == nil {
				t.html(b.String())
				return
			}
		}
		typ := t.typeOf(v)
		if !printable(typ) {
			t.expr(v)
			t.refuse("prints a %s", typeName(typ))
			return
		}
		js := t.expr(v)
		if b := basic(typ); b.Info()&types.IsBoolean == 0 {
			js = t.text(v)
		}
		t.emit("$rt.attr(w, %s, %s);\n", quote(attr), js)

	case "WriteClassAndStyle":
		class, hasClass := t.constString(x.Args[2])
		style := t.style(x.Args[3])
		if hasClass && style == "null" {
			var b strings.Builder
			_ = goxrt.WriteClassAndStyle(&b, nil, class, nil)
			t.html(b.String())
			return
		}
		js := quote(class)
		if !hasClass {
			switch typ := t.typeOf(x.Args[2]); {
			case t.info.Types[x.Args[2]].IsNil():
				js = `""`
			case !printable(typ):
				t.refuse("prints a %s", typeName(typ))
			default:
				js = t.text(x.Args[2])
			}
		}
		t.emit("$rt.classAndStyle(w, ctx, %s, %s);\n", js, style)

	default:
		t.refuse("calls %s", types.ExprString(x.Fun))
	}
}

// style returns the JavaScript for a style attribute: a style the server has already
// compiled, a choice between two of them, or plain CSS text.
func (t *translator) style(e ast.Expr) string {
	if t.info.Types[e].IsNil() {
		return "null"
	}
	if x := t.typeOf(e); printable(x) {
		return "$rt.css(" + t.text(e) + ")"
	}
	if c, ok := e.(*ast.CallExpr); ok {
		if _, name := t.packageFunc(c.Fun); name == "Ternary" && len(c.Args) == 3 {
			return fmt.Sprintf("(%s ? %s : %s)", t.expr(c.Args[0]), t.style(c.Args[1]), t.style(c.Args[2]))
		}
	}
	if !isStyle(t.typeOf(e)) || !t.fixed(e) {
		return t.refuse("has a style that depends on state")
	}
	src := t.source(e)
	for i, s := range t.styles {
		if s == src {
			return fmt.Sprintf("$styles[%d]", i)
		}
	}
	t.styles = append(t.styles, src)
	return fmt.Sprintf("$styles[%d]", len(t.styles)-1)
}

// fixed reports whether e has the same value for every visitor and every render: it
// names package values and styles with fixed values only, and calls nothing but pkg/styles.
func (t *translator) fixed(e ast.Expr) bool {
	ok := true
	ast.Inspect(e, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CallExpr:
			if path, _ := t.packageFunc(x.Fun); strings.HasSuffix(path, "pkg/styles") {
				break
			}
			if sel, isSel := x.Fun.(*ast.SelectorExpr); !isSel || !isStyle(t.typeOf(sel.X)) {
				ok = false
			}
		case *ast.FuncLit:
			ok = false
		case *ast.Ident:
			if _, known := t.local[t.object(x)]; known {
				break
			}
			if v, isVar := t.info.Uses[x].(*types.Var); isVar && !v.IsField() && v.Parent() != nil && v.Parent() != t.pkg.Scope() && v.Pkg() == t.pkg {
				ok = false
			}
		}
		return ok
	})
	return ok
}

// source returns the Go text of a fixed expression. Local styles are written out in
// place of their names, so that the text makes sense outside the component.
func (t *translator) source(e ast.Expr) string {
	names := map[*ast.Ident]string{}
	ast.Inspect(e, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok {
			if src, ok := t.local[t.object(id)]; ok {
				names[id], id.Name = id.Name, "("+src+")"
			}
			if p, ok := t.info.Uses[id].(*types.PkgName); ok {
				t.imports[p.Name()] = p.Imported().Path()
			}
		}
		return true
	})
	var b strings.Builder // types.ExprString would shorten a literal
	err := printer.Fprint(&b, token.NewFileSet(), e)
	for id, name := range names {
		id.Name = name
	}
	if err != nil {
		return t.refuse("has a style that cannot be printed: %v", err)
	}
	return b.String()
}
