package vex

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/constant"
	"go/parser"
	"go/token"
	"strconv"
	"unicode/utf8"
)

type flowBinding struct {
	flow, field string
	index       string // Map key expression, if present
}

type flowIntent struct {
	binding  flowBinding
	kind, js string
}

func identifier(e ast.Expr) string {
	if id, ok := ast.Unparen(e).(*ast.Ident); ok {
		return id.Name
	}
	return ""
}

// A key is written into the HTML during render. A call such as nextID() must wait for the click.
func keyExpr(e ast.Expr) string {
	switch x := ast.Unparen(e).(type) {
	case *ast.BasicLit:
		if x.Kind == token.STRING {
			return x.Value
		}
	case *ast.Ident:
		return x.Name
	}
	return ""
}

// splitBinding reads the field and map key in expressions such as cart.Data.Qty[id] or s.Qty[id].
func splitBinding(e ast.Expr, root func(ast.Expr) bool) (flowBinding, bool) {
	var b flowBinding
	if x, ok := ast.Unparen(e).(*ast.IndexExpr); ok {
		b.index = keyExpr(x.Index)
		if b.index == "" {
			return b, false
		}
		e = x.X
	}
	if root(e) {
		return b, true
	}
	if x, ok := ast.Unparen(e).(*ast.SelectorExpr); ok && ast.IsExported(x.Sel.Name) && root(x.X) {
		b.field = x.Sel.Name
		return b, true
	}
	return b, false
}

func (c *compiler) readBinding(e ast.Expr) (flowBinding, bool) {
	var name string
	b, ok := splitBinding(e, func(e ast.Expr) bool {
		sel, ok := ast.Unparen(e).(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Data" {
			return false
		}
		name = identifier(sel.X)
		_, ok = c.flowActions[name]
		return ok
	})
	b.flow = name
	return b, ok
}

// emitFlowText marks a value such as items.Data[id] or a calculation such as items.Data[id] * 3.
func (c *compiler) emitFlowText(w *bytes.Buffer, source string) {
	e, err := parser.ParseExpr(source)
	if err != nil {
		return
	}
	if b, ok := c.readBinding(e); ok {
		b.emit(w, "data-gox-echo-value", `""`, "")
		return
	}
	bin, ok := ast.Unparen(e).(*ast.BinaryExpr)
	if !ok {
		return
	}
	b, ok := c.readBinding(bin.X)
	arg := bin.Y
	reversed := false
	if !ok {
		b, ok = c.readBinding(bin.Y)
		arg = bin.X
		reversed = true
	}
	if !ok {
		return
	}
	lit, kind := intentOperand(arg, "")
	if lit == "" {
		return
	}
	left, right := "v", lit
	if kind == "int" {
		left = "BigInt(v)"
	}
	if reversed {
		left, right = right, left
	}
	var js string
	switch {
	case kind == "int" && (bin.Op == token.ADD || bin.Op == token.SUB || bin.Op == token.MUL):
		js = "(v, event, bits) => String(BigInt.asIntN(bits, " + left + " " + bin.Op.String() + " (" + right + ")))"
	case kind == "string" && bin.Op == token.ADD:
		js = "v => " + left + " + " + right
	default:
		return
	}
	b.emit(w, "data-gox-echo-view", c.registerIntent(js), kind)
}

func (b flowBinding) emit(w *bytes.Buffer, attr, fn, kind string) {
	index := b.index
	if index == "" {
		index = "nil"
	}
	fmt.Fprintf(w, "\t\tif err := goxrt.WriteFlowBinding(__w, %q, %s, %q, %s, %s, %q); err != nil { return err }\n", attr, b.flow, b.field, index, fn, kind)
}

// intentOperand translates a literal or the event parameter into JavaScript.
func intentOperand(e ast.Expr, event string) (string, string) {
	if name := identifier(e); name != "" {
		switch name {
		case event:
			return "event", "string"
		case "true", "false":
			return name, "bool"
		}
	}
	sign := ""
	if u, ok := ast.Unparen(e).(*ast.UnaryExpr); ok && (u.Op == token.SUB || u.Op == token.ADD) {
		if u.Op == token.SUB {
			sign = "-"
		}
		e = u.X
	}
	x, ok := ast.Unparen(e).(*ast.BasicLit)
	if !ok {
		return "", ""
	}
	switch x.Kind {
	case token.INT:
		v := constant.MakeFromLiteral(x.Value, token.INT, 0)
		if v.Kind() == constant.Int {
			return sign + v.ExactString() + "n", "int"
		}
	case token.STRING:
		s, err := strconv.Unquote(x.Value)
		if err == nil && sign == "" && utf8.ValidString(s) {
			js, _ := json.Marshal(s)
			return string(js), "string"
		}
	}
	return "", ""
}

func pureWrite(op token.Token, rhs ast.Expr, toggle bool, event string) (string, string) {
	if toggle {
		return "bool", `v => v === "true" ? "false" : "true"`
	}
	var arg, kind string
	switch op {
	case token.INC, token.DEC:
		arg, kind = "1n", "int"
	default:
		arg, kind = intentOperand(rhs, event)
	}
	if kind == "" {
		return "", ""
	}
	if op == token.ASSIGN {
		return kind, "(v, event) => String(" + arg + ")"
	}
	if op == token.ADD_ASSIGN && kind == "string" {
		return kind, "(v, event) => v + " + arg
	}
	if kind != "int" {
		return "", ""
	}
	var operator string
	switch op {
	case token.INC, token.ADD_ASSIGN:
		operator = "+"
	case token.DEC, token.SUB_ASSIGN:
		operator = "-"
	case token.MUL_ASSIGN:
		operator = "*"
	default:
		return "", ""
	}
	return kind, "(v, event, bits) => String(BigInt.asIntN(bits, BigInt(v) " + operator + " (" + arg + ")))"
}

func (c *compiler) compileIntent(body, event string) (flowIntent, bool) {
	e, err := parser.ParseExpr(body)
	if err != nil {
		return flowIntent{}, false
	}
	call, ok := e.(*ast.CallExpr)
	if !ok {
		return flowIntent{}, false
	}
	method, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return flowIntent{}, false
	}
	receiver, ok := method.X.(*ast.SelectorExpr)
	if !ok {
		return flowIntent{}, false
	}
	name := identifier(receiver.X)
	if _, ok := c.flowActions[name]; !ok {
		return flowIntent{}, false
	}
	switch receiver.Sel.Name {
	case "Actions":
		return c.namedIntent(name, method.Sel.Name, call, event)
	case "Ctrl":
		if len(call.Args) == 1 {
			return compileWrite(name, method.Sel.Name, call.Args[0], event, nil)
		}
	}
	return flowIntent{}, false
}

func compileWrite(name, method string, arg ast.Expr, event string, args map[string]ast.Expr) (flowIntent, bool) {
	if method == "Set" {
		kind, js := pureWrite(token.ASSIGN, intentArg(arg, args), false, event)
		return flowIntent{binding: flowBinding{flow: name}, kind: kind, js: js}, js != ""
	}
	if method != "Mutate" {
		return flowIntent{}, false
	}

	fn, ok := arg.(*ast.FuncLit)
	if !ok || len(fn.Type.Params.List) != 1 || len(fn.Type.Params.List[0].Names) != 1 || len(fn.Body.List) != 1 {
		return flowIntent{}, false
	}
	param := fn.Type.Params.List[0].Names[0].Name
	root := func(e ast.Expr) bool {
		if star, ok := ast.Unparen(e).(*ast.StarExpr); ok {
			return identifier(star.X) == param
		}
		return identifier(e) == param // field selection implicitly dereferences
	}
	var lhs, rhs ast.Expr
	var op token.Token
	switch stmt := fn.Body.List[0].(type) {
	case *ast.IncDecStmt:
		lhs, op = stmt.X, stmt.Tok
	case *ast.AssignStmt:
		if len(stmt.Lhs) != 1 || len(stmt.Rhs) != 1 {
			return flowIntent{}, false
		}
		lhs, rhs, op = stmt.Lhs[0], stmt.Rhs[0], stmt.Tok
	default:
		return flowIntent{}, false
	}
	b, ok := splitBinding(lhs, root)
	if !ok || b.index == param || (event != "" && (b.index == event || param == event)) || identifier(lhs) == param {
		return flowIntent{}, false
	}
	b.flow = name
	toggle := false
	if u, ok := rhs.(*ast.UnaryExpr); ok && u.Op == token.NOT && op == token.ASSIGN {
		other, ok := splitBinding(u.X, root)
		toggle = ok && other.index == b.index && other.field == b.field
	}
	if args != nil && token.IsIdentifier(b.index) {
		value, ok := args[b.index]
		if !ok {
			return flowIntent{}, false
		}
		b.index = keyExpr(value)
		if b.index == "" || b.index == event {
			return flowIntent{}, false
		}
	}
	kind, js := pureWrite(op, intentArg(rhs, args), toggle, event)
	return flowIntent{binding: b, kind: kind, js: js}, js != ""
}

// intentArg substitutes the caller's argument for a parameter in the action body.
func intentArg(e ast.Expr, args map[string]ast.Expr) ast.Expr {
	id := identifier(e)
	if args == nil || id == "" {
		return e
	}
	if value, ok := args[id]; ok {
		return value
	}
	if id == "true" || id == "false" {
		return e
	}
	return nil
}

func (c *compiler) emitIntent(w *bytes.Buffer, event, param, body string) {
	if len(c.flowActions) == 0 {
		return
	}
	intent, ok := c.compileIntent(body, param)
	if !ok {
		return
	}
	intent.binding.emit(w, "data-gox-echo-"+event, c.registerIntent(intent.js), intent.kind)
}

func (c *compiler) registerIntent(js string) string {
	if id := c.intentFuncs[js]; id != "" {
		return id
	}
	id := fmt.Sprintf("__goxIntent_%s_%d", c.intentComponent, len(c.intentFuncs))
	c.intentFuncs[js] = id
	return id
}
