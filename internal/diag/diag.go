package diag

import (
	"fmt"
	"strings"
)

// Severity distinguishes fatal compiler errors from non-fatal warnings.
type Severity string

const (
	Error       Severity = "error"
	Warning     Severity = "warning"
	Information Severity = "information"
	Hint        Severity = "hint"
)

// Diagnostic represents a structured Vex / GoX compiler diagnostic.
type Diagnostic struct {
	File     string
	Line     int
	Col      int
	EndCol   int // Optional exclusive byte column on Line (one-based, like Col); zero if unspecified.
	Code     string
	Severity Severity
	Message  string
	Hints    []string
}

// Format renders the diagnostic in the canonical GoX format:
//
//	App.gox:3:6  E001 unknown alias "uii" in _mod.gox
//	             available aliases: root, ui, css
//	             did you mean "ui"?
func (d Diagnostic) Format() string {
	loc := d.File
	if loc == "" {
		loc = "<input>"
	}
	if d.Line > 0 {
		if d.Col > 0 {
			loc = fmt.Sprintf("%s:%d:%d", loc, d.Line, d.Col)
		} else {
			loc = fmt.Sprintf("%s:%d", loc, d.Line)
		}
	}

	var b strings.Builder
	fmt.Fprintf(&b, "%s  %s %s", loc, d.Code, d.Message)
	if len(d.Hints) > 0 {
		indent := strings.Repeat(" ", len(loc)+2)
		for _, h := range d.Hints {
			fmt.Fprintf(&b, "\n%s%s", indent, h)
		}
	}
	return b.String()
}

func (d Diagnostic) Error() string {
	return d.Format()
}

// List is a collection of diagnostics that implements the error interface.
type List []Diagnostic

func (l List) HasErrors() bool {
	for _, d := range l {
		if d.Severity == Error || d.Severity == "" {
			return true
		}
	}
	return false
}

func (l List) Errors() List {
	var out List
	for _, d := range l {
		if d.Severity == Error || d.Severity == "" {
			out = append(out, d)
		}
	}
	return out
}

func (l List) Warnings() List {
	var out List
	for _, d := range l {
		if d.Severity == Warning {
			out = append(out, d)
		}
	}
	return out
}

func (l List) ContainsCode(code string) bool {
	for _, d := range l {
		if d.Code == code {
			return true
		}
	}
	return false
}

func (l List) Error() string {
	var parts []string
	for _, d := range l {
		parts = append(parts, d.Format())
	}
	return strings.Join(parts, "\n")
}

// DidYouMean returns the closest candidate within Levenshtein distance <= 2, or "".
func DidYouMean(input string, candidates []string) string {
	best := ""
	bestDist := 3 // max accepted distance is 2
	inLower := strings.ToLower(input)
	for _, c := range candidates {
		d := levenshtein(inLower, strings.ToLower(c))
		if d < bestDist {
			bestDist = d
			best = c
		}
	}
	return best
}

func levenshtein(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	la, lb := len(ra), len(rb)
	if la == 0 {
		return lb
	}
	if lb == 0 {
		return la
	}
	prev := make([]int, lb+1)
	curr := make([]int, lb+1)
	for j := 0; j <= lb; j++ {
		prev[j] = j
	}
	for i := 1; i <= la; i++ {
		curr[0] = i
		for j := 1; j <= lb; j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			del := prev[j] + 1
			ins := curr[j-1] + 1
			sub := prev[j-1] + cost
			m := del
			if ins < m {
				m = ins
			}
			if sub < m {
				m = sub
			}
			curr[j] = m
		}
		prev, curr = curr, prev
	}
	return prev[lb]
}
