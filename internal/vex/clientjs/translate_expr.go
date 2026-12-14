package clientjs

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"strings"
)

// value translates e for a place that stores it: an assignment, an argument or a result.
func (t *translator) value(e ast.Expr) string {
	if x := t.typeOf(e); isSlice(x) && !t.fresh(e) && t.written[typeKey(x)] {
		t.refuse("keeps %s in two places and changes a %s in place", types.ExprString(e), typeName(x))
	}
	return t.expr(e)
}

func typeKey(x types.Type) string { return types.TypeString(x.Underlying(), nil) }

// fresh reports whether the slice e has no other owner.
func (t *translator) fresh(e ast.Expr) bool {
	switch x := ast.Unparen(e).(type) {
	case *ast.CompositeLit:
		return true
	case *ast.Ident:
		return t.info.Types[x].IsNil()
	case *ast.CallExpr:
		if t.isBuiltin(x.Fun, "append") {
			return t.fresh(x.Args[0])
		}
		return true // strings.Split, or a local function, whose results are checked where it returns them
	}
	return false
}

func (t *translator) expr(e ast.Expr) string {
	if tv := t.info.Types[e]; tv.Value != nil {
		return t.constant(tv)
	}
	switch x := e.(type) {
	case *ast.ParenExpr:
		return "(" + t.expr(x.X) + ")"

	case *ast.Ident:
		if t.info.Types[x].IsNil() {
			if isSlice(t.typeOf(x)) {
				return "[]"
			}
			return "null"
		}
		if !t.usable(x) {
			return "undefined"
		}
		return t.name(x)

	case *ast.UnaryExpr:
		switch {
		case x.Op == token.NOT:
			return "!" + t.expr(x.X)
		case x.Op == token.SUB && isInt(t.typeOf(x.X)):
			return "(0 - " + t.expr(x.X) + ")" // Not -x, which turns 0 into -0
		case x.Op == token.SUB && isFloat(t.typeOf(x.X)):
			return "(-" + t.expr(x.X) + ")"
		case x.Op == token.ADD:
			return t.expr(x.X)
		}
		return t.refuse("uses the operator %s", x.Op)

	case *ast.BinaryExpr:
		return t.binary(x)

	case *ast.FuncLit:
		return t.function(x)

	case *ast.IndexExpr:
		if !isSlice(t.typeOf(x.X)) {
			return t.refuse("indexes a %s", typeName(t.typeOf(x.X)))
		}
		if !t.usable(x.X) {
			return "undefined"
		}
		return fmt.Sprintf("$rt.at(%s, %s)", t.expr(x.X), t.expr(x.Index))

	case *ast.SliceExpr:
		if !isSlice(t.typeOf(x.X)) || x.Slice3 {
			return t.refuse("slices a %s", typeName(t.typeOf(x.X)))
		}
		if !t.usable(x.X) {
			return "undefined"
		}
		lo, hi := "0", "undefined"
		if x.Low != nil {
			lo = t.expr(x.Low)
		}
		if x.High != nil {
			hi = t.expr(x.High)
		}
		return fmt.Sprintf("$rt.slice(%s, %s, %s)", t.expr(x.X), lo, hi)

	case *ast.CompositeLit:
		return t.composite(x)

	case *ast.SelectorExpr:
		if s := t.info.Selections[x]; s == nil {
			return t.refuse("reads %s", types.ExprString(x))
		} else if s.Kind() != types.FieldVal || len(s.Index()) != 1 {
			return t.refuse("uses the method %s", types.ExprString(x))
		}
		if !t.usable(x.X) || !t.usable(x) {
			return "undefined"
		}
		return t.expr(x.X) + "." + field(x.Sel.Name)

	case *ast.CallExpr:
		return t.call(x)
	}
	return t.refuse("uses %s", types.ExprString(e))
}

// field keeps __proto__, which JavaScript treats specially, an ordinary property.
func field(name string) string {
	if name == "__proto__" {
		return "$proto"
	}
	return name
}

func (t *translator) constant(tv types.TypeAndValue) string {
	if bad := unsupported(tv.Type); bad != nil {
		return t.refuse("uses the type %s", typeName(bad))
	}
	switch {
	case isString(tv.Type):
		return quote(constant.StringVal(tv.Value))
	case isInt(tv.Type):
		n, ok := constant.Int64Val(constant.ToInt(tv.Value))
		if !ok || n > maxSafeInt || n < -maxSafeInt {
			return t.refuse("uses the number %s, which JavaScript cannot hold exactly", tv.Value.ExactString())
		}
		return number(fmt.Sprint(n))
	case isFloat(tv.Type):
		f, _ := constant.Float64Val(tv.Value)
		b, err := json.Marshal(f)
		if err != nil {
			return t.refuse("uses the number %s", tv.Value.ExactString())
		}
		return number(string(b))
	}
	return tv.Value.ExactString() // bool
}

func number(s string) string {
	if strings.HasPrefix(s, "-") {
		return "(" + s + ")"
	}
	return s
}

func (t *translator) binary(x *ast.BinaryExpr) string {
	typ := t.typeOf(x.X)
	if t.info.Types[x.X].IsNil() {
		typ = t.typeOf(x.Y)
	}
	l, r := t.expr(x.X), t.expr(x.Y)
	switch x.Op {
	case token.LAND, token.LOR:
		return fmt.Sprintf("(%s %s %s)", l, x.Op, r)
	case token.EQL, token.NEQ:
		if basic(typ) == nil && !types.Identical(typ, types.Universe.Lookup("error").Type()) {
			return t.refuse("compares two values of type %s", typeName(typ))
		}
		return fmt.Sprintf("(%s %s= %s)", l, x.Op, r)
	case token.LSS, token.GTR, token.LEQ, token.GEQ:
		if isString(typ) {
			return t.refuse("puts text in order with %s", x.Op)
		}
		return fmt.Sprintf("(%s %s %s)", l, x.Op, r)
	}
	return t.arithmetic(x.Op, typ, l, r)
}

func (t *translator) arithmetic(op token.Token, typ types.Type, l, r string) string {
	switch op {
	case token.ADD, token.SUB, token.MUL:
		if isInt(typ) {
			return fmt.Sprintf("$rt.int(%s %s %s)", l, op, r)
		}
		return fmt.Sprintf("(%s %s %s)", l, op, r)
	case token.QUO:
		if isInt(typ) {
			return fmt.Sprintf("$rt.div(%s, %s)", l, r)
		}
		return fmt.Sprintf("(%s / %s)", l, r)
	case token.REM:
		return fmt.Sprintf("$rt.mod(%s, %s)", l, r)
	}
	return t.refuse("uses the operator %s", op)
}

func (t *translator) composite(x *ast.CompositeLit) string {
	if !t.usable(x) {
		return "undefined"
	}
	switch u := t.typeOf(x).Underlying().(type) {
	case *types.Slice:
		var elems []string
		for _, el := range x.Elts {
			if _, ok := el.(*ast.KeyValueExpr); ok {
				return t.refuse("uses a list with numbered positions")
			}
			elems = append(elems, t.value(el))
		}
		return "[" + strings.Join(elems, ", ") + "]"
	case *types.Struct:
		given := map[string]string{}
		for i, el := range x.Elts {
			if kv, ok := el.(*ast.KeyValueExpr); ok {
				given[kv.Key.(*ast.Ident).Name] = t.value(kv.Value)
			} else {
				given[u.Field(i).Name()] = t.value(el)
			}
		}
		var fields []string
		for i := 0; i < u.NumFields(); i++ {
			f := u.Field(i)
			v, ok := given[f.Name()]
			if !ok {
				v = t.zero(f.Type())
			}
			fields = append(fields, field(f.Name())+": "+v)
		}
		return "({" + strings.Join(fields, ", ") + "})"
	}
	return t.refuse("uses the type %s", typeName(t.typeOf(x)))
}

func (t *translator) zero(x types.Type) string {
	if bad := unsupported(x); bad != nil {
		return t.refuse("uses the type %s", typeName(bad))
	}
	switch u := x.Underlying().(type) {
	case *types.Basic:
		switch {
		case isString(x):
			return `""`
		case u.Info()&types.IsBoolean != 0:
			return "false"
		}
		return "0"
	case *types.Slice:
		return "[]"
	case *types.Struct:
		var fields []string
		for i := 0; i < u.NumFields(); i++ {
			fields = append(fields, field(u.Field(i).Name())+": "+t.zero(u.Field(i).Type()))
		}
		return "({" + strings.Join(fields, ", ") + "})"
	}
	return "null"
}
