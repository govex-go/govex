package vex

import (
	"bytes"
	"fmt"
	"go/scanner"
	"go/token"
	"strings"
)

// LineSpan associates a generated Go expression snippet with a 1-based .gox line.
type LineSpan struct {
	Snippet string
	Line    int
}

// LineRange identifies the 1-based .gox source line range for a generated Go line.
type LineRange struct {
	Start int
	End   int
	Spans []LineSpan
}

// LineMap maps 1-based generated Go lines to 1-based .gox source line ranges.
type LineMap struct {
	Lines []LineRange
}

// Range returns the mapped .gox source line range for a 1-based generated Go line.
func (m *LineMap) Range(genLine int) (LineRange, bool) {
	if m == nil || genLine < 1 || genLine > len(m.Lines) {
		return LineRange{}, false
	}
	lr := m.Lines[genLine-1]
	return lr, lr.Start > 0
}

func (c *compiler) beginLine(w *bytes.Buffer, start, end int, spans ...LineSpan) {
	if start <= 0 {
		return
	}
	if end < start {
		end = start
	}
	spanID := -1
	if len(spans) > 0 {
		spanID = len(c.lineSpans)
		c.lineSpans = append(c.lineSpans, spans)
	}
	fmt.Fprintf(w, "\n// __goxL:%d:%d:%d\n", start, end, spanID)
}

func (c *compiler) endLine(w *bytes.Buffer, start int) {
	if start > 0 {
		w.WriteString("\n// __/goxL\n")
	}
}

func recordAttrSpan(spans *[]LineSpan, maxLine *int, baseLine, attrLine int, snippet, rawVal string) {
	if attrLine > *maxLine {
		*maxLine = attrLine
	}
	if end := attrLine + strings.Count(rawVal, "\n"); end > *maxLine {
		*maxLine = end
	}
	if attrLine > 0 && attrLine != baseLine && snippet != "" {
		*spans = append(*spans, LineSpan{Snippet: snippet, Line: attrLine})
	}
}

type lineMarker struct {
	isEnd            bool
	start, end, span int
}

func parseLineMarker(lit string) (lineMarker, bool) {
	if !strings.HasPrefix(lit, "//") {
		return lineMarker{}, false
	}
	body := strings.TrimSpace(strings.TrimPrefix(lit, "//"))
	if body == "__/goxL" {
		return lineMarker{isEnd: true}, true
	}
	var s, e, sp int
	if n, err := fmt.Sscanf(body, "__goxL:%d:%d:%d", &s, &e, &sp); err == nil && n == 3 && s > 0 && e >= s {
		return lineMarker{start: s, end: e, span: sp}, true
	}
	return lineMarker{}, false
}

func extractLineMap(src []byte, allSpans [][]LineSpan) ([]byte, *LineMap) {
	fset := token.NewFileSet()
	tf := fset.AddFile("", fset.Base(), len(src))
	var sc scanner.Scanner
	sc.Init(tf, src, nil, scanner.ScanComments)
	markers := make(map[int]lineMarker)
	for {
		pos, tok, lit := sc.Scan()
		if tok == token.EOF {
			break
		}
		if tok == token.COMMENT {
			if m, ok := parseLineMarker(lit); ok {
				markers[fset.Position(pos).Line-1] = m
			}
		}
	}
	origLines := bytes.Split(src, []byte("\n"))
	clean := make([][]byte, 0, len(origLines))
	lm := &LineMap{Lines: make([]LineRange, 0, len(origLines))}
	var stack []LineRange
	justRemoved := false
	for i, line := range origLines {
		if m, ok := markers[i]; ok && strings.HasPrefix(strings.TrimSpace(string(line)), "//") {
			if m.isEnd && len(stack) > 0 {
				stack = stack[:len(stack)-1]
			} else if !m.isEnd {
				var spans []LineSpan
				if m.span >= 0 && m.span < len(allSpans) {
					spans = allSpans[m.span]
				}
				stack = append(stack, LineRange{Start: m.start, End: m.end, Spans: spans})
			}
			justRemoved = true
			continue
		}
		if justRemoved && !(i == len(origLines)-1 && len(line) == 0) && len(bytes.TrimSpace(line)) == 0 && (len(clean) == 0 || len(bytes.TrimSpace(clean[len(clean)-1])) == 0) {
			continue
		}
		if len(bytes.TrimSpace(line)) > 0 {
			justRemoved = false
		}
		clean = append(clean, line)
		if len(stack) > 0 {
			lm.Lines = append(lm.Lines, stack[len(stack)-1])
		} else {
			lm.Lines = append(lm.Lines, LineRange{})
		}
	}
	return bytes.Join(clean, []byte("\n")), lm
}
