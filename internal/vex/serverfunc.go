package vex

import (
	"bytes"
	"fmt"
	"go/ast"
	goparser "go/parser"
	"go/printer"
	"go/scanner"
	"go/token"
	"strings"

	"github.com/newoxanamerym/GoVex/internal/diag"
)

type parsedServerFunc struct {
	name       string
	code       string
	paramTypes []string
	returns    []string // 0, 1, or 2 Go type strings
	line       int
}

func (c *compiler) validateAndCollectServerFuncs() ([]parsedServerFunc, error) {
	if len(c.file.ServerFuncs) == 0 {
		return nil, nil
	}
	var errs diag.List
	var out []parsedServerFunc
	fset := token.NewFileSet()

	for _, decl := range c.file.ServerFuncs {
		src := "package _\n" + decl.Code + "\n"
		f, err := goparser.ParseFile(fset, "", src, 0)
		if err != nil {
			if el, ok := err.(scanner.ErrorList); ok {
				for _, e := range el {
					mappedLine := decl.Line + e.Pos.Line - 2
					if mappedLine < decl.Line {
						mappedLine = decl.Line
					}
					errs = append(errs, diag.Diagnostic{
						File:     c.diagFile(),
						Line:     mappedLine,
						Col:      e.Pos.Column,
						Severity: diag.Error,
						Message:  "Go syntax error in server func: " + e.Msg,
					})
				}
			} else {
				errs = append(errs, diag.Diagnostic{
					File:     c.diagFile(),
					Line:     decl.Line,
					Col:      1,
					Severity: diag.Error,
					Message:  "Go syntax error in server func: " + err.Error(),
				})
			}
			continue
		}
		if len(f.Decls) != 1 {
			continue
		}
		fn, ok := f.Decls[0].(*ast.FuncDecl)
		if !ok {
			continue
		}
		if fn.Recv != nil {
			errs = append(errs, diag.Diagnostic{
				File:     c.diagFile(),
				Line:     decl.Line,
				Col:      1,
				Severity: diag.Error,
				Message:  "server func cannot have a method receiver",
			})
			continue
		}
		if fn.Type.TypeParams != nil && len(fn.Type.TypeParams.List) > 0 {
			errs = append(errs, diag.Diagnostic{
				File:     c.diagFile(),
				Line:     decl.Line,
				Col:      1,
				Severity: diag.Error,
				Message:  "server func cannot have generic type parameters",
			})
			continue
		}

		var paramTypes []string
		validParams := true
		if fn.Type.Params != nil {
			for _, field := range fn.Type.Params.List {
				if _, isEllipsis := field.Type.(*ast.Ellipsis); isEllipsis {
					errs = append(errs, diag.Diagnostic{
						File:     c.diagFile(),
						Line:     decl.Line,
						Col:      1,
						Severity: diag.Error,
						Message: fmt.Sprintf(
							"server func %s cannot use variadic parameters",
							fn.Name.Name,
						),
					})
					validParams = false
					break
				}
				if !isJSONSafeASTType(field.Type) {
					errs = append(errs, diag.Diagnostic{
						File:     c.diagFile(),
						Line:     decl.Line,
						Col:      1,
						Severity: diag.Error,
						Message: fmt.Sprintf(
							"server func %s parameter must be a JSON-serializable value type",
							fn.Name.Name,
						),
					})
					validParams = false
					break
				}
				typeStr := printASTExpr(fset, field.Type)
				count := len(field.Names)
				if count == 0 {
					count = 1
				}
				for i := 0; i < count; i++ {
					paramTypes = append(paramTypes, typeStr)
				}
			}
		}
		if !validParams {
			continue
		}

		var returns []string
		validReturns := true
		if fn.Type.Results != nil {
			for _, field := range fn.Type.Results.List {
				typeStr := printASTExpr(fset, field.Type)
				count := len(field.Names)
				if count == 0 {
					count = 1
				}
				for i := 0; i < count; i++ {
					returns = append(returns, typeStr)
				}
			}
		}
		if len(returns) > 2 {
			errs = append(errs, diag.Diagnostic{
				File:     c.diagFile(),
				Line:     decl.Line,
				Col:      1,
				Severity: diag.Error,
				Message: fmt.Sprintf(
					"server func %s can return at most 2 values (T, error)",
					fn.Name.Name,
				),
			})
			validReturns = false
		} else if len(returns) == 2 && returns[1] != "error" {
			errs = append(errs, diag.Diagnostic{
				File:     c.diagFile(),
				Line:     decl.Line,
				Col:      1,
				Severity: diag.Error,
				Message:  fmt.Sprintf("server func %s second return value must be error, got %s", fn.Name.Name, returns[1]),
			})
			validReturns = false
		}
		if !validReturns {
			continue
		}

		out = append(out, parsedServerFunc{
			name:       fn.Name.Name,
			code:       decl.Code,
			paramTypes: paramTypes,
			returns:    returns,
			line:       decl.Line,
		})
	}
	if len(errs) > 0 {
		return nil, errs
	}
	return out, nil
}

func isJSONSafeASTType(expr ast.Expr) bool {
	switch t := expr.(type) {
	case *ast.ChanType, *ast.FuncType, *ast.InterfaceType:
		return false
	case *ast.Ident:
		return t.Name != "any"
	case *ast.StarExpr:
		return isJSONSafeASTType(t.X)
	case *ast.ArrayType:
		return isJSONSafeASTType(t.Elt)
	case *ast.MapType:
		return isJSONSafeASTType(t.Key) && isJSONSafeASTType(t.Value)
	default:
		return true
	}
}

func printASTExpr(fset *token.FileSet, expr ast.Expr) string {
	var b bytes.Buffer
	_ = printer.Fprint(&b, fset, expr)
	return strings.TrimSpace(b.String())
}

func (c *compiler) emitServerFuncs(pkgName string, sfs []parsedServerFunc) {
	if len(sfs) == 0 {
		return
	}
	for _, sf := range sfs {
		c.beginLine(&c.buf, sf.line, sf.line+strings.Count(sf.code, "\n"))
		fmt.Fprintf(&c.buf, "//gox:serverfunc %s.%s\n%s\n", pkgName, sf.name, sf.code)
		c.endLine(&c.buf, sf.line)
		c.buf.WriteByte('\n')
	}
	c.buf.WriteString("func init() {\n")
	for _, sf := range sfs {
		rpcName := pkgName + "." + sf.name
		fmt.Fprintf(
			&c.buf,
			"\tgoxrt.RegisterServerFunc(%q, func(_ *goxrt.Context, rawArgs []json.RawMessage) (any, error) {\n",
			rpcName,
		)
		fmt.Fprintf(&c.buf, "\t\tif len(rawArgs) != %d {\n", len(sf.paramTypes))
		fmt.Fprintf(
			&c.buf,
			"\t\t\treturn nil, fmt.Errorf(\"%%w: expected %d arguments, got %%d\", goxrt.ErrInvalidRPCArg, len(rawArgs))\n",
			len(sf.paramTypes),
		)
		c.buf.WriteString("\t\t}\n")
		var callArgs []string
		for i, pt := range sf.paramTypes {
			argVar := fmt.Sprintf("arg%d", i)
			fmt.Fprintf(
				&c.buf,
				"\t\t%s, err := goxrt.DecodeRPCArg[%s](rawArgs[%d])\n",
				argVar,
				pt,
				i,
			)
			c.buf.WriteString("\t\tif err != nil {\n\t\t\treturn nil, err\n\t\t}\n")
			callArgs = append(callArgs, argVar)
		}
		call := fmt.Sprintf("%s(%s)", sf.name, strings.Join(callArgs, ", "))
		switch len(sf.returns) {
		case 0:
			fmt.Fprintf(&c.buf, "\t\t%s\n\t\treturn nil, nil\n", call)
		case 1:
			if sf.returns[0] == "error" {
				fmt.Fprintf(&c.buf, "\t\treturn nil, %s\n", call)
			} else {
				fmt.Fprintf(&c.buf, "\t\treturn %s, nil\n", call)
			}
		case 2:
			fmt.Fprintf(&c.buf, "\t\treturn %s\n", call)
		}
		c.buf.WriteString("\t})\n")
	}
	c.buf.WriteString("}\n\n")
}
