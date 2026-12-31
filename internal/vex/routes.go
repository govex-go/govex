package vex

import (
	"bytes"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"strings"

	"github.com/govex-go/govex/internal/diag"
	"github.com/govex-go/govex/internal/parser"
	goxrouter "github.com/govex-go/govex/pkg/router"
	goxrt "github.com/govex-go/govex/pkg/runtime"
)

func (c *compiler) routerPkg() string {
	if c.routerImportAlias != "" {
		return c.routerImportAlias
	}
	return "goxrouter"
}

func (c *compiler) isNavParamType(typ string) bool {
	return isNavParamTypeWithAlias(typ, c.routerImportAlias)
}

func isNavParamType(typ string) bool {
	return isNavParamTypeWithAlias(typ, "router")
}

func isNavParamTypeWithAlias(typ, alias string) bool {
	t := strings.TrimSpace(typ)
	if t == "*router.Nav" || t == "*goxrouter.Nav" {
		return true
	}
	return alias != "" && t == "*"+alias+".Nav"
}

func isContextParamType(typ string) bool {
	t := strings.TrimSpace(typ)
	return t == "*runtime.Context" || t == "*goxrt.Context"
}

func isChildrenParamType(typ string) bool {
	t := strings.Join(strings.Fields(strings.TrimSpace(typ)), " ")
	return t == "runtime.Children" || t == "goxrt.Children" ||
		t == "func(io.Writer) error" || t == "func(__w io.Writer) error"
}

func (c *compiler) emitRouterLink(w *bytes.Buffer, el *parser.ElementNode) error {
	c.usesRouter = true
	var propFields []string
	maxLine := el.Line
	var spans []LineSpan

	for _, attr := range el.Attrs {
		if attr.Line > maxLine {
			maxLine = attr.Line
		}
		fieldName := ""
		switch attr.Name {
		case "to":
			fieldName = "To"
		case "class":
			fieldName = "Class"
		case "activeClass":
			fieldName = "ActiveClass"
		case "style":
			fieldName = "Style"
		case "activeStyle":
			fieldName = "ActiveStyle"
		case "replace":
			fieldName = "Replace"
		case "target":
			fieldName = "Target"
		case "noFocus":
			fieldName = "NoFocus"
		case "exact":
			fieldName = "Exact"
		default:
			continue
		}
		switch attr.Kind {
		case parser.AttrString:
			propFields = append(propFields, fmt.Sprintf("%s: %q", fieldName, attr.Value))
		case parser.AttrExpr:
			expr := translateExpr(attr.Value)
			propFields = append(propFields, fmt.Sprintf("%s: %s", fieldName, expr))
			recordAttrSpan(&spans, &maxLine, el.Line, attr.Line, expr, attr.Value)
		case parser.AttrBool:
			propFields = append(propFields, fmt.Sprintf("%s: true", fieldName))
		}
	}

	propsLiteral := c.routerPkg() + ".LinkProps{" + strings.Join(propFields, ", ") + "}"
	childExpr := "nil"
	if len(el.Children) > 0 {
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

	c.beginLine(w, el.Line, maxLine, spans...)
	_, err := fmt.Fprintf(w, "\t\tif err := %s.NewLink(ctx, %s, %s).Render(__w); err != nil { return err }\n", c.routerPkg(), propsLiteral, childExpr)
	c.endLine(w, el.Line)
	return err
}

func (c *compiler) validateAppConfig(cfg *parser.AppConfig) diag.List {
	if cfg == nil {
		return nil
	}

	var errs diag.List
	resolveLine := func(fieldLine int) int {
		if fieldLine > 0 {
			return fieldLine
		}
		if cfg.Line > 0 {
			return cfg.Line
		}
		return 1
	}

	switch strings.ToLower(strings.TrimSpace(cfg.Transitions)) {
	case "", "none", "fade", "slide", "custom":
	default:
		errs = append(errs, diag.Diagnostic{
			File:     c.diagFile(),
			Line:     resolveLine(cfg.TransitionsLine),
			Code:     "E043",
			Severity: diag.Error,
			Message:  fmt.Sprintf("invalid app.transitions mode %q", cfg.Transitions),
			Hints:    []string{`use "none" (default), "fade", "slide", or "custom"`},
		})
	}

	baseDir := c.opts.ProjectDir
	if baseDir == "" {
		baseDir = c.opts.SourceDir
	}
	if baseDir == "" {
		return errs
	}

	checkDir := func(field, relPath string, fieldLine int) {
		if strings.TrimSpace(relPath) == "" {
			return
		}
		abs := filepath.Clean(filepath.Join(baseDir, filepath.FromSlash(relPath)))
		line := resolveLine(fieldLine)
		info, err := os.Stat(abs)
		if err != nil {
			errs = append(errs, diag.Diagnostic{
				File:     c.diagFile(),
				Line:     line,
				Code:     "E043",
				Severity: diag.Error,
				Message:  fmt.Sprintf("app.%s directory %q does not exist", field, relPath),
				Hints:    []string{fmt.Sprintf("resolved to %s; create the directory or update `%s` in _app.gox", abs, field)},
			})
			return
		}
		if !info.IsDir() {
			errs = append(errs, diag.Diagnostic{
				File:     c.diagFile(),
				Line:     line,
				Code:     "E043",
				Severity: diag.Error,
				Message:  fmt.Sprintf("app.%s path %q is not a directory", field, relPath),
				Hints:    []string{fmt.Sprintf("resolved to %s; point `%s` to a valid directory", abs, field)},
			})
		}
	}

	checkDir("src", cfg.Src, cfg.SrcLine)
	checkDir("static", cfg.Static, cfg.StaticLine)
	return errs
}

func (c *compiler) emitAppConfig(cfg *parser.AppConfig) error {
	if errs := c.validateAppConfig(cfg); len(errs) > 0 {
		return errs
	}
	headHTML, err := renderStaticHeadHTML(cfg.Head)
	if err != nil {
		return err
	}
	srcDir := cfg.Src
	if srcDir == "" {
		srcDir = "./core"
	}
	lang := cfg.Lang
	if lang == "" {
		lang = "en"
	}
	transitions := strings.ToLower(strings.TrimSpace(cfg.Transitions))
	if transitions == "" {
		transitions = "none"
	}

	c.usesServer = true
	c.buf.WriteString("// AppDocConfig describes the HTML shell and paths configured in `_app.gox`.\n")
	c.buf.WriteString("type AppDocConfig = goxsrv.Manifest\n\n")
	c.buf.WriteString("// AppConfig returns the compiled `app { ... }` manifest settings.\n")
	c.buf.WriteString("func AppConfig() AppDocConfig {\n")
	c.buf.WriteString("\treturn AppDocConfig{\n")
	fmt.Fprintf(&c.buf, "\t\tLang:          %q,\n", lang)
	fmt.Fprintf(&c.buf, "\t\tTitle:         %q,\n", cfg.Title)
	fmt.Fprintf(&c.buf, "\t\tTitleTemplate: %q,\n", cfg.TitleTemplate)
	fmt.Fprintf(&c.buf, "\t\tSrc:           %q,\n", srcDir)
	fmt.Fprintf(&c.buf, "\t\tStatic:        %q,\n", cfg.Static)
	fmt.Fprintf(&c.buf, "\t\tTransitions:   %q,\n", transitions)
	fmt.Fprintf(&c.buf, "\t\tHeadHTML:      %q,\n", headHTML)
	c.buf.WriteString("\t}\n")
	c.buf.WriteString("}\n")
	return nil
}

func renderStaticHeadHTML(nodes []*parser.ElementNode) (string, error) {
	if len(nodes) == 0 {
		return "", nil
	}
	var b strings.Builder
	for i, el := range nodes {
		if i > 0 {
			b.WriteByte('\n')
		}
		if err := writeStaticElement(&b, el); err != nil {
			return "", err
		}
	}
	return b.String(), nil
}

func writeStaticElement(b *strings.Builder, el *parser.ElementNode) error {
	b.WriteByte('<')
	b.WriteString(el.Tag)
	for _, attr := range el.Attrs {
		switch attr.Kind {
		case parser.AttrBool:
			b.WriteByte(' ')
			b.WriteString(attr.Name)
		case parser.AttrString:
			b.WriteByte(' ')
			b.WriteString(attr.Name)
			b.WriteString(`="`)
			b.WriteString(html.EscapeString(attr.Value))
			b.WriteByte('"')
		default:
			return fmt.Errorf("app.head element <%s> attribute %q must be a static string", el.Tag, attr.Name)
		}
	}
	if el.SelfClosing {
		b.WriteString(" />")
		return nil
	}
	b.WriteByte('>')
	for _, ch := range el.Children {
		switch n := ch.(type) {
		case *parser.TextNode:
			if el.Tag == "style" || el.Tag == "script" {
				b.WriteString(strings.ReplaceAll(n.Text, "</"+el.Tag, "<\\/"+el.Tag))
			} else {
				b.WriteString(html.EscapeString(n.Text))
			}
		case *parser.ElementNode:
			if err := writeStaticElement(b, n); err != nil {
				return err
			}
		default:
			return fmt.Errorf("app.head element <%s> only supports static text and elements", el.Tag)
		}
	}
	b.WriteString("</")
	b.WriteString(el.Tag)
	b.WriteByte('>')
	return nil
}

func (c *compiler) emitRouteBlock(rb *parser.RouteBlock) error {
	c.usesRuntime = true
	c.usesRouter = true

	fnName := rb.Name
	if fnName == "" {
		fnName = "BuildRouter"
	} else if !rb.Exported {
		fnName = lowerFirst(fnName)
	}

	validationTree := goxrouter.NewTree()
	var errs diag.List

	fmt.Fprintf(&c.buf, "// %s constructs the compiled radix-tree router.\n", fnName)
	fmt.Fprintf(&c.buf, "func %s() *%s.Tree {\n", fnName, c.routerPkg())
	fmt.Fprintf(&c.buf, "\ttree := %s.NewTree()\n", c.routerPkg())

	c.emitRouteEntries("", rb.Layouts, rb.LayoutKeepAlive, rb.Guards, rb.Entries, validationTree, &errs)

	c.buf.WriteString("\treturn tree\n")
	c.buf.WriteString("}\n")

	if errs.HasErrors() {
		return errs
	}
	return nil
}

func dummyPageFactory(_ *goxrt.Context, _ *goxrouter.Nav, _ goxrouter.Params) (goxrt.Component, bool) {
	return nil, true
}

func (c *compiler) emitRouteEntries(prefix string, layouts []string, keepAlive map[string]int, guards []string, entries []parser.RouteEntry, valTree *goxrouter.Tree, errs *diag.List) {
	for _, entry := range entries {
		switch entry.Kind {
		case parser.RouteGroup:
			joined := joinRoutePattern(prefix, entry.Pattern)
			combinedLayouts := append(append([]string{}, layouts...), entry.Layouts...)
			combinedKA := mergeRouteKeepAlive(keepAlive, entry.LayoutKeepAlive)
			combinedGuards := append(append([]string{}, guards...), entry.Guards...)
			c.emitRouteEntries(joined, combinedLayouts, combinedKA, combinedGuards, entry.Children, valTree, errs)

		case parser.RouteRedirect:
			fullPattern := joinRoutePattern(prefix, entry.Pattern)
			if err := valTree.Redirect(fullPattern, entry.Target); err != nil {
				*errs = append(*errs, diag.Diagnostic{
					File:     c.diagFile(),
					Line:     entry.Line,
					Code:     "E042",
					Severity: diag.Error,
					Message:  err.Error(),
				})
				continue
			}
			fmt.Fprintf(&c.buf, "\tif err := tree.Redirect(%q, %q); err != nil { panic(err) }\n", fullPattern, entry.Target)

		case parser.RouteFallback:
			factoryExpr, ok := c.buildPageFactoryExpr("", entry.Target, entry.Line, errs)
			if !ok {
				continue
			}
			layoutExprs := c.buildLayoutEntries(layouts, keepAlive, entry.Line, errs)
			if len(layoutExprs) > 0 {
				fmt.Fprintf(&c.buf, "\ttree.NotFound(%s, %s)\n", factoryExpr, strings.Join(layoutExprs, ", "))
			} else {
				fmt.Fprintf(&c.buf, "\ttree.NotFound(%s)\n", factoryExpr)
			}

		case parser.RouteTarget:
			fullPattern := joinRoutePattern(prefix, entry.Pattern)
			if subExpr, ok, diagErr := c.resolveRouteTarget(entry.Target, entry.Line); diagErr != nil {
				*errs = append(*errs, *diagErr)
				continue
			} else if ok {
				optArgs := c.buildRouteOptionArgs(layouts, keepAlive, guards, entry.Line, errs)
				if len(optArgs) > 0 {
					fmt.Fprintf(&c.buf, "\tif err := tree.Mount(%q, %s(), %s); err != nil { panic(err) }\n", fullPattern, subExpr, strings.Join(optArgs, ", "))
				} else {
					fmt.Fprintf(&c.buf, "\tif err := tree.Mount(%q, %s()); err != nil { panic(err) }\n", fullPattern, subExpr)
				}
				continue
			}

			if err := valTree.Add(fullPattern, dummyPageFactory); err != nil {
				*errs = append(*errs, diag.Diagnostic{
					File:     c.diagFile(),
					Line:     entry.Line,
					Code:     "E042",
					Severity: diag.Error,
					Message:  err.Error(),
				})
				continue
			}

			factoryExpr, ok := c.buildPageFactoryExpr(fullPattern, entry.Target, entry.Line, errs)
			if !ok {
				continue
			}
			optArgs := c.buildRouteOptionArgs(layouts, keepAlive, guards, entry.Line, errs)
			if len(optArgs) > 0 {
				fmt.Fprintf(&c.buf, "\tif err := tree.Add(%q, %s, %s); err != nil { panic(err) }\n", fullPattern, factoryExpr, strings.Join(optArgs, ", "))
			} else {
				fmt.Fprintf(&c.buf, "\tif err := tree.Add(%q, %s); err != nil { panic(err) }\n", fullPattern, factoryExpr)
			}
		}
	}
}

func mergeRouteKeepAlive(base, extra map[string]int) map[string]int {
	if len(base) == 0 && len(extra) == 0 {
		return nil
	}
	out := make(map[string]int, len(base)+len(extra))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range extra {
		out[k] = v
	}
	return out
}

func (c *compiler) resolveRouteTarget(target string, line int) (string, bool, *diag.Diagnostic) {
	if sym, ok := c.routeSymbols[target]; ok {
		return sym, true, nil
	}
	if dotIdx := strings.IndexByte(target, '.'); dotIdx != -1 {
		ns := target[:dotIdx]
		sym := target[dotIdx+1:]
		if modInfo, ok := c.nsModules[ns]; ok {
			if rb, exists := modInfo.Routes[sym]; exists {
				if !rb.Exported {
					return "", false, &diag.Diagnostic{
						File:     c.diagFile(),
						Line:     line,
						Code:     "E031",
						Severity: diag.Error,
						Message:  fmt.Sprintf("%q is not exported by module %q", sym, ns),
						Hints:    []string{fmt.Sprintf("add \"export\" before \"routes %s\" (%s:%d)", sym, filepath.Base(rb.File), rb.Line)},
					}
				}
				if surf, isEncap := c.nsEncapSurfaces[ns]; isEncap {
					expSym := surf.Routes[sym]
					goAlias := c.ensureEncapSymbolImport(ns, surf, expSym)
					return goAlias + "." + expSym.OrigName, true, nil
				}
				return ns + "." + sym, true, nil
			}
		}
	}
	return "", false, nil
}

func (c *compiler) resolveComponentTarget(target string, line int, errs *diag.List) (string, []parser.Param, bool) {
	if ctor, ok := c.compSymbols[target]; ok {
		return ctor, c.compParams[target], true
	}
	if dotIdx := strings.IndexByte(target, '.'); dotIdx != -1 {
		ns := target[:dotIdx]
		sym := target[dotIdx+1:]
		if modInfo, ok := c.nsModules[ns]; ok {
			if compInfo, exists := modInfo.Components[sym]; exists {
				if !compInfo.Exported {
					*errs = append(*errs, diag.Diagnostic{
						File:     c.diagFile(),
						Line:     line,
						Code:     "E031",
						Severity: diag.Error,
						Message:  fmt.Sprintf("%q is not exported by module %q", sym, ns),
						Hints:    []string{fmt.Sprintf("add \"export\" before \"component %s\" (%s:%d)", sym, filepath.Base(compInfo.File), compInfo.Line)},
					})
					return "", nil, false
				}
				if surf, isEncap := c.nsEncapSurfaces[ns]; isEncap {
					expSym := surf.Components[sym]
					goAlias := c.ensureEncapSymbolImport(ns, surf, expSym)
					return goAlias + ".New" + expSym.OrigName, compInfo.Params, true
				}
				return ns + ".New" + sym, compInfo.Params, true
			}
		}
	}
	*errs = append(*errs, diag.Diagnostic{
		File:     c.diagFile(),
		Line:     line,
		Code:     "E041",
		Severity: diag.Error,
		Message:  fmt.Sprintf("unknown route or layout component %q", target),
		Hints:    []string{"import it with `from \"<alias>\" use { ... }` before referencing it in routes"},
	})
	return "", nil, false
}

func (c *compiler) buildPageFactoryExpr(pattern, target string, line int, errs *diag.List) (string, bool) {
	ctor, params, ok := c.resolveComponentTarget(target, line, errs)
	if !ok {
		return "", false
	}

	patternParams := make(map[string]bool)
	for _, name := range goxrouter.ExtractPatternParams(pattern) {
		patternParams[name] = true
	}

	var preStmts []string
	callArgs := []string{"ctx"}
	for _, p := range params {
		if c.isNavParamType(p.Type) {
			callArgs = append(callArgs, "nav")
			continue
		}
		if isContextParamType(p.Type) {
			callArgs = append(callArgs, "ctx")
			continue
		}
		if !patternParams[p.Name] {
			if p.Default != "" {
				callArgs = append(callArgs, translateExpr(p.Default))
				continue
			}
			*errs = append(*errs, diag.Diagnostic{
				File:     c.diagFile(),
				Line:     line,
				Code:     "E040",
				Severity: diag.Error,
				Message:  fmt.Sprintf("component %q expects route parameter %q, which is missing from route %q", target, p.Name, pattern),
				Hints:    []string{fmt.Sprintf("add {%s} to the route pattern or remove parameter %q from %s", p.Name, p.Name, target)},
			})
			return "", false
		}

		typ := strings.TrimSpace(p.Type)
		switch typ {
		case "string":
			callArgs = append(callArgs, fmt.Sprintf("params[%q]", p.Name))
		case "int":
			c.usesStrconv = true
			varName := "__p_" + p.Name
			preStmts = append(preStmts,
				fmt.Sprintf("\t\t%s, err := strconv.Atoi(params[%q])", varName, p.Name),
				"\t\tif err != nil { return nil, false }",
			)
			callArgs = append(callArgs, varName)
		case "int64":
			c.usesStrconv = true
			varName := "__p_" + p.Name
			preStmts = append(preStmts,
				fmt.Sprintf("\t\t%s, err := strconv.ParseInt(params[%q], 10, 64)", varName, p.Name),
				"\t\tif err != nil { return nil, false }",
			)
			callArgs = append(callArgs, varName)
		default:
			*errs = append(*errs, diag.Diagnostic{
				File:     c.diagFile(),
				Line:     line,
				Code:     "E041",
				Severity: diag.Error,
				Message:  fmt.Sprintf("unsupported route parameter type %q for %s.%s (supported: string, int, int64, *router.Nav, *runtime.Context)", p.Type, target, p.Name),
			})
			return "", false
		}
	}

	var b strings.Builder
	fmt.Fprintf(&b, "func(ctx *goxrt.Context, nav *%s.Nav, params %s.Params) (goxrt.Component, bool) {\n", c.routerPkg(), c.routerPkg())
	for _, st := range preStmts {
		b.WriteString(st)
		b.WriteByte('\n')
	}
	fmt.Fprintf(&b, "\t\treturn %s(%s), true\n\t}", ctor, strings.Join(callArgs, ", "))
	return b.String(), true
}

func (c *compiler) buildLayoutEntries(layouts []string, keepAlive map[string]int, line int, errs *diag.List) []string {
	var out []string
	for _, name := range layouts {
		ctor, params, ok := c.resolveComponentTarget(name, line, errs)
		if !ok {
			continue
		}
		callArgs := []string{"ctx"}
		for _, p := range params {
			switch {
			case c.isNavParamType(p.Type):
				callArgs = append(callArgs, c.routerPkg()+".Use(ctx)")
			case isContextParamType(p.Type):
				callArgs = append(callArgs, "ctx")
			case p.Default != "":
				callArgs = append(callArgs, translateExpr(p.Default))
			default:
				*errs = append(*errs, diag.Diagnostic{
					File:     c.diagFile(),
					Line:     line,
					Code:     "E041",
					Severity: diag.Error,
					Message:  fmt.Sprintf("layout component %q cannot require non-injection parameter %q (%s)", name, p.Name, p.Type),
				})
				return out
			}
		}
		var entry string
		if ka := keepAlive[name]; ka > 0 {
			entry = fmt.Sprintf("%s.LayoutEntry{Key: %q, KeepAlive: %d, Factory: func(ctx *goxrt.Context) goxrt.Component { return %s(%s) }}",
				c.routerPkg(), name, ka, ctor, strings.Join(callArgs, ", "))
		} else {
			entry = fmt.Sprintf("%s.LayoutEntry{Key: %q, Factory: func(ctx *goxrt.Context) goxrt.Component { return %s(%s) }}",
				c.routerPkg(), name, ctor, strings.Join(callArgs, ", "))
		}
		out = append(out, entry)
	}
	return out
}

func (c *compiler) buildRouteOptionArgs(layouts []string, keepAlive map[string]int, guards []string, line int, errs *diag.List) []string {
	var opts []string
	if layoutEntries := c.buildLayoutEntries(layouts, keepAlive, line, errs); len(layoutEntries) > 0 {
		opts = append(opts, c.routerPkg()+".WithLayouts("+strings.Join(layoutEntries, ", ")+")")
	}
	if len(guards) > 0 {
		opts = append(opts, c.routerPkg()+".WithGuards("+strings.Join(guards, ", ")+")")
	}
	return opts
}

func joinRoutePattern(prefix, pattern string) string {
	p := strings.TrimSpace(prefix)
	c := strings.TrimSpace(pattern)
	if p == "" || p == "/" {
		if c == "" {
			return "/"
		}
		if !strings.HasPrefix(c, "/") {
			return "/" + c
		}
		return c
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	p = strings.TrimRight(p, "/")
	if c == "" || c == "/" {
		return p
	}
	if !strings.HasPrefix(c, "/") {
		c = "/" + c
	}
	return p + c
}
