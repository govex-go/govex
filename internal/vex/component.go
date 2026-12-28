package vex

import (
	"bytes"
	"fmt"
	"go/ast"
	goparser "go/parser"
	"go/token"
	"os"
	"sort"
	"strings"

	"github.com/govex-go/govex/internal/parser"
)

func (c *compiler) hasRuntimeImport() bool {
	for _, imp := range c.file.GoImports {
		switch imp.Path {
		case "govex/runtime", "govex/pkg/runtime", "gox/runtime", "gox/pkg/runtime", "github.com/govex-go/govex/pkg/runtime":
			return true
		}
	}
	return false
}

// Only declarations in the component body are visible to the returned view.
// A closure or block may introduce a handler with the same name in a nested scope.
func (c *compiler) recordLocalStringHandlers(logic string) {
	if !strings.Contains(logic, "func") {
		return
	}
	expr, err := goparser.ParseExpr("func() {\n" + logic + "\n}")
	if err != nil {
		return // The normal compiler path reports syntax errors.
	}
	record := func(name *ast.Ident, typ *ast.FuncType) {
		if name == nil || name.Name == "_" || typ.Params.NumFields() != 1 || typ.Results.NumFields() != 0 {
			return
		}
		if id, ok := ast.Unparen(typ.Params.List[0].Type).(*ast.Ident); ok && id.Name == "string" {
			c.stringFuncParams[name.Name] = true
		}
	}
	body, ok := expr.(*ast.FuncLit)
	if !ok {
		return
	}
	for _, stmt := range body.Body.List {
		switch decl := stmt.(type) {
		case *ast.AssignStmt:
			if decl.Tok != token.DEFINE || len(decl.Lhs) != len(decl.Rhs) {
				continue
			}
			for i, rhs := range decl.Rhs {
				if fn, ok := ast.Unparen(rhs).(*ast.FuncLit); ok {
					name, _ := decl.Lhs[i].(*ast.Ident)
					record(name, fn.Type)
				}
			}
		case *ast.DeclStmt:
			gen, ok := decl.Decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.VAR {
				continue
			}
			for _, spec := range gen.Specs {
				v := spec.(*ast.ValueSpec)
				for i, name := range v.Names {
					if typ, ok := v.Type.(*ast.FuncType); ok {
						record(name, typ)
					} else if i < len(v.Values) {
						if fn, ok := ast.Unparen(v.Values[i]).(*ast.FuncLit); ok {
							record(name, fn.Type)
						}
					}
				}
			}
		}
	}
}

func (c *compiler) emitComponent(comp *parser.Component) error {
	structName := comp.Name + "Component"
	ctorName := "New" + comp.Name
	if !comp.Exported {
		structName = lowerFirst(comp.Name) + "Component"
		ctorName = "new" + upperFirst(comp.Name)
	}

	hasChildrenParam := false
	c.childrenParams = make(map[string]bool)
	c.funcParams = make(map[string]bool)
	c.stringFuncParams = make(map[string]bool)
	for _, p := range comp.Params {
		if strings.HasPrefix(strings.TrimSpace(p.Type), "func") {
			c.funcParams[p.Name] = true
		}
		if strings.TrimSpace(p.Type) == "func(string)" {
			c.stringFuncParams[p.Name] = true
		}
		if isChildrenParamType(p.Type) {
			c.childrenParams[p.Name] = true
			if p.Name == "children" {
				hasChildrenParam = true
			}
		}
	}

	c.recordLocalStringHandlers(comp.GoLogic)

	// Component wrapper struct implementing goxrt.Component
	fmt.Fprintf(&c.buf, "type %s struct {\n", structName)
	c.buf.WriteString("\tCtx    *goxrt.Context\n")
	c.buf.WriteString("\trender func(__w io.Writer) error\n")
	if hasChildrenParam {
		c.buf.WriteString("\tsetChildren func(goxrt.Children)\n")
	}
	c.buf.WriteString("}\n\n")

	fmt.Fprintf(&c.buf, "func (c *%s) Render(w io.Writer) error {\n", structName)
	c.buf.WriteString("\treturn c.render(w)\n")
	c.buf.WriteString("}\n\n")

	if hasChildrenParam {
		fmt.Fprintf(&c.buf, "func (c *%s) SetChildren(ch goxrt.Children) {\n", structName)
		c.buf.WriteString("\tif c.setChildren != nil {\n")
		c.buf.WriteString("\t\tc.setChildren(ch)\n")
		c.buf.WriteString("\t}\n")
		c.buf.WriteString("}\n\n")
	}

	if css := c.collectCSS(comp); css != "" {
		fmt.Fprintf(&c.buf, "func (c *%s) Styles() string {\n", structName)
		fmt.Fprintf(&c.buf, "\treturn %q\n", css)
		c.buf.WriteString("}\n\n")
	}

	// Constructor signature: NewTaskBoard(ctx *goxrt.Context, projectID int) *TaskBoardComponent
	hasRuntimeImp := c.hasRuntimeImport()
	c.beginLine(&c.buf, comp.Line, comp.Line)
	fmt.Fprintf(&c.buf, "func %s(ctx *goxrt.Context", ctorName)
	for _, p := range comp.Params {
		name := p.Name
		if name == "ctx" && isContextParamType(p.Type) {
			name = "_" // The same context is already the first parameter
		}
		typ := p.Type
		if strings.TrimSpace(typ) == "runtime.Children" && !hasRuntimeImp {
			typ = "goxrt.Children"
		}
		fmt.Fprintf(&c.buf, ", %s %s", name, typ)
	}
	fmt.Fprintf(&c.buf, ") *%s {\n", structName)
	c.endLine(&c.buf, comp.Line)
	c.buf.WriteString("\tif ctx == nil {\n")
	c.buf.WriteString("\t\tctx = goxrt.NewContext()\n")
	c.buf.WriteString("\t}\n")
	fmt.Fprintf(&c.buf, "\tcomp := &%s{Ctx: ctx}\n\n", structName)
	if hasChildrenParam {
		c.buf.WriteString("\tcomp.setChildren = func(ch goxrt.Children) { children = ch }\n\n")
	}

	c.intentComponent = comp.Name
	c.intentFuncs = make(map[string]string)
	c.flowActions = make(map[string]map[string]intentAction)
	for _, fl := range comp.Flows {
		if !fl.Derived {
			c.flowActions[fl.Name] = c.actionFactories[strings.TrimSpace(fl.Expr)]
		}
	}

	c.stateNames = make(map[string]bool, len(comp.States))
	c.boolStates = make(map[string]bool, len(comp.States))
	c.numericStates = make(map[string]string)
	for _, st := range comp.States {
		c.stateNames[st.Name] = true
		switch t := bindStateType(st, comp.Params); t {
		case "bool":
			c.boolStates[st.Name] = true
		case "int", "int64", "float64":
			c.numericStates[st.Name] = t
		}
	}

	// Pre-render the main view into a buffer so we discover child components and event handlers
	var viewBuf bytes.Buffer
	if element, ok := comp.View.(*parser.ElementNode); ok {
		if err := c.emitHTMLElement(&viewBuf, element, true, componentUsesClientEffects(comp)); err != nil {
			return err
		}
	} else if err := c.emitView(&viewBuf, comp.View); err != nil {
		return err
	}

	// Emit state declarations and Go logic.
	// Note: In a component, early returns may appear before state declarations (e.g. `tasks, err := db.GetTasks(...)`),
	// so we split GoLogic if needed or emit state declarations right before handlers.
	// To preserve exact user ordering when state depends on vars from GoLogic (like `state items = tasks`),
	// we emit the setup part of GoLogic, then state/derived declarations, then the remaining GoLogic.
	setupLogic, handlerLogic := splitLogicForStates(comp.GoLogic, comp.States, comp.Derived, comp.Flows)
	goLogicEnd := comp.GoLogicLine + strings.Count(comp.GoLogic, "\n")

	if setupLogic != "" {
		rewritten, err := c.rewriteGoLogic(setupLogic, comp)
		if err != nil {
			return err
		}
		c.beginLine(&c.buf, comp.GoLogicLine, goLogicEnd)
		c.buf.WriteString(rewritten)
		c.endLine(&c.buf, comp.GoLogicLine)
		c.buf.WriteString("\n\n")
	}

	for _, st := range comp.States {
		c.beginLine(&c.buf, st.Line, st.Line+strings.Count(st.Init, "\n"))
		if st.Type != "" {
			fmt.Fprintf(&c.buf, "\tvar %s %s = %s\n", st.Name, st.Type, st.Init)
		} else {
			fmt.Fprintf(&c.buf, "\t%s := %s\n", st.Name, st.Init)
		}
		fmt.Fprintf(&c.buf, "\t_ = %s\n", st.Name)
		c.endLine(&c.buf, st.Line)
	}
	if len(comp.States) > 0 {
		c.buf.WriteByte('\n')
	}

	for _, fl := range comp.Flows {
		c.beginLine(&c.buf, fl.Line, fl.Line+strings.Count(fl.Expr, "\n"))
		if fl.Derived {
			fmt.Fprintf(&c.buf, "\t__flow_%s := (%s).Use(ctx)\n", fl.Name, fl.Expr)
			fmt.Fprintf(&c.buf, "\t%s := __flow_%s.Data\n", fl.Name, fl.Name)
			fmt.Fprintf(&c.buf, "\t_ = %s\n", fl.Name)
		} else {
			fmt.Fprintf(&c.buf, "\t%s := (%s).Use(ctx)\n", fl.Name, fl.Expr)
			fmt.Fprintf(&c.buf, "\t_ = %s\n", fl.Name)
		}
		c.endLine(&c.buf, fl.Line)
	}
	if len(comp.Flows) > 0 {
		c.buf.WriteByte('\n')
	}

	for _, d := range comp.Derived {
		c.beginLine(&c.buf, d.Line, d.Line+strings.Count(d.Expr, "\n"))
		names := d.AllNames()
		lhs := strings.Join(names, ", ")
		if d.Type != "" {
			fmt.Fprintf(&c.buf, "\tvar %s %s = %s\n", lhs, d.Type, d.Expr)
		} else {
			fmt.Fprintf(&c.buf, "\t%s := %s\n", lhs, d.Expr)
		}
		for _, n := range names {
			if n != "_" {
				fmt.Fprintf(&c.buf, "\t_ = %s\n", n)
			}
		}
		c.endLine(&c.buf, d.Line)
	}
	if len(comp.Derived) > 0 {
		c.buf.WriteByte('\n')
	}

	if handlerLogic != "" {
		rewritten, err := c.rewriteGoLogic(handlerLogic, comp)
		if err != nil {
			return err
		}
		c.beginLine(&c.buf, comp.GoLogicLine, goLogicEnd)
		c.buf.WriteString(rewritten)
		c.endLine(&c.buf, comp.GoLogicLine)
		c.buf.WriteString("\n\n")
	}

	// Emit main render closure
	c.buf.WriteString("\tcomp.render = func(__w io.Writer) error {\n")
	for _, fl := range comp.Flows {
		c.beginLine(&c.buf, fl.Line, fl.Line+strings.Count(fl.Expr, "\n"))
		if fl.Derived {
			fmt.Fprintf(&c.buf, "\t\t__flow_%s.Sync()\n", fl.Name)
			fmt.Fprintf(&c.buf, "\t\t%s = __flow_%s.Data\n", fl.Name, fl.Name)
		} else {
			fmt.Fprintf(&c.buf, "\t\t%s.Sync()\n", fl.Name)
		}
		c.endLine(&c.buf, fl.Line)
	}
	for _, d := range comp.Derived {
		c.beginLine(&c.buf, d.Line, d.Line+strings.Count(d.Expr, "\n"))
		fmt.Fprintf(&c.buf, "\t\t%s = %s\n", strings.Join(d.AllNames(), ", "), d.Expr)
		c.endLine(&c.buf, d.Line)
	}
	if c.childCounter > 0 {
		c.buf.WriteString("\t\t__childSeq := 0\n")
		c.buf.WriteString("\t\t_ = __childSeq\n")
	}
	c.buf.Write(viewBuf.Bytes())
	c.buf.WriteString("\t\treturn nil\n")
	c.buf.WriteString("\t}\n")
	c.buf.WriteString("\treturn comp\n")
	c.buf.WriteString("}\n")
	funcs := make([]string, 0, len(c.intentFuncs))
	for js := range c.intentFuncs {
		funcs = append(funcs, js)
	}
	sort.Strings(funcs)
	for _, js := range funcs {
		fmt.Fprintf(&c.buf, "var %s = goxrt.RegisterFlowIntent(%q)\n", c.intentFuncs[js], js)
	}

	return nil
}

// binderSetter returns the Go func literal that parses client input into bound state `name`.
// Numeric setters ignore input that does not parse (e.g. "" or "-" while typing) and keep the last valid value.
func (c *compiler) binderSetter(name string) string {
	switch {
	case c.boolStates[name]:
		return fmt.Sprintf("func(v string) { %s = (v == \"true\") }", name)
	case c.numericStates[name] == "int":
		c.usesStrconv = true
		return fmt.Sprintf("func(v string) { if __n, __err := strconv.Atoi(v); __err == nil { %s = __n } }", name)
	case c.numericStates[name] == "int64":
		c.usesStrconv = true
		return fmt.Sprintf("func(v string) { if __n, __err := strconv.ParseInt(v, 10, 64); __err == nil { %s = __n } }", name)
	case c.numericStates[name] == "float64":
		c.usesStrconv = true
		c.usesMath = true
		return fmt.Sprintf("func(v string) { if __f, __err := strconv.ParseFloat(v, 64); __err == nil && !math.IsNaN(__f) && !math.IsInf(__f, 0) { %s = __f } }", name)
	default:
		return fmt.Sprintf("func(v string) { %s = v }", name)
	}
}

func (c *compiler) collectCSS(comp *parser.Component) string {
	var parts []string
	// 1. Imported global .css files via `from "<alias>" use "<file>.css"`
	for _, full := range c.resolvedCSSFiles {
		if data, err := os.ReadFile(full); err == nil {
			if s := strings.TrimSpace(string(data)); s != "" {
				parts = append(parts, s)
			}
		}
	}
	// 2. Top-level @style(...) blocks
	for _, sb := range c.file.Styles {
		if sb.CSS != "" {
			parts = append(parts, sb.CSS)
		}
	}
	// 3. Component-level @style(...) blocks
	for _, sb := range comp.Styles {
		if sb.CSS != "" {
			parts = append(parts, sb.CSS)
		}
	}
	return strings.Join(parts, "\n\n")
}

// bindStateType prefers the declared state type, then infers it from a direct
// component parameter reference, a literal, or a numeric conversion.
func bindStateType(st parser.StateDecl, params []parser.Param) string {
	if t := strings.TrimSpace(st.Type); t != "" {
		return t
	}
	initVal := strings.TrimSpace(st.Init)
	if token.IsIdentifier(initVal) {
		for _, p := range params {
			if p.Name == initVal {
				return strings.TrimSpace(p.Type)
			}
		}
		if initVal == "true" || initVal == "false" {
			return "bool"
		}
		return ""
	}
	expr, err := goparser.ParseExpr(initVal)
	if err != nil {
		return ""
	}
	if u, ok := expr.(*ast.UnaryExpr); ok && (u.Op == token.SUB || u.Op == token.ADD) {
		expr = u.X
	}
	switch e := expr.(type) {
	case *ast.BasicLit:
		switch e.Kind {
		case token.INT:
			return "int"
		case token.FLOAT:
			return "float64"
		}
	case *ast.CallExpr:
		if id, ok := e.Fun.(*ast.Ident); ok && len(e.Args) == 1 {
			switch id.Name {
			case "int", "int64", "float64":
				return id.Name
			}
		}
	}
	return ""
}

// splitLogicForStates separates initial server-loading statements (which state/derived initializers may reference)
// from handler closures and statements that reference reactive state/derived variables.
func splitLogicForStates(goLogic string, states []parser.StateDecl, derived []parser.DerivedDecl, flows []parser.FlowDecl) (string, string) {
	if (len(states) == 0 && len(derived) == 0 && len(flows) == 0) || strings.TrimSpace(goLogic) == "" {
		return goLogic, ""
	}

	reactiveNames := make(map[string]bool, len(states)+len(derived)+len(flows))
	for _, st := range states {
		reactiveNames[st.Name] = true
	}
	for _, d := range derived {
		for _, n := range d.AllNames() {
			if n != "_" {
				reactiveNames[n] = true
			}
		}
	}
	for _, fl := range flows {
		reactiveNames[fl.Name] = true
	}

	lines := strings.Split(goLogic, "\n")
	splitIdx := len(lines)
	braceDepth := 0

	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		// Find the first top-level statement that references any reactive variable, also inside
		// a block it opens, such as go func() { ... }() or for { ... }.
		if braceDepth == 0 {
			if countNetBraces(line) > 0 {
				if blockReferencesAny(lines, i, reactiveNames) {
					splitIdx = i
					break
				}
			} else if referencesAnyIdent(trimmed, reactiveNames) {
				splitIdx = i
				break
			}
		}
		braceDepth += countNetBraces(line)
	}

	setup := strings.TrimSpace(strings.Join(lines[:splitIdx], "\n"))
	rest := strings.TrimSpace(strings.Join(lines[splitIdx:], "\n"))
	return setup, rest
}

func blockReferencesAny(lines []string, start int, idents map[string]bool) bool {
	depth := 0
	for j := start; j < len(lines); j++ {
		if referencesAnyIdent(strings.TrimSpace(lines[j]), idents) {
			return true
		}
		depth += countNetBraces(lines[j])
		if depth <= 0 {
			break
		}
	}
	return false
}

func referencesAnyIdent(line string, idents map[string]bool) bool {
	if strings.HasPrefix(line, "//") {
		return false
	}
	for name := range idents {
		idx := strings.Index(line, name)
		for idx != -1 {
			beforeOK := idx == 0 || !isIdentChar(line[idx-1])
			afterIdx := idx + len(name)
			afterOK := afterIdx == len(line) || !isIdentChar(line[afterIdx])
			if beforeOK && afterOK {
				return true
			}
			next := strings.Index(line[afterIdx:], name)
			if next == -1 {
				break
			}
			idx = afterIdx + next
		}
	}
	return false
}

func countNetBraces(line string) int {
	n := 0
	inStr := byte(0)
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if inStr != 0 {
			if ch == '\\' && inStr != '`' {
				i++
				continue
			}
			if ch == inStr {
				inStr = 0
			}
			continue
		}
		if ch == '/' && i+1 < len(line) && line[i+1] == '/' {
			break
		}
		if ch == '"' || ch == '\'' || ch == '`' {
			inStr = ch
			continue
		}
		if ch == '{' {
			n++
		} else if ch == '}' {
			n--
		}
	}
	return n
}

// rewriteGoLogic replaces `__gox_js_N__` and `return __gox_early_N__` placeholders with real Go code.
func (c *compiler) rewriteGoLogic(logic string, comp *parser.Component) (string, error) {
	out := logic

	// Replace @js(...) placeholders
	for _, js := range comp.JSCalls {
		if js.InlineClient {
			continue
		}
		placeholder := fmt.Sprintf("__gox_js_%d__", js.ID)
		if !strings.Contains(out, placeholder) {
			continue
		}
		varsMap := buildVarsMap(js.InjectedVars)
		var repl string
		if js.HasReturn {
			retType := js.ReturnType
			if retType == "" {
				retType = "any"
			}
			repl = fmt.Sprintf("goxrt.EvalJS[%s](ctx, %q, %s)", retType, js.Code, varsMap)
		} else {
			repl = fmt.Sprintf("ctx.ExecJS(%q, %s)", js.Code, varsMap)
		}
		out = strings.ReplaceAll(out, placeholder, repl)
	}

	// Replace early return JSX placeholders
	for _, er := range comp.EarlyReturns {
		placeholder := fmt.Sprintf("return __gox_early_%d__", er.ID)
		if !strings.Contains(out, placeholder) {
			continue
		}
		var erBuf bytes.Buffer
		erBuf.WriteString("comp.render = func(__w io.Writer) error {\n")
		if err := c.emitView(&erBuf, er.View); err != nil {
			return "", err
		}
		erBuf.WriteString("return nil\n}\nreturn comp")
		out = strings.ReplaceAll(out, placeholder, erBuf.String())
	}

	return out, nil
}

func buildVarsMap(vars []string) string {
	if len(vars) == 0 {
		return "nil"
	}
	var parts []string
	for _, v := range vars {
		parts = append(parts, fmt.Sprintf("%q: %s", v, v))
	}
	return "map[string]any{" + strings.Join(parts, ", ") + "}"
}

// componentUsesClientEffects reports whether the component source can register a
// browser effect in its own scope, including render-time calls that happen after
// the root opening tag has already been written.
func componentUsesClientEffects(comp *parser.Component) bool {
	return goCodeUsesClientEffects(comp.GoLogic) || viewUsesClientEffects(comp.View)
}

func viewUsesClientEffects(node parser.Node) bool {
	switch n := node.(type) {
	case *parser.ElementNode:
		for _, attr := range n.Attrs {
			if attr.Kind == parser.AttrExpr && goCodeUsesClientEffects(attr.Value) {
				return true
			}
		}
		for _, ch := range n.Children {
			if viewUsesClientEffects(ch) {
				return true
			}
		}
	case *parser.ExprNode:
		return goCodeUsesClientEffects(n.Expr)
	case *parser.GoBlockNode:
		for _, seg := range n.Segments {
			if seg.Code != "" && goCodeUsesClientEffects(seg.Code) {
				return true
			}
			if seg.Element != nil && viewUsesClientEffects(seg.Element) {
				return true
			}
		}
	}
	return false
}

func goCodeUsesClientEffects(code string) bool {
	if !strings.Contains(code, "ClientEffect") {
		return false
	}
	clean := stripGoForEffectScan(code)
	return containsGoIdent(clean, "ClientEffect") || containsGoIdent(clean, "ClientEffectKey")
}

func containsGoIdent(s, name string) bool {
	offset := 0
	for {
		idx := strings.Index(s[offset:], name)
		if idx < 0 {
			return false
		}
		idx += offset
		after := idx + len(name)
		if (idx == 0 || !isIdentChar(s[idx-1])) && (after == len(s) || !isIdentChar(s[after])) {
			return true
		}
		offset = after
	}
}

func stripGoForEffectScan(code string) string {
	var b strings.Builder
	b.Grow(len(code))
	for i := 0; i < len(code); i++ {
		ch := code[i]
		switch {
		case ch == '/' && i+1 < len(code) && code[i+1] == '/':
			for i < len(code) && code[i] != '\n' {
				i++
			}
			b.WriteByte('\n')
		case ch == '/' && i+1 < len(code) && code[i+1] == '*':
			i += 2
			for i+1 < len(code) && !(code[i] == '*' && code[i+1] == '/') {
				i++
			}
			i++
			b.WriteByte(' ')
		case ch == '"' || ch == '\'':
			q := ch
			i++
			for i < len(code) {
				if code[i] == '\\' {
					i += 2
					continue
				}
				if code[i] == q {
					break
				}
				i++
			}
			b.WriteByte(' ')
		case ch == '`':
			i++
			for i < len(code) && code[i] != '`' {
				i++
			}
			b.WriteByte(' ')
		default:
			b.WriteByte(ch)
		}
	}
	return b.String()
}
