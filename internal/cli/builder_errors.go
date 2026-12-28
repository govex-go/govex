package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/govex-go/govex/internal/vex"
)

func (b *Builder) remapGoBuildErrors(rawOut, buildDir string) string {
	if len(b.sources) == 0 {
		return rawOut
	}
	type goxTarget struct {
		path    string
		lineMap *vex.LineMap
	}
	genToGox := make(map[string]goxTarget, len(b.sources))
	for key, src := range b.sources {
		if src != nil && src.output != "" {
			genToGox[filepath.Clean(src.output)] = goxTarget{path: key.path, lineMap: src.lineMap}
		}
	}
	if len(genToGox) == 0 {
		return rawOut
	}

	lines := strings.Split(rawOut, "\n")
	goxCache := make(map[string][]string)
	genCache := make(map[string][]string)
	readLines := func(cache map[string][]string, p string) []string {
		if ls, ok := cache[p]; ok {
			return ls
		}
		data, err := os.ReadFile(p)
		if err != nil {
			cache[p] = nil
			return nil
		}
		ls := strings.Split(string(data), "\n")
		cache[p] = ls
		return ls
	}

	for i, rawLine := range lines {
		trimmed := strings.TrimSpace(rawLine)
		parts := strings.SplitN(trimmed, ":", 4)
		if len(parts) < 4 {
			continue
		}
		genLineNum, err := strconv.Atoi(parts[1])
		colNum, colErr := strconv.Atoi(parts[2])
		if err != nil || genLineNum <= 0 || colErr != nil {
			continue
		}
		cand := parts[0]
		if !filepath.IsAbs(cand) {
			cand = filepath.Join(buildDir, cand)
		}
		target, ok := genToGox[filepath.Clean(cand)]
		if !ok {
			continue
		}
		relGox, relErr := filepath.Rel(b.ProjectDir, target.path)
		if relErr != nil {
			relGox = target.path
		}
		mappedLine := mapGenLineToGox(readLines(genCache, filepath.Clean(cand)), genLineNum, colNum, readLines(goxCache, target.path), strings.TrimSpace(parts[3]), target.lineMap)
		indent := rawLine[:len(rawLine)-len(strings.TrimLeft(rawLine, " \t"))]
		lines[i] = fmt.Sprintf("%s%s:%d:%s:%s", indent, filepath.ToSlash(relGox), mappedLine, parts[2], parts[3])
	}
	return strings.Join(lines, "\n")
}

func mapGenLineToGox(genLines []string, genLineNum, genCol int, goxLines []string, errMsg string, lm *vex.LineMap) int {
	if len(goxLines) == 0 {
		return 1
	}
	var genLine, needle string
	if genLineNum >= 1 && genLineNum <= len(genLines) {
		genLine = genLines[genLineNum-1]
		needle = strings.TrimSpace(genLine)
	}
	if lr, ok := lm.Range(genLineNum); ok {
		if line := matchSpanLine(lr.Spans, genLine, genCol); line > 0 {
			return line
		}
		if lr.Start == lr.End {
			return lr.Start
		}
		if line := matchGoxLineInRange(needle, goxLines, errMsg, lr.Start, lr.End); line > 0 {
			return line
		}
		return lr.Start
	}
	if line := matchGoxLineInRange(needle, goxLines, errMsg, 1, len(goxLines)); line > 0 {
		return line
	}
	return 1
}

func matchSpanLine(spans []vex.LineSpan, genLine string, genCol int) int {
	if len(spans) == 0 || genCol <= 0 || genLine == "" {
		return 0
	}
	colIdx, bestLine, bestLen := genCol-1, 0, 0
	for _, sp := range spans {
		snippet, _, _ := strings.Cut(sp.Snippet, "\n")
		snippet = strings.TrimSpace(snippet)
		if snippet == "" {
			continue
		}
		for off := 0; ; {
			idx := strings.Index(genLine[off:], snippet)
			if idx == -1 {
				break
			}
			start := off + idx
			if colIdx >= start && colIdx <= start+len(snippet) && (bestLine == 0 || len(snippet) < bestLen) {
				bestLine, bestLen = sp.Line, len(snippet)
			}
			off = start + 1
		}
	}
	return bestLine
}

func matchGoxLineInRange(needle string, goxLines []string, errMsg string, startLine, endLine int) int {
	startLine, endLine = max(1, startLine), min(len(goxLines), endLine)
	if needle != "" {
		for i := startLine - 1; i < endLine; i++ {
			if strings.TrimSpace(goxLines[i]) == needle {
				return i + 1
			}
		}
	}
	if fields := strings.Fields(errMsg); len(fields) > 0 {
		tok := strings.Trim(fields[0], "`\"'():;,")
		if len(tok) >= 2 && (strings.Contains(tok, ".") || isIdentToken(tok)) {
			for i := startLine - 1; i < endLine; i++ {
				if strings.Contains(goxLines[i], tok) {
					return i + 1
				}
			}
		}
	}
	if len(needle) > 6 {
		prefix := needle[:min(len(needle), 16)]
		for i := startLine - 1; i < endLine; i++ {
			if strings.Contains(goxLines[i], prefix) {
				return i + 1
			}
		}
	}
	return 0
}

func isIdentToken(s string) bool {
	for i, r := range s {
		if !(r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (i > 0 && r >= '0' && r <= '9')) {
			return false
		}
	}
	return s != ""
}

// findRootGox locates the project's entrypoint `.gox` file (`_app.gox` or `App.gox`):
//  1. `root` (or `app` / `route`) alias in `_mod.gox` or `_mods.gox`
//  2. `_app.gox`
//  3. `core/App.gox`
//  4. `src/App.gox`
//  5. `App.gox`
