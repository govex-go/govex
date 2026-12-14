package clientjs

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"strings"
)

func (t *translator) function(x *ast.FuncLit) string {
	if x.Type.Results != nil && x.Type.Results.NumFields() > 1 {
		return t.refuse("has a function that returns several values")
	}
	if x.Type.Results != nil && len(x.Type.Results.List) == 1 && len(x.Type.Results.List[0].Names) > 0 {
		return t.refuse("has a function with a named result")
	}
	var params []string
	for _, f := range x.Type.Params.List {
		if _, ok := f.Type.(*ast.Ellipsis); ok {
			return t.refuse("has a function that takes ...")
		}
		if len(f.Names) == 0 {
			params = append(params, t.temp())
		}
		for _, n := range f.Names {
			params = append(params, t.declare(n))
		}
	}
	prevHandler := t.inHandler
	t.inHandler = x
	body := t.nested(func() {
		labels, ranged := t.labels, t.ranged
		t.labels, t.ranged = nil, nil
		t.block(x.Body.List, x)
		t.labels, t.ranged = labels, ranged
	})
	t.inHandler = prevHandler
	prefix := ""
	if t.asyncHandlers[x] {
		prefix = "async "
	}
	return prefix + "(" + strings.Join(params, ", ") + ") => {\n" + body + "}"
}

// nested returns what fn emits instead of adding it to the output.
func (t *translator) nested(fn func()) string {
	outer, literal := t.out, t.literal.String()
	t.out = bytes.Buffer{}
	t.literal.Reset()
	fn()
	t.flush()
	inner := t.out.String()
	t.out = outer
	t.literal.WriteString(literal)
	return inner
}

func (t *translator) block(list []ast.Stmt, fn *ast.FuncLit) {
	for _, s := range list {
		t.stmt(s, fn)
	}
}

// vexWrite returns CALL from the `if err := CALL; err != nil { return err }` that Vex
// writes around everything that can fail while rendering.
func vexWrite(s *ast.IfStmt) *ast.CallExpr {
	as, ok := s.Init.(*ast.AssignStmt)
	if !ok || len(as.Rhs) != 1 || s.Else != nil || len(s.Body.List) != 1 || types.ExprString(s.Cond) != "err != nil" {
		return nil
	}
	ret, ok := s.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 || types.ExprString(ret.Results[0]) != "err" {
		return nil
	}
	call, _ := as.Rhs[0].(*ast.CallExpr)
	return call
}

func (t *translator) stmt(s ast.Stmt, fn *ast.FuncLit) {
	switch x := s.(type) {
	case *ast.EmptyStmt:
	case *ast.BlockStmt:
		t.emit("{\n")
		t.block(x.List, fn)
		t.emit("}\n")
	case *ast.ExprStmt:
		call := t.expr(x.X)
		t.emit("%s;\n", call)
	case *ast.IncDecStmt:
		op := token.ADD
		if x.Tok == token.DEC {
			op = token.SUB
		}
		t.assign(x.X, t.arithmetic(op, t.typeOf(x.X), t.expr(x.X), "1"))
	case *ast.ReturnStmt:
		t.returns(x, fn)
	case *ast.DeclStmt:
		t.declaration(x)
	case *ast.AssignStmt:
		t.assignment(x)
	case *ast.IfStmt:
		t.conditional(x, fn)
	case *ast.SwitchStmt:
		t.switches(x, fn)
	case *ast.ForStmt:
		t.loop(x, fn)
	case *ast.RangeStmt:
		t.ranges(x, fn)
	case *ast.BranchStmt:
		switch {
		case x.Label != nil || (x.Tok != token.BREAK && x.Tok != token.CONTINUE):
			t.refuse("uses %s with a label", x.Tok)
		case x.Tok == token.BREAK && len(t.labels) > 0 && t.labels[len(t.labels)-1] != "":
			t.emit("break %s;\n", t.labels[len(t.labels)-1])
		default:
			t.emit("%s;\n", x.Tok)
		}
	case *ast.GoStmt:
		t.refuse("starts a goroutine")
	case *ast.DeferStmt:
		t.refuse("uses defer")
	default:
		t.refuse("uses a statement that has no JavaScript version")
	}
}

func (t *translator) returns(x *ast.ReturnStmt, fn *ast.FuncLit) {
	if len(x.Results) == 0 {
		t.emit("return;\n")
		return
	}
	if len(x.Results) > 1 {
		t.refuse("has a function that returns several values")
		return
	}
	res := x.Results[0]
	if id, ok := res.(*ast.Ident); ok {
		if p, isPtr := t.typeOf(id).(*types.Pointer); isPtr && strings.HasSuffix(typeName(p.Elem()), "Component") {
			t.emit("return $comp;\n")
			return
		}
		// A slice that only this function knows has one owner again once it is returned.
		if obj := t.object(id); fn != nil && t.owner[obj] == fn && !t.shared[obj] && isSlice(t.typeOf(id)) {
			v := t.expr(id)
			t.emit("return %s;\n", v)
			return
		}
	}
	v := t.value(res)
	t.emit("return %s;\n", v)
}

func (t *translator) declaration(x *ast.DeclStmt) {
	g := x.Decl.(*ast.GenDecl)
	for _, sp := range g.Specs {
		v, ok := sp.(*ast.ValueSpec)
		if g.Tok == token.CONST && ok {
			continue // Constants are written out where they are used
		}
		if !ok {
			continue // A type: its values are translated where they are used
		}
		if len(v.Values) > 0 && len(v.Values) != len(v.Names) {
			t.refuse("declares several variables from one call")
			return
		}
		for i, n := range v.Names {
			val := ""
			if i < len(v.Values) {
				val = t.value(v.Values[i])
			} else {
				val = t.zero(t.typeOf(n))
			}
			name := t.declare(n)
			t.emit("let %s = %s;\n", name, val)
		}
	}
}

func isBlank(e ast.Expr) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == "_"
}

func (t *translator) assignment(x *ast.AssignStmt) {
	if len(x.Lhs) == 1 && isBlank(x.Lhs[0]) {
		if _, plain := x.Rhs[0].(*ast.Ident); plain {
			return // Vex writes `_ = x` so that Go accepts an unused variable
		}
	}
	// comp := &CounterComponent{Ctx: ctx} and comp.render = func(w io.Writer) error {...}
	if len(x.Lhs) == 1 {
		if id, ok := x.Lhs[0].(*ast.Ident); ok && id.Name == "comp" && x.Tok == token.DEFINE {
			if _, ok := x.Rhs[0].(*ast.UnaryExpr); ok {
				return
			}
		}
		if lit, ok := x.Rhs[0].(*ast.FuncLit); ok && types.ExprString(x.Lhs[0]) == "comp.render" {
			body := t.nested(func() { t.block(lit.Body.List, lit) })
			t.emit("$comp.render = (w) => {\n%s};\n", body)
			return
		}
	}

	if id, ok := x.Lhs[0].(*ast.Ident); ok && len(x.Lhs) == 1 && x.Tok == token.DEFINE && isStyle(t.typeOf(id)) {
		if t.styleWrites || !t.fixed(x.Rhs[0]) {
			t.refuse("has a style that depends on state")
		}
		t.local[t.info.Defs[id]] = t.source(x.Rhs[0])
		return
	}

	if len(x.Lhs) > 1 && len(x.Rhs) == 1 {
		t.pair(x)
		return
	}
	if x.Tok != token.ASSIGN && x.Tok != token.DEFINE {
		op := map[token.Token]token.Token{token.ADD_ASSIGN: token.ADD, token.SUB_ASSIGN: token.SUB, token.MUL_ASSIGN: token.MUL,
			token.QUO_ASSIGN: token.QUO, token.REM_ASSIGN: token.REM}[x.Tok]
		if op == token.ILLEGAL {
			t.refuse("uses the operator %s", x.Tok)
			return
		}
		t.assign(x.Lhs[0], t.arithmetic(op, t.typeOf(x.Lhs[0]), t.expr(x.Lhs[0]), t.expr(x.Rhs[0])))
		return
	}

	vals := make([]string, len(x.Rhs))
	for i, r := range x.Rhs {
		if t.selfAppend(x.Lhs[i], r) {
			t.checkLoopAssign(x, x.Lhs[i])
			t.del = ast.Unparen(r)
			vals[i] = t.expr(r)
			continue
		}
		if c, ok := ast.Unparen(r).(*ast.CallExpr); ok && t.isBuiltin(c.Fun, "append") && !t.fresh(c.Args[0]) {
			t.refuse("appends to %s but keeps the result somewhere else", types.ExprString(c.Args[0]))
		}
		t.checkLoopAssign(x, x.Lhs[i])
		vals[i] = t.value(r)
	}
	if len(vals) > 1 { // a, b = b, a
		for i := range vals {
			tmp := t.temp()
			t.emit("const %s = %s;\n", tmp, vals[i])
			vals[i] = tmp
		}
	}
	for i, l := range x.Lhs {
		if id, ok := l.(*ast.Ident); ok && x.Tok == token.DEFINE && t.info.Defs[id] != nil {
			t.usable(id)
			name := t.declare(id)
			t.emit("let %s = %s;\n", name, vals[i])
			continue
		}
		t.assign(l, vals[i])
	}
}

// pair translates `n, err := strconv.Atoi(s)` and `s, ok := args[0].(string)`.
func (t *translator) pair(x *ast.AssignStmt) {
	var val string
	switch r := x.Rhs[0].(type) {
	case *ast.CallExpr:
		if id, isIdent := ast.Unparen(r.Fun).(*ast.Ident); isIdent {
			if sf, isSF := t.serverFuncCall(id); isSF && sf.returnsGo {
				val = t.emitServerFuncCall(sf, r.Args)
				break
			}
		}
		path, name := t.packageFunc(r.Fun)
		if strings.HasSuffix(path, "pkg/runtime") && name == "EvalJS" {
			val = t.expr(r)
			break
		}
		if path != "strconv" || (name != "Atoi" && name != "ParseFloat" && name != "ParseInt") {
			t.refuse("calls %s", types.ExprString(r.Fun))
			return
		}
		val = t.expr(r)
	case *ast.TypeAssertExpr:
		ix, ok := r.X.(*ast.IndexExpr)
		b := basic(t.typeOf(r.Type))
		if !ok || b == nil || (b.Kind() != types.String && b.Kind() != types.Bool) {
			t.refuse("checks for the type %s", types.ExprString(r.Type))
			return
		}
		val = fmt.Sprintf("$rt.assert(%s, %q)", t.expr(ix), map[bool]string{true: "string", false: "boolean"}[b.Kind() == types.String])
	default:
		t.refuse("uses %s", types.ExprString(x.Rhs[0]))
		return
	}
	tmp := t.temp()
	t.emit("const %s = %s;\n", tmp, val)
	for i, l := range x.Lhs {
		if isBlank(l) {
			continue
		}
		v := fmt.Sprintf("%s[%d]", tmp, i)
		if id, ok := l.(*ast.Ident); ok && t.info.Defs[id] != nil {
			name := t.declare(id)
			t.emit("let %s = %s;\n", name, v)
			continue
		}
		t.assign(l, v)
	}
}

// assign stores the JavaScript expression val in lhs. Structs are never changed in
// place: writing a field makes a new object, so every other copy keeps its value, as
// it would in Go.
func (t *translator) assign(lhs ast.Expr, val string) {
	switch x := ast.Unparen(lhs).(type) {
	case *ast.Ident:
		if x.Name == "_" {
			t.emit("%s;\n", val)
			return
		}
		name := t.name(x)
		t.emit("%s = %s;\n", name, val)
		return
	case *ast.IndexExpr:
		if _, ok := x.X.(*ast.Ident); ok && isSlice(t.typeOf(x.X)) && !hasCall(x.Index) {
			list, i := t.expr(x.X), t.expr(x.Index)
			t.emit("$rt.put(%s, %s, %s);\n", list, i, val)
			return
		}
	case *ast.SelectorExpr:
		if s := t.info.Selections[x]; s != nil && s.Kind() == types.FieldVal && len(s.Index()) == 1 && t.usable(x.X) {
			t.assign(x.X, fmt.Sprintf("({...%s, %s: %s})", t.expr(x.X), field(x.Sel.Name), val))
			return
		}
	}
	t.refuse("writes to %s", types.ExprString(lhs))
}

func hasCall(e ast.Expr) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		if _, ok := n.(*ast.CallExpr); ok {
			found = true
		}
		return !found
	})
	return found
}

func (t *translator) conditional(x *ast.IfStmt, fn *ast.FuncLit) {
	if call := vexWrite(x); call != nil {
		t.write(call)
		return
	}
	if x.Init != nil {
		t.emit("{\n")
		t.stmt(x.Init, fn)
		defer t.emit("}\n")
	}
	cond := t.expr(x.Cond)
	t.emit("if (%s) {\n", cond)
	t.block(x.Body.List, fn)
	t.emit("}\n")
	if x.Else != nil {
		t.emit("else {\n")
		t.stmt(x.Else, fn)
		t.emit("}\n")
	}
}

func (t *translator) switches(x *ast.SwitchStmt, fn *ast.FuncLit) {
	t.emit("{\n")
	defer t.emit("}\n")
	if x.Init != nil {
		t.stmt(x.Init, fn)
	}
	tag := ""
	if x.Tag != nil {
		if basic(t.typeOf(x.Tag)) == nil {
			t.refuse("compares two values of type %s", typeName(t.typeOf(x.Tag)))
			return
		}
		tag = t.temp()
		v := t.expr(x.Tag)
		t.emit("const %s = %s;\n", tag, v)
	}
	label := t.temp()
	t.labels = append(t.labels, label)
	t.emit("%s: {\n", label)
	var def *ast.CaseClause
	for _, s := range x.Body.List {
		c := s.(*ast.CaseClause)
		for _, b := range c.Body {
			if br, ok := b.(*ast.BranchStmt); ok && br.Tok == token.FALLTHROUGH {
				t.refuse("uses fallthrough")
			}
		}
		if c.List == nil {
			def = c
			continue
		}
		var conds []string
		for _, e := range c.List {
			v := t.expr(e)
			if tag != "" {
				v = tag + " === " + v
			}
			conds = append(conds, v)
		}
		t.emit("if (%s) {\n", strings.Join(conds, " || "))
		t.block(c.Body, fn)
		t.emit("break %s;\n}\n", label)
	}
	if def != nil {
		t.block(def.Body, fn)
	}
	t.emit("}\n")
	t.labels = t.labels[:len(t.labels)-1]
}

func (t *translator) loop(x *ast.ForStmt, fn *ast.FuncLit) {
	// Go gives every turn its own copy of the loop variable, and so does `let` in a
	// JavaScript for statement. Only the simple counting form is translated.
	var init, post string
	if x.Init != nil {
		as, ok := x.Init.(*ast.AssignStmt)
		if !ok || as.Tok != token.DEFINE || len(as.Lhs) != 1 || len(as.Rhs) != 1 || !isInt(t.typeOf(as.Lhs[0])) {
			t.refuse("uses a for loop that does more than count")
			return
		}
		v := t.value(as.Rhs[0])
		init = "let " + t.declare(as.Lhs[0].(*ast.Ident)) + " = " + v
	}
	cond := ""
	if x.Cond != nil {
		cond = t.expr(x.Cond)
	}
	if x.Post != nil {
		post = strings.TrimSuffix(strings.TrimSpace(t.nested(func() { t.stmt(x.Post, fn) })), ";")
		if strings.ContainsAny(post, ";\n") {
			t.refuse("uses a for loop that does more than count")
			return
		}
	}
	t.labels = append(t.labels, "")
	t.emit("for (%s; %s; %s) {\n$rt.tick();\n", init, cond, post)
	t.block(x.Body.List, fn)
	t.emit("}\n")
	t.labels = t.labels[:len(t.labels)-1]
}

func (t *translator) ranges(x *ast.RangeStmt, fn *ast.FuncLit) {
	typ := t.typeOf(x.X)
	if x.Tok == token.ASSIGN || (!isSlice(typ) && !isInt(typ)) {
		t.refuse("loops over a %s", typeName(typ))
		return
	}
	if !t.usable(x.X) {
		return
	}
	over, n, i := t.temp(), t.temp(), t.temp()
	src := t.expr(x.X)
	t.emit("{\nconst %s = %s;\n", over, src)
	if isInt(typ) {
		t.emit("const %s = %s;\n", n, over)
	} else {
		t.emit("const %s = %s.length;\n", n, over)
	}
	t.emit("for (let %s = 0; %s < %s; %s++) {\n$rt.tick();\n", i, i, n, i)
	if x.Key != nil && !isBlank(x.Key) {
		t.emit("let %s = %s;\n", t.declare(x.Key.(*ast.Ident)), i)
	}
	if x.Value != nil && !isBlank(x.Value) {
		if el := t.typeOf(x.Value); isSlice(el) && t.written[typeKey(el)] {
			t.refuse("keeps %s in two places and changes a %s in place", types.ExprString(x.Value), typeName(el))
		}
		t.emit("let %s = %s[%s];\n", t.declare(x.Value.(*ast.Ident)), over, i)
	}
	var ranged types.Object
	if id := rootIdent(x.X); id != nil {
		ranged = t.object(id)
	}
	t.labels, t.ranged = append(t.labels, ""), append(t.ranged, ranged)
	t.block(x.Body.List, fn)
	t.labels, t.ranged = t.labels[:len(t.labels)-1], t.ranged[:len(t.ranged)-1]
	t.emit("}\n}\n")
}
