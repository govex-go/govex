package vex

import (
	"fmt"
	"strings"
	"unicode"
)

// translateHandlerExpr converts JSX event expressions into a Go call statement:
//   - `onCreate`                        -> `onCreate()`
//   - `() => onRename(item.ID, title)`  -> `onRename(item.ID, title)`
// func translateHandlerExpr(expr string) string {
// 	_, body := translateEventHandler(expr)
// 	return body
// }

// translateEventHandler extracts an optional single arrow parameter name along with the Go body statement.
// For example `(v) => query = v` returns ("v", "query = v"), while `() => save()` returns ("", "save()").
func translateEventHandler(expr string) (string, string) {
	expr = strings.TrimSpace(expr)
	if idx := strings.Index(expr, "=>"); idx != -1 {
		lhs := strings.TrimSpace(expr[:idx])
		body := strings.TrimSpace(expr[idx+2:])
		if strings.HasPrefix(lhs, "(") && strings.HasSuffix(lhs, ")") {
			lhs = strings.TrimSpace(lhs[1 : len(lhs)-1])
		}
		if lhs != "" {
			fields := strings.Fields(lhs)
			if len(fields) >= 1 && isSimpleIdent(fields[0]) && fields[0] != "_" {
				return fields[0], body
			}
		}
		return "", body
	}
	// If it's a bare identifier (function reference), invoke it
	if isSimpleIdent(expr) {
		return "", expr + "()"
	}
	return "", expr
}

// translateExpr converts JSX sugar like `cond ? a : b` into `goxrt.Ternary(cond, a, b)`.
func translateExpr(expr string) string {
	expr = strings.TrimSpace(expr)
	qIdx, cIdx := findTopLevelTernary(expr)
	if qIdx != -1 && cIdx != -1 {
		cond := strings.TrimSpace(expr[:qIdx])
		ifTrue := strings.TrimSpace(expr[qIdx+1 : cIdx])
		ifFalse := strings.TrimSpace(expr[cIdx+1:])
		return fmt.Sprintf("goxrt.Ternary(%s, %s, %s)", cond, translateExpr(ifTrue), translateExpr(ifFalse))
	}
	return expr
}

func findTopLevelTernary(s string) (int, int) {
	depth := 0
	inStr := byte(0)
	qIdx, nested := -1, 0
	for i := 0; i < len(s); i++ {
		ch := s[i]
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
		if ch == '"' || ch == '\'' || ch == '`' {
			inStr = ch
			continue
		}
		switch ch {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth > 0 {
				depth--
			}
		case '?':
			if depth == 0 && qIdx == -1 {
				qIdx = i
			} else if depth == 0 {
				nested++ // a ? b ? c : d : e
			}
		case ':':
			if depth == 0 && nested > 0 {
				nested--
			} else if depth == 0 && qIdx != -1 {
				return qIdx, i
			}
		}
	}
	return -1, -1
}

func isIdentChar(ch byte) bool {
	r := rune(ch)
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}

func isSimpleIdent(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !isIdentChar(s[i]) && s[i] != '.' {
			return false
		}
	}
	return true
}

func lowerFirst(s string) string {
	if s == "" {
		return ""
	}
	r := []rune(s)
	r[0] = unicode.ToLower(r[0])
	return string(r)
}

func upperFirst(s string) string {
	if s == "" {
		return ""
	}
	r := []rune(s)
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}
