package clientjs

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/types"
	"slices"
	"strings"
)

func (t *translator) isBuiltin(fun ast.Expr, name string) bool {
	id, ok := ast.Unparen(fun).(*ast.Ident)
	if !ok || id.Name != name {
		return false
	}
	_, ok = t.info.Uses[id].(*types.Builtin)
	return ok
}

// packageFunc returns "strings.TrimSpace" for a call to a function of an imported
// package, with the import path for anything outside the standard library.
func (t *translator) packageFunc(fun ast.Expr) (pkg, name string) {
	switch x := ast.Unparen(fun).(type) {
	case *ast.IndexExpr: // goxrt.EvalJS[string]
		return t.packageFunc(x.X)
	case *ast.SelectorExpr:
		if id, ok := x.X.(*ast.Ident); ok {
			if p, ok := t.info.Uses[id].(*types.PkgName); ok {
				return p.Imported().Path(), x.Sel.Name
			}
		}
	}
	return "", ""
}

func (t *translator) args(list []ast.Expr) string {
	var out []string
	for _, a := range list {
		out = append(out, t.value(a))
	}
	return strings.Join(out, ", ")
}

// library lists the standard library functions runtime.js implements exactly.
var library = map[string]bool{
	"strings.Contains": true, "strings.HasPrefix": true, "strings.HasSuffix": true, "strings.Join": true,
	"strings.Repeat": true, "strings.ReplaceAll": true, "strings.Split": true, "strings.ToLower": true,
	"strings.ToUpper": true, "strings.TrimSpace": true, "strings.TrimPrefix": true, "strings.TrimSuffix": true,
	"strings.Fields": true, "strconv.Itoa": true, "strconv.Atoi": true, "strconv.ParseFloat": true, "strconv.FormatBool": true,
	"math.Abs": true, "math.Ceil": true, "math.Floor": true, "math.IsInf": true, "math.IsNaN": true, "math.Max": true,
	"math.Min": true, "math.Round": true, "math.Sqrt": true, "math.Trunc": true, "slices.Contains": true,
}

func (t *translator) call(x *ast.CallExpr) string {
	if tv := t.info.Types[x.Fun]; tv.IsType() {
		return t.conversion(x)
	}
	if id, ok := ast.Unparen(x.Fun).(*ast.Ident); ok {
		if sf, isSF := t.serverFuncCall(id); isSF {
			return t.emitServerFuncCall(sf, x.Args)
		}
		switch t.info.Uses[id].(type) {
		case *types.Builtin:
			return t.builtin(id.Name, x)
		case *types.Var:
			if x.Ellipsis.IsValid() {
				return t.refuse("calls %s with ...", id.Name)
			}
			t.checkLoopCall(id)
			var args []string
			for i, a := range x.Args {
				if t.onlyReads(id, i) {
					args = append(args, t.expr(a))
				} else {
					args = append(args, t.value(a))
				}
			}
			call := t.name(id) + "(" + strings.Join(args, ", ") + ")"
			if lit := t.assigns[t.object(id)]; lit != nil && t.asyncHandlers[lit] {
				return t.emitAsyncClosureCall(id.Name, call)
			}
			return call
		}
		return t.refuse("calls %s", id.Name)
	}

	path, name := t.packageFunc(x.Fun)
	switch {
	case strings.HasSuffix(path, "pkg/runtime"):
		switch name {
		case "Ternary":
			return fmt.Sprintf("$rt.ternary(%s)", t.args(x.Args))
		case "PropsSig":
			return fmt.Sprintf("JSON.stringify([%s])", t.args(x.Args))
		case "EvalJS":
			if len(x.Args) < 3 {
				return t.refuse("calls EvalJS with unexpected arguments")
			}
			zero := "null"
			if tup, ok := t.typeOf(x).(*types.Tuple); ok && tup.Len() >= 1 {
				zero = t.zero(tup.At(0).Type())
			}
			return fmt.Sprintf("ctx.EvalJS(%s, %s, %s)", t.expr(x.Args[1]), t.jsVars(x.Args[2]), zero)
		}
	case path == "fmt":
		return t.format(name, x)
	case path == "strconv" && name == "ParseInt":
		if t.isConst(x.Args[1], 10) && t.isConst(x.Args[2], 64) {
			return "$rt.strconv.Atoi(" + t.args(x.Args[:1]) + ")"
		}
	case path == "strconv" && name == "ParseFloat" && !t.isConst(x.Args[1], 64):
		return t.refuse("calls strconv.ParseFloat for 32 bits")
	case path == "slices" && name == "Delete":
		if t.del != x {
			return t.refuse("calls slices.Delete but keeps the result somewhere else")
		}
		return fmt.Sprintf("$rt.slices.Delete(%s, %s, %s)", t.expr(x.Args[0]), t.expr(x.Args[1]), t.expr(x.Args[2]))
	case path == "slices" && name == "Contains" && basic(t.typeOf(x.Args[1])) == nil:
		return t.refuse("compares two values of type %s", typeName(t.typeOf(x.Args[1])))
	}
	if library[path+"."+name] {
		var args []string
		for _, a := range x.Args {
			args = append(args, t.expr(a)) // None of them keeps a list it is given
		}
		return fmt.Sprintf("$rt.%s.%s(%s)", path, name, strings.Join(args, ", "))
	}

	if sel, ok := x.Fun.(*ast.SelectorExpr); ok {
		if p, isPtr := t.typeOf(sel.X).(*types.Pointer); isPtr && isRuntimeType(p.Elem(), "Context") {
			switch sel.Sel.Name {
			case "NextEventID", "RegisterHandler", "RegisterBinder", "BindKey":
				return fmt.Sprintf("ctx.%s(%s)", sel.Sel.Name, t.args(x.Args))
			case "EffectRoot", "EffectScope":
				// Client-only components do not register server-side effects.
				return `""`
			case "RenderChild", "RenderChildProps":
				return t.emitRenderChild(x)
			case "ExecJS":
				if len(x.Args) < 2 {
					return t.refuse("calls ExecJS with unexpected arguments")
				}
				return fmt.Sprintf("ctx.ExecJS(%s, %s)", t.expr(x.Args[0]), t.jsVars(x.Args[1]))
			}
		}
		if _, ok := sel.X.(*ast.CallExpr); ok {
			return t.expr(sel.X) // In time.Now().Year(), the reason is time.Now
		}
	}
	return t.refuse("calls %s", types.ExprString(x.Fun))
}

func (t *translator) isConst(e ast.Expr, want int64) bool {
	v := t.info.Types[e].Value
	if v == nil {
		return false
	}
	n, ok := constant.Int64Val(constant.ToInt(v))
	return ok && n == want
}

func (t *translator) conversion(x *ast.CallExpr) string {
	to, from := t.typeOf(x), t.typeOf(x.Args[0])
	if !t.usable(x) || !t.usable(x.Args[0]) {
		return "undefined"
	}
	arg := t.expr(x.Args[0])
	switch {
	case isInt(to) && isFloat(from):
		return "$rt.trunc(" + arg + ")"
	case isInt(to) && isInt(from), isFloat(to) && (isInt(from) || isFloat(from)), isString(to) && isString(from):
		return arg
	}
	return t.refuse("converts %s to %s", typeName(from), typeName(to))
}

func (t *translator) builtin(name string, x *ast.CallExpr) string {
	switch name {
	case "len":
		if isString(t.typeOf(x.Args[0])) {
			return "$rt.bytes(" + t.expr(x.Args[0]) + ")" // Go counts bytes
		}
		if isSlice(t.typeOf(x.Args[0])) {
			return t.expr(x.Args[0]) + ".length"
		}
	case "append":
		if !t.usable(x) {
			return "undefined"
		}
		parts := []string{"..." + t.expr(x.Args[0])}
		for i, a := range x.Args[1:] {
			if x.Ellipsis.IsValid() && i == len(x.Args)-2 {
				if isString(t.typeOf(a)) {
					return t.refuse("appends text as bytes")
				}
				parts = append(parts, "..."+t.expr(a)) // Copies the elements
			} else {
				parts = append(parts, t.value(a))
			}
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case "min", "max":
		if isString(t.typeOf(x)) {
			return t.refuse("puts text in order with %s", name)
		}
		return fmt.Sprintf("Math.%s(%s)", name, t.args(x.Args))
	}
	return t.refuse("calls %s", name)
}

// format translates fmt.Sprint with one argument and fmt.Sprintf with a fixed format.
func (t *translator) format(name string, x *ast.CallExpr) string {
	if name == "Sprint" && len(x.Args) == 1 && printable(t.typeOf(x.Args[0])) {
		return t.text(x.Args[0])
	}
	if name != "Sprintf" || x.Ellipsis.IsValid() || t.info.Types[x.Args[0]].Value == nil {
		return t.refuse("calls fmt.%s", name)
	}
	format := constant.StringVal(t.info.Types[x.Args[0]].Value)
	args := x.Args[1:]
	parts := []string{`""`}
	for format != "" {
		i := strings.IndexByte(format, '%')
		if i < 0 {
			parts = append(parts, quote(format))
			break
		}
		if i > 0 {
			parts = append(parts, quote(format[:i]))
		}
		format = format[i+1:]
		if strings.HasPrefix(format, "%") {
			parts, format = append(parts, `"%"`), format[1:]
			continue
		}
		var pad, prec int
		spec := format
		if n, _ := fmt.Sscanf(format, "0%1d", &pad); n == 1 {
			format = format[2:]
		}
		hasPrec := false
		if n, _ := fmt.Sscanf(format, ".%1d", &prec); n == 1 {
			hasPrec, format = true, format[2:]
		}
		if format == "" || len(args) == 0 || !printable(t.typeOf(args[0])) {
			return t.refuse("calls fmt.Sprintf with %%%s", spec)
		}
		arg, verb := args[0], format[0]
		args, format = args[1:], format[1:]
		typ := t.typeOf(arg)
		switch {
		case verb == 'v' && pad == 0 && !hasPrec, verb == 's' && isString(typ) && pad == 0 && !hasPrec:
			parts = append(parts, t.text(arg))
		case verb == 'd' && isInt(typ) && !hasPrec:
			parts = append(parts, fmt.Sprintf("$rt.pad(%s, %d)", t.expr(arg), pad))
		case verb == 'f' && isFloat(typ) && pad == 0 && hasPrec:
			parts = append(parts, fmt.Sprintf("$rt.fixed(%s, %d)", t.expr(arg), prec))
		default:
			return t.refuse("calls fmt.Sprintf with %%%s", spec)
		}
	}
	if len(args) > 0 {
		return t.refuse("calls fmt.Sprintf with more values than the format has")
	}
	return "(" + strings.Join(parts, " + ") + ")"
}

// text is what Go prints for a basic value.
func (t *translator) text(e ast.Expr) string {
	switch typ := t.typeOf(e); {
	case isString(typ):
		return t.expr(e)
	case isFloat(typ):
		return "$rt.float(" + t.expr(e) + ")"
	}
	return "String(" + t.expr(e) + ")"
}

func (t *translator) serverFuncCall(id *ast.Ident) (serverFuncInfo, bool) {
	if obj := t.info.Uses[id]; obj != nil {
		sf, ok := t.serverFuncs[obj]
		return sf, ok
	}
	return serverFuncInfo{}, false
}

func (t *translator) emitServerFuncCall(sf serverFuncInfo, args []ast.Expr) string {
	if t.inHandler == nil {
		return t.refuse("calls server func %s during render", sf.rpcName)
	}
	t.asyncHandlers[t.inHandler] = true
	return fmt.Sprintf("(await ctx.CallServer(%q, [%s], %t))", sf.rpcName, t.args(args), sf.returnsGo)
}

// emitAsyncClosureCall awaits a call of a local closure that calls a server func, and
// makes the enclosing handler async. It refuses the call during render.
func (t *translator) emitAsyncClosureCall(name, call string) string {
	if t.inHandler == nil {
		return t.refuse("calls the async closure %s during render", name)
	}
	t.asyncHandlers[t.inHandler] = true
	return "(await " + call + ")"
}

func (t *translator) jsVars(arg ast.Expr) string {
	if t.info.Types[arg].IsNil() {
		return "{}"
	}
	lit, ok := ast.Unparen(arg).(*ast.CompositeLit)
	if !ok {
		return t.refuse("passes non-literal vars to @js")
	}
	var pairs []string
	for _, el := range lit.Elts {
		kv, ok := el.(*ast.KeyValueExpr)
		if !ok {
			return t.refuse("passes non-keyed vars to @js")
		}
		pairs = append(pairs, fmt.Sprintf("%s: %s", t.expr(kv.Key), t.value(kv.Value)))
	}
	return "{" + strings.Join(pairs, ", ") + "}"
}

func (t *translator) emitRenderChild(x *ast.CallExpr) string {
	if len(x.Args) < 4 {
		return t.refuse("calls RenderChild with unexpected arguments")
	}
	lit, ok := ast.Unparen(x.Args[3]).(*ast.FuncLit)
	if !ok || lit.Body == nil || len(lit.Body.List) != 1 {
		return t.refuse("has a child component")
	}
	ret, ok := lit.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) < 1 || len(ret.Results) > 2 { // RenderChildProps also returns the values
		return t.refuse("has a child component")
	}
	ctorCall, ok := ast.Unparen(ret.Results[0]).(*ast.CallExpr)
	if !ok || len(ctorCall.Args) < 1 {
		return t.refuse("has a child component")
	}
	var ctorObj *types.Func
	switch fn := ast.Unparen(ctorCall.Fun).(type) {
	case *ast.Ident:
		ctorObj, _ = t.info.Uses[fn].(*types.Func)
	case *ast.SelectorExpr:
		ctorObj, _ = t.info.Uses[fn.Sel].(*types.Func)
	}
	if ctorObj == nil || ctorObj.Pkg() == nil {
		return t.refuse("has a child component")
	}
	childKey := Key(ctorObj.Pkg().Path(), ctorObj.Name())
	if !slices.Contains(t.children, childKey) {
		t.children = append(t.children, childKey)
	}
	propArgs := t.args(ctorCall.Args[1:])
	return fmt.Sprintf("ctx.RenderChild(w, %s, %s, %q, () => [%s])", t.expr(x.Args[1]), t.expr(x.Args[2]), childKey, propArgs)
}
