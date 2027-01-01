package vex

import (
	"bytes"
	"fmt"
	"go/ast"
	goparser "go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"github.com/govex-go/govex/internal/diag"
	"github.com/govex-go/govex/internal/parser"
)

func (c *compiler) emitView(w *bytes.Buffer, node parser.Node) error {
	switch n := node.(type) {
	case *parser.ElementNode:
		return c.emitElement(w, n)
	case *parser.TextNode:
		fmt.Fprintf(w, "\t\tif _, err := io.WriteString(__w, %q); err != nil { return err }\n", n.Text)
		return nil
	case *parser.ExprNode:
		expr := translateExpr(n.Expr)
		trimmedExpr := strings.TrimSpace(expr)
		if c.childrenParams[trimmedExpr] {
			c.beginLine(w, n.Line, n.Line+strings.Count(n.Expr, "\n"))
			fmt.Fprintf(w, "\t\tif err := goxrt.RenderChildren(__w, %s); err != nil { return err }\n", expr)
			c.endLine(w, n.Line)
			return nil
		}
		if len(trimmedExpr) >= 2 && trimmedExpr[0] == '<' && (trimmedExpr[1] == '>' || (trimmedExpr[1] >= 'a' && trimmedExpr[1] <= 'z') || (trimmedExpr[1] >= 'A' && trimmedExpr[1] <= 'Z')) {
			return diag.Diagnostic{
				File:     c.diagFile(),
				Line:     n.Line,
				Code:     "E039",
				Severity: diag.Error,
				Message:  fmt.Sprintf("JSX element %s inside {...} is not a Go expression", trimmedExpr),
				Hints:    []string{"move JSX out of {...} or wrap control flow in @go(...)"},
			}
		}
		c.beginLine(w, n.Line, n.Line+strings.Count(n.Expr, "\n"))
		fmt.Fprintf(w, "\t\tif err := goxrt.WriteEscaped(__w, %s); err != nil { return err }\n", expr)
		c.endLine(w, n.Line)
		return nil
	case *parser.GoBlockNode:
		if err := c.validateGoBlock(n); err != nil {
			return err
		}
		curLine := n.Line
		for _, seg := range n.Segments {
			if seg.Element != nil {
				if err := c.emitElement(w, seg.Element); err != nil {
					return err
				}
				if seg.Element.EndLine > curLine {
					curLine = seg.Element.EndLine
				} else if seg.Element.Line > curLine {
					curLine = seg.Element.Line
				}
			} else if seg.Code != "" {
				newlines := strings.Count(seg.Code, "\n")
				hasCode := strings.TrimSpace(seg.Code) != ""
				if hasCode {
					c.beginLine(w, curLine, curLine+newlines)
				}
				w.WriteString(seg.Code)
				if !strings.HasSuffix(seg.Code, "\n") {
					w.WriteByte('\n')
				}
				if hasCode {
					c.endLine(w, curLine)
				}
				curLine += newlines
			}
		}
		return nil
	default:
		return fmt.Errorf("vex: unsupported AST node %T", node)
	}
}

func (c *compiler) validateGoBlock(gb *parser.GoBlockNode) error {
	var src strings.Builder
	src.WriteString("package p\nfunc _() {\n")
	for _, seg := range gb.Segments {
		if seg.Element != nil {
			src.WriteString("_ = 0;\n")
		} else {
			src.WriteString(seg.Code)
			if !strings.HasSuffix(seg.Code, "\n") {
				src.WriteByte('\n')
			}
		}
	}
	src.WriteString("}\n")

	fset := token.NewFileSet()
	f, err := goparser.ParseFile(fset, "", src.String(), 0)
	if err != nil {
		return nil // Let Go compiler report syntax errors if malformed
	}
	var bad bool
	ast.Inspect(f, func(n ast.Node) bool {
		if bad {
			return false
		}
		es, ok := n.(*ast.ExprStmt)
		if !ok {
			return true
		}
		if _, isCall := ast.Unparen(es.X).(*ast.CallExpr); !isCall {
			bad = true
			return false
		}
		return true
	})
	if bad {
		return diag.Diagnostic{
			File:     c.diagFile(),
			Line:     gb.Line,
			Code:     "E038",
			Severity: diag.Error,
			Message:  "bare text or {expr} inside @go(...) is not rendered",
			Hints:    []string{"wrap it in an HTML element (e.g. <span>...</span>) or use {expr} outside @go(...)"},
		}
	}
	return nil
}

func (c *compiler) emitElement(w *bytes.Buffer, el *parser.ElementNode) error {
	return c.emitHTMLElement(w, el, false, false)
}

func (c *compiler) emitHTMLElement(w *bytes.Buffer, el *parser.ElementNode, componentRoot, effectRootAlways bool) error {
	if el.Tag == "" && !el.IsComponent {
		for _, ch := range el.Children {
			if err := c.emitView(w, ch); err != nil {
				return err
			}
		}
		return nil
	}
	if el.IsComponent {
		return c.emitChildComponent(w, el)
	}

	fmt.Fprintf(w, "\t\tif _, err := io.WriteString(__w, %q); err != nil { return err }\n", "<"+el.Tag)
	if componentRoot {
		rootExpr := "ctx.EffectRoot()"
		if effectRootAlways {
			rootExpr = "ctx.EffectScope()"
		}
		w.WriteString("\t\tif __root := " + rootExpr + "; __root != \"\" { if err := goxrt.WriteAttr(__w, \"data-gox-effect-root\", __root); err != nil { return err } }\n")
	}

	if len(c.flowActions) > 0 && len(el.Children) == 1 {
		if expr, ok := el.Children[0].(*parser.ExprNode); ok {
			switch el.Tag {
			case "script", "style", "title", "textarea", "option":
			default:
				c.emitFlowText(w, expr.Expr)
			}
		}
	}

	var hasDynStyle bool
	var styleAttr parser.Attr
	var classAttr parser.Attr
	var styleExpr string
	classExpr := `""`
	for _, attr := range el.Attrs {
		if attr.Name == "style" && attr.Kind == parser.AttrExpr {
			hasDynStyle = true
			styleAttr = attr
			styleExpr = translateExpr(attr.Value)
		}
	}
	if hasDynStyle {
		for _, attr := range el.Attrs {
			if attr.Name == "style" && attr.Kind == parser.AttrExpr {
				continue
			}
			if attr.Name == "class" {
				switch attr.Kind {
				case parser.AttrString:
					classExpr = fmt.Sprintf("%q", attr.Value)
					continue
				case parser.AttrExpr:
					classAttr = attr
					classExpr = translateExpr(attr.Value)
					continue
				}
			}
			if err := c.emitAttr(w, attr); err != nil {
				return err
			}
		}
		startLine := styleAttr.Line
		endLine := styleAttr.Line + strings.Count(styleAttr.Value, "\n")
		var spans []LineSpan
		if classAttr.Line > 0 && classAttr.Line != styleAttr.Line {
			if classAttr.Line < startLine {
				startLine = classAttr.Line
			}
			if classEnd := classAttr.Line + strings.Count(classAttr.Value, "\n"); classEnd > endLine {
				endLine = classEnd
			}
			spans = []LineSpan{
				{Snippet: classExpr, Line: classAttr.Line},
				{Snippet: styleExpr, Line: styleAttr.Line},
			}
		}
		c.beginLine(w, startLine, endLine, spans...)
		fmt.Fprintf(w, "\t\tif err := goxrt.WriteClassAndStyle(__w, ctx, %s, %s); err != nil { return err }\n", classExpr, styleExpr)
		c.endLine(w, startLine)
	} else {
		prevInTextarea := c.inTextareaBind
		c.inTextareaBind = strings.EqualFold(el.Tag, "textarea")
		for _, attr := range el.Attrs {
			if err := c.emitAttr(w, attr); err != nil {
				c.inTextareaBind = prevInTextarea
				return err
			}
		}
		c.inTextareaBind = prevInTextarea
	}

	if el.SelfClosing && isHTMLVoidElement(el.Tag) {
		w.WriteString("\t\tif _, err := io.WriteString(__w, \" />\"); err != nil { return err }\n")
		return nil
	}

	w.WriteString("\t\tif _, err := io.WriteString(__w, \">\"); err != nil { return err }\n")
	if strings.EqualFold(el.Tag, "textarea") && len(el.Children) == 0 {
		for _, attr := range el.Attrs {
			if attr.Kind == parser.AttrExpr {
				if isBind, _, _, err := parseBindAttr(attr.Name); isBind && err == nil {
					varName := strings.TrimSpace(attr.Value)
					if !c.boolStates[varName] {
						fmt.Fprintf(w, "\t\tif err := goxrt.WriteEscaped(__w, %s); err != nil { return err }\n", varName)
					}
					break
				}
			}
		}
	}
	for _, ch := range el.Children {
		if err := c.emitView(w, ch); err != nil {
			return err
		}
	}
	fmt.Fprintf(w, "\t\tif _, err := io.WriteString(__w, %q); err != nil { return err }\n", "</"+el.Tag+">")
	return nil
}

func isHTMLVoidElement(tag string) bool {
	switch strings.ToLower(tag) {
	case "area", "base", "br", "col", "embed", "hr", "img", "input", "link", "meta", "param", "source", "track", "wbr":
		return true
	default:
		return false
	}
}

// emitChildComponent renders a child GoX component tag like `<Header title="..." />`, `<ui.Header ... />`,
// or built-in `<router.Link>` / `<router.Outlet />` components.
// firstContentLine finds the first child that would show something, and its line.
func firstContentLine(children []parser.Node) (line int, ok bool) {
	for _, ch := range children {
		switch n := ch.(type) {
		case *parser.TextNode:
			if strings.TrimSpace(n.Text) != "" {
				return n.Line, true
			}
		case *parser.ExprNode:
			if strings.TrimSpace(n.Expr) != "" {
				return n.Line, true
			}
		case *parser.GoBlockNode:
			return n.Line, true
		case *parser.ElementNode:
			return n.Line, true
		}
	}
	return 0, false
}

func (c *compiler) emitChildComponent(w *bytes.Buffer, el *parser.ElementNode) error {
	if c.routerImportAlias != "" {
		if el.Tag == c.routerImportAlias+".Outlet" {
			c.usesRouter = true
			c.beginLine(w, el.Line, el.Line)
			fmt.Fprintf(w, "\t\tif err := %s.NewOutlet(ctx).Render(__w); err != nil { return err }\n", c.routerPkg())
			c.endLine(w, el.Line)
			return nil
		}
		if el.Tag == c.routerImportAlias+".Link" {
			return c.emitRouterLink(w, el)
		}
	}

	ctor := ""
	var targetParams []parser.Param
	if mapped, ok := c.compSymbols[el.Tag]; ok {
		ctor = mapped
		targetParams = c.compParams[el.Tag]
	} else if dotIdx := strings.IndexByte(el.Tag, '.'); dotIdx != -1 {
		ns := el.Tag[:dotIdx]
		sym := el.Tag[dotIdx+1:]
		if modInfo, ok := c.nsModules[ns]; ok {
			compInfo, exists := modInfo.Components[sym]
			if !exists || !compInfo.Exported {
				var hints []string
				if exists && !compInfo.Exported {
					hints = append(hints, fmt.Sprintf("add \"export\" before \"component %s\" (%s:%d)", sym, filepath.Base(compInfo.File), compInfo.Line))
				}
				return diag.Diagnostic{
					File:     c.diagFile(),
					Line:     el.Line,
					Code:     "E031",
					Severity: diag.Error,
					Message:  fmt.Sprintf("%q is not exported by module %q", sym, ns),
					Hints:    hints,
				}
			}
			if surf, isEncap := c.nsEncapSurfaces[ns]; isEncap {
				expSym := surf.Components[sym]
				goAlias := c.ensureEncapSymbolImport(ns, surf, expSym)
				ctor = goAlias + ".New" + expSym.OrigName
				targetParams = expSym.Params
			} else {
				ctor = ns + ".New" + sym
				targetParams = compInfo.Params
			}
		}
	}

	if ctor != "" {
		hasChildrenSlot := false
		for _, p := range targetParams {
			if p.Name == "children" && isChildrenParamType(p.Type) {
				hasChildrenSlot = true
				break
			}
		}
		childExpr := ""
		if line, ok := firstContentLine(el.Children); ok {
			if !hasChildrenSlot {
				if line == 0 {
					line = el.Line
				}
				return diag.Diagnostic{
					File:     c.diagFile(),
					Line:     line,
					Code:     "E034",
					Severity: diag.Error,
					Message:  fmt.Sprintf("component %q cannot show content placed inside it", el.Tag),
					Hints:    []string{fmt.Sprintf("pass the content as a parameter, such as <%s title=\"...\" />, add \"children runtime.Children\" to %s, or move it out of <%s>", el.Tag, el.Tag, el.Tag)},
				}
			}
			c.usesIO = true
			var childBuf bytes.Buffer
			childBuf.WriteString("func(__w io.Writer) error {\n")
			for _, ch := range el.Children {
				if err := c.emitView(&childBuf, ch); err != nil {
					return err
				}
			}
			childBuf.WriteString("\t\t\treturn nil\n\t\t}")
			childExpr = childBuf.String()
		}
		c.childCounter++
		var propArgs []string
		var propNames []string
		attrByName := make(map[string]string)
		keyExpr := ""
		onServer := false
		maxLine := el.Line
		var spans []LineSpan
		for _, attr := range el.Attrs {
			if attr.Line > maxLine {
				maxLine = attr.Line
			}
			// <Comp server /> keeps this instance on the server even with --client-js,
			// unless the component has a parameter of that name.
			if attr.Name == "server" && attr.Kind == parser.AttrBool && !hasParam(targetParams, "server") {
				onServer = true
				continue
			}
			if attr.Name == "key" {
				if attr.Kind == parser.AttrString {
					keyExpr = fmt.Sprintf("%q", el.Tag+":"+attr.Value)
				} else if attr.Kind == parser.AttrExpr {
					c.usesFmt = true
					rawVal := translateExpr(attr.Value)
					keyExpr = fmt.Sprintf("fmt.Sprintf(%q, %s)", el.Tag+":%v", rawVal)
					recordAttrSpan(&spans, &maxLine, el.Line, attr.Line, rawVal, attr.Value)
				}
				continue
			}
			var expr string
			switch attr.Kind {
			case parser.AttrString:
				expr = fmt.Sprintf("%q", attr.Value)
			case parser.AttrExpr:
				raw := strings.TrimSpace(attr.Value)
				if strings.HasPrefix(raw, "@js(") {
					return diag.Diagnostic{
						File:     c.diagFile(),
						Line:     el.Line,
						Code:     "E044",
						Severity: diag.Error,
						Message:  fmt.Sprintf("client-only @js(...) directive cannot be passed to component prop %q on <%s>", attr.Name, el.Tag),
						Hints:    []string{"use @js(...) on a native HTML element (e.g. <button onClick={@js(...)}>), or pass a Go function"},
					}
				}
				if fnExpr, ok := translateArrowPropForAttr(attr.Name, raw); ok {
					expr = fnExpr
				} else {
					expr = translateExpr(attr.Value)
				}
				recordAttrSpan(&spans, &maxLine, el.Line, attr.Line, expr, attr.Value)
			case parser.AttrBool:
				expr = "true"
			case parser.AttrJS:
				return diag.Diagnostic{
					File:     c.diagFile(),
					Line:     el.Line,
					Code:     "E044",
					Severity: diag.Error,
					Message:  fmt.Sprintf("client-only @js(...) directive cannot be passed to component prop %q on <%s>", attr.Name, el.Tag),
					Hints:    []string{"use @js(...) on a native HTML element (e.g. <button onClick={@js(...)}>), or pass a Go function"},
				}
			}
			propArgs = append(propArgs, expr)
			propNames = append(propNames, attr.Name)
			attrByName[attr.Name] = expr
		}
		if keyExpr == "" {
			w.WriteString("\t\t__childSeq++\n")
			c.usesFmt = true
			keyExpr = fmt.Sprintf("fmt.Sprintf(%q, __childSeq)", el.Tag+":#%d")
		}
		allArgs := []string{"ctx"}
		var sigArgs []string
		childrenArg := ""
		if len(targetParams) > 0 {
			// Attributes that name a parameter are consumed by that parameter;
			// only the remaining values may fill params by position.
			paramNames := make(map[string]bool, len(targetParams))
			for _, p := range targetParams {
				paramNames[p.Name] = true
			}
			consumed := make([]bool, len(propArgs))
			for i, name := range propNames {
				if paramNames[name] {
					consumed[i] = true
				}
			}
			propIdx := 0
			for _, p := range targetParams {
				if c.isNavParamType(p.Type) {
					if explicit, ok := attrByName[p.Name]; ok {
						allArgs = append(allArgs, explicit)
						sigArgs = append(sigArgs, explicit)
					} else {
						c.usesRouter = true
						allArgs = append(allArgs, c.routerPkg()+".Use(ctx)")
					}
					continue
				}
				if p.Name == "children" && isChildrenParamType(p.Type) {
					val := attrByName[p.Name]
					if val == "" {
						val = childExpr
					}
					if val == "" && p.Default != "" {
						val = translateExpr(p.Default)
					}
					if val == "" {
						val = "nil"
					}
					childrenArg = val
					allArgs = append(allArgs, val)
					continue
				}
				if explicit, ok := attrByName[p.Name]; ok {
					allArgs = append(allArgs, explicit)
					sigArgs = append(sigArgs, explicit)
					continue
				}
				if isContextParamType(p.Type) {
					allArgs = append(allArgs, "ctx")
					continue
				}
				for propIdx < len(propArgs) && consumed[propIdx] {
					propIdx++
				}
				if propIdx >= len(propArgs) {
					if p.Default != "" {
						value := translateExpr(p.Default)
						allArgs = append(allArgs, value)
						sigArgs = append(sigArgs, value)
						continue
					}
					return diag.Diagnostic{
						File:     c.diagFile(),
						Line:     el.Line,
						Code:     "E033",
						Severity: diag.Error,
						Message:  fmt.Sprintf("missing value for parameter %q of component %q", p.Name, el.Tag),
						Hints:    []string{fmt.Sprintf("pass %s=\"...\" on <%s>", p.Name, el.Tag)},
					}
				}
				allArgs = append(allArgs, propArgs[propIdx])
				sigArgs = append(sigArgs, propArgs[propIdx])
				consumed[propIdx] = true
				propIdx++
			}
		} else {
			allArgs = append(allArgs, propArgs...)
			sigArgs = append(sigArgs, propArgs...)
		}
		sigExpr := "goxrt.PropsSig(" + strings.Join(sigArgs, ", ") + ")"
		c.beginLine(w, el.Line, maxLine, spans...)
		if hasChildrenSlot {
			fmt.Fprintf(w, "\t\tif err := ctx.RenderChildWithChildren(__w, %s, %s, %s, func() goxrt.Component { return %s(%s) }); err != nil { return err }\n",
				keyExpr, sigExpr, childrenArg, ctor, strings.Join(allArgs, ", "))
			c.endLine(w, el.Line)
			return nil
		}
		if onServer {
			fmt.Fprintf(w, "\t\tif err := ctx.RenderChildOnServer(__w, %s, %s, func() goxrt.Component { return %s(%s) }); err != nil { return err }\n",
				keyExpr, sigExpr, ctor, strings.Join(allArgs, ", "))
			c.endLine(w, el.Line)
			return nil
		}
		if len(allArgs) > 1 {
			// The values go to the browser too, for a component that runs there. Like the
			// signature, they are evaluated again.
			fmt.Fprintf(w, "\t\tif err := ctx.RenderChildProps(__w, %s, %s, func() (goxrt.Component, []any) { return %s(%s), []any{%s} }); err != nil { return err }\n",
				keyExpr, sigExpr, ctor, strings.Join(allArgs, ", "), strings.Join(allArgs[1:], ", "))
			c.endLine(w, el.Line)
			return nil
		}
		fmt.Fprintf(w, "\t\tif err := ctx.RenderChild(__w, %s, %s, func() goxrt.Component { return %s(%s) }); err != nil { return err }\n",
			keyExpr, sigExpr, ctor, strings.Join(allArgs, ", "))
		c.endLine(w, el.Line)
		return nil
	}

	if c.opts.ModFile != nil || c.opts.GenModule != "" {
		return diag.Diagnostic{
			File:     c.diagFile(),
			Line:     el.Line,
			Code:     "E037",
			Severity: diag.Error,
			Message:  fmt.Sprintf("unknown component %q", el.Tag),
			Hints:    []string{fmt.Sprintf("define component %s in this module or import it with `from \"...\" use { %s }`", el.Tag, el.Tag)},
		}
	}

	fmt.Fprintf(w, "\t\tif _, err := io.WriteString(__w, %q); err != nil { return err }\n", fmt.Sprintf(`<div data-gox-component=%q`, el.Tag))
	for _, attr := range el.Attrs {
		if err := c.emitAttr(w, attr); err != nil {
			return err
		}
	}
	w.WriteString("\t\tif _, err := io.WriteString(__w, \">\"); err != nil { return err }\n")
	if strings.EqualFold(el.Tag, "textarea") && len(el.Children) == 0 {
		for _, attr := range el.Attrs {
			if attr.Kind == parser.AttrExpr {
				if isBind, _, _, err := parseBindAttr(attr.Name); isBind && err == nil {
					varName := strings.TrimSpace(attr.Value)
					if !c.boolStates[varName] {
						fmt.Fprintf(w, "\t\tif err := goxrt.WriteEscaped(__w, %s); err != nil { return err }\n", varName)
					}
					break
				}
			}
		}
	}
	for _, ch := range el.Children {
		if err := c.emitView(w, ch); err != nil {
			return err
		}
	}
	w.WriteString("\t\tif _, err := io.WriteString(__w, \"</div>\"); err != nil { return err }\n")
	return nil
}

func (c *compiler) emitAttr(w *bytes.Buffer, attr parser.Attr) error {
	switch attr.Kind {
	case parser.AttrBool:
		if attr.Name == "trackPointer" {
			fmt.Fprintf(w, "\t\tif err := goxrt.WriteAttr(__w, \"data-gox-pointer\", \"1\"); err != nil { return err }\n")
			return nil
		}
		fmt.Fprintf(w, "\t\tif _, err := io.WriteString(__w, %q); err != nil { return err }\n", " "+attr.Name)
		return nil

	case parser.AttrString:
		if strings.EqualFold(attr.Name, "upload:to") {
			fmt.Fprintf(w, "\t\tif err := goxrt.WriteAttr(__w, \"data-gox-upload-to\", %q); err != nil { return err }\n", attr.Value)
			return nil
		}
		// Preserve explicit empty ARIA literals; WriteAttr omits empty expressions.
		if attr.Value == "" && strings.HasPrefix(strings.ToLower(attr.Name), "aria-") {
			fmt.Fprintf(w, "\t\tif _, err := io.WriteString(__w, %q); err != nil { return err }\n", " "+attr.Name+`=""`)
			return nil
		}
		fmt.Fprintf(w, "\t\tif err := goxrt.WriteAttr(__w, %q, %q); err != nil { return err }\n", attr.Name, attr.Value)
		return nil

	case parser.AttrJS:
		// Client-only event: e.g. onClick={@js(window.scrollTo(0, 0))} -> data-gox-js-click="window.scrollTo(0, 0)"
		eventName := strings.ToLower(strings.TrimPrefix(attr.Name, "on"))
		fmt.Fprintf(w, "\t\tif err := goxrt.WriteAttr(__w, %q, %q); err != nil { return err }\n", "data-gox-js-"+eventName, attr.Value)
		return nil

	case parser.AttrExpr:
		// Two-way form binding: buffered `bind={input}` or live debounced `bind:live={search}` / `bind:live:300={search}`
		if isBind, isLive, debounceMs, err := parseBindAttr(attr.Name); isBind {
			if err != nil {
				return diag.Diagnostic{
					File:     c.diagFile(),
					Line:     attr.Line,
					Code:     "E000",
					Severity: diag.Error,
					Message:  err.Error(),
				}
			}
			varName := strings.TrimSpace(attr.Value)
			c.beginLine(w, attr.Line, attr.Line)
			if c.stateNames[varName] {
				// Register the binder where the input is rendered, like event handlers, so a field hidden by
				// @go(if ...) has no active binder and crafted binds/recover payloads cannot set it.
				fmt.Fprintf(w, "\t\tctx.RegisterBinder(%q, %s)\n", varName, c.binderSetter(varName))
			}
			fmt.Fprintf(w, "\t\tif err := goxrt.WriteAttr(__w, \"data-gox-bind\", ctx.BindKey(%q)); err != nil { return err }\n", varName)
			if isLive {
				fmt.Fprintf(w, "\t\tif err := goxrt.WriteAttr(__w, \"data-gox-live\", %q); err != nil { return err }\n", strconv.Itoa(debounceMs))
			}
			if c.boolStates[varName] {
				fmt.Fprintf(w, "\t\tif %s { if _, err := io.WriteString(__w, \" checked\"); err != nil { return err } }\n", varName)
			} else if !c.inTextareaBind {
				fmt.Fprintf(w, "\t\tif err := goxrt.WriteAttr(__w, \"value\", %s); err != nil { return err }\n", varName)
			}
			c.endLine(w, attr.Line)
			return nil
		}

		if strings.EqualFold(attr.Name, "upload:to") {
			expr := translateExpr(attr.Value)
			c.beginLine(w, attr.Line, attr.Line)
			fmt.Fprintf(w, "\t\tif err := goxrt.WriteAttr(__w, \"data-gox-upload-to\", %s); err != nil { return err }\n", expr)
			c.endLine(w, attr.Line)
			return nil
		}

		if strings.EqualFold(attr.Name, "upload:maxSize") {
			expr := translateExpr(attr.Value)
			c.beginLine(w, attr.Line, attr.Line)
			fmt.Fprintf(w, "\t\tif err := goxrt.WriteAttr(__w, \"data-gox-upload-max-bytes\", %s); err != nil { return err }\n", expr)
			c.endLine(w, attr.Line)
			return nil
		}

		if strings.EqualFold(attr.Name, "upload:onProgress") {
			c.evtCounter++
			c.usesStrconv = true
			raw := strings.TrimSpace(attr.Value)
			c.beginLine(w, attr.Line, attr.Line+strings.Count(attr.Value, "\n"))
			fmt.Fprintf(w, "\t\t__evtID_%d := ctx.NextEventID()\n", c.evtCounter)
			if arrowIdx := findHandlerArrow(raw); arrowIdx != -1 {
				lhs := strings.TrimSpace(raw[:arrowIdx])
				body := strings.TrimSpace(raw[arrowIdx+2:])
				lhs = strings.TrimPrefix(lhs, "(")
				lhs = strings.TrimSuffix(lhs, ")")
				parts := strings.Split(lhs, ",")
				pName := func(idx int) string {
					if idx >= len(parts) {
						return ""
					}
					f := strings.Fields(strings.TrimSpace(parts[idx]))
					if len(f) >= 1 && isSimpleIdent(f[0]) && f[0] != "_" {
						return f[0]
					}
					return ""
				}
				pPct, pLoaded, pTotal := pName(0), pName(1), pName(2)
				c.usesStrings = true
				c.usesStrconv = true
				fmt.Fprintf(w, "\t\tctx.RegisterHandler(__evtID_%d, func(__args []any) {\n", c.evtCounter)
				fmt.Fprintf(w, "\t\t\tvar __pct int; var __loaded, __total int64\n")
				fmt.Fprintf(w, "\t\t\tif len(__args) > 0 { if __s, ok := __args[0].(string); ok {\n")
				fmt.Fprintf(w, "\t\t\t\t__p := strings.SplitN(__s, \":\", 3)\n")
				fmt.Fprintf(w, "\t\t\t\tif len(__p) >= 1 { __pct, _ = strconv.Atoi(__p[0]) }\n")
				fmt.Fprintf(w, "\t\t\t\tif len(__p) >= 2 { __loaded, _ = strconv.ParseInt(__p[1], 10, 64) }\n")
				fmt.Fprintf(w, "\t\t\t\tif len(__p) >= 3 { __total, _ = strconv.ParseInt(__p[2], 10, 64) }\n")
				fmt.Fprintf(w, "\t\t\t} }\n")
				if pPct != "" {
					fmt.Fprintf(w, "\t\t\t%s := __pct; _ = %s\n", pPct, pPct)
				}
				if pLoaded != "" {
					fmt.Fprintf(w, "\t\t\t%s := __loaded; _ = %s\n", pLoaded, pLoaded)
				}
				if pTotal != "" {
					fmt.Fprintf(w, "\t\t\t%s := __total; _ = %s\n", pTotal, pTotal)
				}
				fmt.Fprintf(w, "\t\t\t%s\n\t\t})\n", body)
			} else if isSimpleIdent(raw) {
				c.usesStrings = true
				c.usesStrconv = true
				fmt.Fprintf(w, "\t\tctx.RegisterHandler(__evtID_%d, func(__args []any) {\n", c.evtCounter)
				fmt.Fprintf(w, "\t\t\tvar __pct int; var __loaded, __total int64\n")
				fmt.Fprintf(w, "\t\t\tif len(__args) > 0 { if __s, ok := __args[0].(string); ok {\n")
				fmt.Fprintf(w, "\t\t\t\t__p := strings.SplitN(__s, \":\", 3)\n")
				fmt.Fprintf(w, "\t\t\t\tif len(__p) >= 1 { __pct, _ = strconv.Atoi(__p[0]) }\n")
				fmt.Fprintf(w, "\t\t\t\tif len(__p) >= 2 { __loaded, _ = strconv.ParseInt(__p[1], 10, 64) }\n")
				fmt.Fprintf(w, "\t\t\t\tif len(__p) >= 3 { __total, _ = strconv.ParseInt(__p[2], 10, 64) }\n")
				fmt.Fprintf(w, "\t\t\t} }\n")
				if c.funcParams[raw] {
					fmt.Fprintf(w, "\t\t\tif %s != nil { %s() }\n\t\t})\n", raw, raw)
				} else {
					fmt.Fprintf(w, "\t\t\t%s(__pct, __loaded, __total)\n\t\t})\n", raw)
				}
			} else {
				fmt.Fprintf(w, "\t\tctx.RegisterHandler(__evtID_%d, func(_ []any) { %s })\n", c.evtCounter, raw)
			}
			fmt.Fprintf(w, "\t\tif err := goxrt.WriteAttr(__w, \"data-gox-on-upload-progress\", __evtID_%d); err != nil { return err }\n", c.evtCounter)
			c.endLine(w, attr.Line)
			return nil
		}

		if strings.EqualFold(attr.Name, "upload:onDone") || strings.EqualFold(attr.Name, "upload:onError") {
			isErr := strings.EqualFold(attr.Name, "upload:onError")
			c.evtCounter++
			paramName, handlerCall := translateEventHandler(attr.Value)
			c.beginLine(w, attr.Line, attr.Line+strings.Count(attr.Value, "\n"))
			fmt.Fprintf(w, "\t\t__evtID_%d := ctx.NextEventID()\n", c.evtCounter)
			if paramName != "" {
				fmt.Fprintf(w, "\t\tctx.RegisterHandler(__evtID_%d, func(__args []any) { %s := \"\"; if len(__args) > 0 { if __v, ok := __args[0].(string); ok { %s = __v } }; %s })\n",
					c.evtCounter, paramName, paramName, handlerCall)
			} else {
				rawIdent := strings.TrimSpace(attr.Value)
				if c.stringFuncParams[rawIdent] {
					fmt.Fprintf(w, "\t\tctx.RegisterHandler(__evtID_%d, func(__args []any) { __v := \"\"; if len(__args) > 0 { if __s, ok := __args[0].(string); ok { __v = __s } }; if %s != nil { %s(__v) } })\n",
						c.evtCounter, rawIdent, rawIdent)
				} else {
					if c.funcParams[rawIdent] {
						handlerCall = fmt.Sprintf("if %s != nil { %s() }", rawIdent, rawIdent)
					}
					fmt.Fprintf(w, "\t\tctx.RegisterHandler(__evtID_%d, func(_ []any) { %s })\n", c.evtCounter, handlerCall)
				}
			}
			attrOut := "data-gox-on-upload-done"
			if isErr {
				attrOut = "data-gox-on-upload-error"
			}
			fmt.Fprintf(w, "\t\tif err := goxrt.WriteAttr(__w, %q, __evtID_%d); err != nil { return err }\n", attrOut, c.evtCounter)
			c.endLine(w, attr.Line)
			return nil
		}

		if strings.EqualFold(attr.Name, "onUpload") || strings.EqualFold(attr.Name, "onDropFiles") {
			c.evtCounter++
			eventName := strings.ToLower(strings.TrimPrefix(attr.Name, "on"))
			paramName, handlerCall := translateEventHandler(attr.Value)
			c.beginLine(w, attr.Line, attr.Line+strings.Count(attr.Value, "\n"))
			fmt.Fprintf(w, "\t\t__evtID_%d := ctx.NextEventID()\n", c.evtCounter)
			rawIdent := strings.TrimSpace(attr.Value)
			if paramName != "" {
				fmt.Fprintf(w, "\t\tctx.RegisterUploadHandler(__evtID_%d, func(%s []goxrt.UploadFile) { %s })\n",
					c.evtCounter, paramName, handlerCall)
			} else if isSimpleIdent(rawIdent) {
				fmt.Fprintf(w, "\t\tctx.RegisterUploadHandler(__evtID_%d, %s)\n", c.evtCounter, rawIdent)
			} else {
				fmt.Fprintf(w, "\t\tctx.RegisterUploadHandler(__evtID_%d, func(_ []goxrt.UploadFile) { %s })\n",
					c.evtCounter, handlerCall)
			}
			fmt.Fprintf(w, "\t\tif err := goxrt.WriteAttr(__w, %q, __evtID_%d); err != nil { return err }\n", "data-gox-on-"+eventName, c.evtCounter)
			c.endLine(w, attr.Line)
			return nil
		}

		// Server-side event handler: onClick={...}, onSubmit={...}, onInput={...}, onChange={...}
		if strings.HasPrefix(attr.Name, "on") && len(attr.Name) > 2 && unicode.IsUpper(rune(attr.Name[2])) {
			c.evtCounter++
			eventName := strings.ToLower(strings.TrimPrefix(attr.Name, "on"))
			paramName, handlerCall := translateEventHandler(attr.Value)
			c.beginLine(w, attr.Line, attr.Line+strings.Count(attr.Value, "\n"))
			c.emitIntent(w, eventName, paramName, handlerCall)
			fmt.Fprintf(w, "\t\t__evtID_%d := ctx.NextEventID()\n", c.evtCounter)
			if paramName != "" {
				fmt.Fprintf(w, "\t\tctx.RegisterHandler(__evtID_%d, func(__args []any) { %s := \"\"; if len(__args) > 0 { if __v, ok := __args[0].(string); ok { %s = __v } }; %s })\n",
					c.evtCounter, paramName, paramName, handlerCall)
			} else {
				rawIdent := strings.TrimSpace(attr.Value)
				if c.stringFuncParams[rawIdent] {
					// func(string) handler: forward the browser's value argument, guarded against nil.
					fmt.Fprintf(w, "\t\tctx.RegisterHandler(__evtID_%d, func(__args []any) { __v := \"\"; if len(__args) > 0 { if __s, ok := __args[0].(string); ok { __v = __s } }; if %s != nil { %s(__v) } })\n",
						c.evtCounter, rawIdent, rawIdent)
				} else {
					if c.funcParams[rawIdent] {
						handlerCall = fmt.Sprintf("if %s != nil { %s() }", rawIdent, rawIdent)
					}
					fmt.Fprintf(w, "\t\tctx.RegisterHandler(__evtID_%d, func(_ []any) { %s })\n", c.evtCounter, handlerCall)
				}
			}
			fmt.Fprintf(w, "\t\tif err := goxrt.WriteAttr(__w, %q, __evtID_%d); err != nil { return err }\n", "data-gox-on-"+eventName, c.evtCounter)
			c.endLine(w, attr.Line)
			return nil
		}

		// Regular dynamic attribute: e.g. class={item.Done ? "done" : ""}
		expr := translateExpr(attr.Value)
		c.beginLine(w, attr.Line, attr.Line+strings.Count(attr.Value, "\n"))
		fmt.Fprintf(w, "\t\tif err := goxrt.WriteAttr(__w, %q, %s); err != nil { return err }\n", attr.Name, expr)
		c.endLine(w, attr.Line)
		return nil
	}
	return nil
}

const defaultLiveBindDebounceMs = 150

func parseBindAttr(name string) (isBind bool, isLive bool, debounceMs int, err error) {
	if name == "bind" {
		return true, false, 0, nil
	}
	if name == "bind:live" {
		return true, true, defaultLiveBindDebounceMs, nil
	}
	if strings.HasPrefix(name, "bind:live:") {
		rawMs := strings.TrimPrefix(name, "bind:live:")
		ms, parseErr := strconv.Atoi(rawMs)
		if parseErr != nil || ms < 0 {
			return true, true, 0, fmt.Errorf("invalid %s debounce duration %q: expected non-negative milliseconds", name, rawMs)
		}
		return true, true, ms, nil
	}
	return false, false, 0, nil
}

func hasParam(params []parser.Param, name string) bool {
	for _, p := range params {
		if p.Name == name {
			return true
		}
	}
	return false
}
