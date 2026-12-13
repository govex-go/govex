package play

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"math"
	"strconv"
	"strings"
)

// Sheet maps a cell such as "B2" to what was typed into it.
type Sheet map[string]string

// Letters and Numbers name the columns and rows.
var Letters, Numbers = []string{"A", "B", "C", "D"}, []string{"1", "2", "3", "4", "5", "6"}

// Receipt is the sheet a visitor starts with.
func Receipt() Sheet {
	return Sheet{
		"A1": "Item", "B1": "Price", "C1": "Qty", "D1": "Total",
		"A2": "Keyboard", "B2": "129", "C2": "2", "D2": "=B2 * C2",
		"A3": "Mouse", "B3": "79", "C3": "2", "D3": "=B3 * C3",
		"A4": "Stand", "B4": "54", "C4": "1", "D4": "=B4 * C4",
		"A5": "Tax", "D5": "=sum(D2, D3, D4) * 0.18",
		"A6": "Total", "D6": "=sum(D2, D3, D4, D5)",
	}
}

// With returns a copy of the sheet with one cell changed.
func (s Sheet) With(cell, text string) Sheet {
	next := make(Sheet, len(s)+1)
	for k, v := range s {
		next[k] = v
	}
	next[cell] = text
	return next
}

// Show is what a cell displays, and whether its formula has a problem.
func (s Sheet) Show(cell string) (text string, bad bool) {
	raw := s[cell]
	if !strings.HasPrefix(raw, "=") {
		return raw, false
	}
	v, err := s.value(cell, nil)
	if err != nil {
		return err.Error(), true
	}
	return strconv.FormatFloat(math.Round(v*100)/100, 'f', -1, 64), false
}

// value works out a cell. The path holds the cells being worked out, to catch formulas that
// depend on themselves.
func (s Sheet) value(cell string, path []string) (float64, error) {
	for _, p := range path {
		if p == cell {
			return 0, errors.New("loops back")
		}
	}
	raw := strings.TrimSpace(s[cell])
	if raw == "" {
		return 0, nil
	}
	formula, ok := strings.CutPrefix(raw, "=")
	if !ok {
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return 0, fmt.Errorf("%s is text", cell)
		}
		return v, nil
	}
	expr, err := parser.ParseExpr(formula)
	if err != nil {
		return 0, errors.New("unfinished")
	}
	return s.eval(expr, append(path, cell))
}

// eval walks the expression that go/parser read. Anything it does not list is refused.
func (s Sheet) eval(e ast.Expr, path []string) (float64, error) {
	switch e := e.(type) {
	case *ast.BasicLit:
		return strconv.ParseFloat(e.Value, 64)
	case *ast.ParenExpr:
		return s.eval(e.X, path)
	case *ast.Ident:
		return s.value(strings.ToUpper(e.Name), path)
	case *ast.UnaryExpr:
		v, err := s.eval(e.X, path)
		if e.Op == token.SUB {
			v = -v
		}
		return v, err
	case *ast.CallExpr:
		if name, ok := e.Fun.(*ast.Ident); ok && name.Name == "sum" {
			total := 0.0
			for _, arg := range e.Args {
				v, err := s.eval(arg, path)
				if err != nil {
					return 0, err
				}
				total += v
			}
			return total, nil
		}
	case *ast.BinaryExpr:
		x, err := s.eval(e.X, path)
		if err != nil {
			return 0, err
		}
		y, err := s.eval(e.Y, path)
		if err != nil {
			return 0, err
		}
		switch e.Op {
		case token.ADD:
			return x + y, nil
		case token.SUB:
			return x - y, nil
		case token.MUL:
			return x * y, nil
		case token.QUO:
			if y == 0 {
				return 0, errors.New("divides by 0")
			}
			return x / y, nil
		}
	}
	return 0, errors.New("not supported")
}
