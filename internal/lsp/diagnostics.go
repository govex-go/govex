package lsp

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/govex-go/govex/internal/diag"
	"github.com/govex-go/govex/internal/modfile"
	"github.com/govex-go/govex/internal/parser"
	"github.com/govex-go/govex/internal/vex"
)

func (s *Server) sendDiagnostics(uri, text string, diags diag.List) {
	diags = diag.FilterIgnored(diags, text)
	lspDiags := make([]lspDiagnostic, 0, len(diags))
	var lines []string
	for _, d := range diags {
		// unusedImportDiagnostics already publishes a precise, dimmable H001 hint.
		if d.Code == "W041" {
			continue
		}
		line := d.Line - 1
		if line < 0 {
			line = 0
		}
		col := d.Col - 1
		if col < 0 {
			col = 0
		}
		endCol := col + 20
		// A diagnostic with an explicit byte range can underline the exact
		// source token. LSP uses UTF-16 code units rather than byte columns.
		if d.Line > 0 && d.Col > 0 && d.EndCol > d.Col {
			if lines == nil {
				lines = strings.Split(text, "\n")
			}
			if line < len(lines) {
				srcLine := lines[line]
				col = utf16Len(srcLine[:min(col, len(srcLine))])
				endCol = utf16Len(srcLine[:min(d.EndCol-1, len(srcLine))])
			}
		}
		sev := 1
		switch d.Severity {
		case diag.Warning:
			sev = 2
		case diag.Information:
			sev = 3
		case diag.Hint:
			sev = 4
		}
		msg := d.Message
		if len(d.Hints) > 0 {
			msg += "\n" + strings.Join(d.Hints, "\n")
		}
		lspDiags = append(lspDiags, lspDiagnostic{
			Range: lspRange{
				Start: lspPosition{Line: line, Character: col},
				End:   lspPosition{Line: line, Character: endCol},
			},
			Severity: sev,
			Code:     d.Code,
			Source:   "vex",
			Message:  msg,
		})
	}

	lspDiags = append(lspDiags, s.unusedImportDiagnostics(uri, text)...)

	s.sendNotification("textDocument/publishDiagnostics", map[string]any{
		"uri":         uri,
		"diagnostics": lspDiags,
	})
}

// ValidateDocument validates a .gox or _mod.gox file in memory and returns structured diagnostics.
func ValidateDocument(filePath, text string) diag.List {
	base := filepath.Base(filePath)
	if modfile.IsModFile(base) {
		mf, err := modfile.ParseWithName(base, text)
		if err != nil {
			var list diag.List
			if errors.As(err, &list) {
				return list
			}
			return diag.List{
				{File: base, Line: 1, Code: "E010", Severity: diag.Error, Message: err.Error()},
			}
		}
		if filePath != "" {
			mf.RootDir = filepath.Dir(filePath)
			return mf.ValidatePaths()
		}
		return nil
	}

	astFile, err := parser.Parse(text)
	if err != nil {
		var d diag.Diagnostic
		if errors.As(err, &d) {
			d.File = base
			return diag.List{d}
		}
		line := extractLineFromErr(err.Error())
		return diag.List{{
			File:     base,
			Line:     line,
			Code:     "E000",
			Severity: diag.Error,
			Message:  err.Error(),
		}}
	}

	opts := vex.DefaultOptions()
	opts.SourceFile = filePath
	if filePath != "" {
		opts.SourceDir = filepath.Dir(filePath)
		if mf := findModFileUp(filepath.Dir(filePath)); mf != nil {
			opts.ModFile = mf
			opts.GenModule = "__gox_internal__"
			opts.ProjectDir = mf.RootDir
		}
	}

	if _, err := vex.Compile(astFile, opts); err != nil {
		var list diag.List
		if errors.As(err, &list) {
			return list
		}
		var single diag.Diagnostic
		if errors.As(err, &single) {
			return diag.List{single}
		}
		return diag.List{{
			File:     base,
			Line:     1,
			Code:     "E000",
			Severity: diag.Error,
			Message:  err.Error(),
		}}
	}
	return vex.Lint(astFile, opts)
}

func extractLineFromErr(msg string) int {
	if idx := strings.Index(msg, "line "); idx != -1 {
		rest := msg[idx+5:]
		end := 0
		for end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
			end++
		}
		if n, err := strconv.Atoi(rest[:end]); err == nil && n > 0 {
			return n
		}
	}
	return 1
}

// typecheckGoInProject compiles the project's .gox workspace and maps any Go compiler type errors
// back to the corresponding line in the open .gox file.
func (m *goplsManager) typecheckGoInProject(filePath, goxText string) diag.List {
	return m.typecheckGoInProjectContext(context.Background(), filePath, goxText)
}

func (m *goplsManager) typecheckGoInProjectContext(
	ctx context.Context,
	filePath, goxText string,
) diag.List {
	projDir := findProjectRoot(filepath.Dir(filePath))
	if projDir == "" {
		return nil
	}
	lock := m.projectBuildLock(projDir)
	lock.Lock()
	defer lock.Unlock()
	if ctx.Err() != nil {
		return nil
	}
	b, err := m.newBuilder(projDir)
	if err != nil {
		return nil
	}
	if !b.HasCustomMain {
		// Build compiles the GoX sources before generating the main and running go build.
		if _, err := b.BuildContext(ctx, os.DevNull, true); err != nil {
			return parseGoCompilerErrors(err.Error(), filePath, goxText, b.GenDir, projDir)
		}
		return nil
	}

	// A custom main invokes go build directly, so compile its GoX sources here.
	if _, _, _, err := b.CompileGox(); err != nil {
		return nil
	}
	cmd := exec.CommandContext(ctx, "go", "build", "-o", os.DevNull, ".")
	if ctx.Done() != nil {
		cmd.WaitDelay = time.Second
	}
	cmd.Dir = b.ProjectDir
	out, err := cmd.CombinedOutput()
	if err == nil {
		return nil
	}
	return parseGoCompilerErrors(string(out), filePath, goxText, b.GenDir, projDir)
}

func findProjectRoot(startDir string) string {
	dir, err := filepath.Abs(startDir)
	if err != nil {
		return ""
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "_app.gox")); err == nil {
			return dir
		}
		if _, err := os.Stat(filepath.Join(dir, "core", "App.gox")); err == nil {
			return dir
		}
		if _, err := os.Stat(filepath.Join(dir, modfile.FileName)); err == nil {
			return dir
		}
		if _, err := os.Stat(filepath.Join(dir, modfile.AltFileName)); err == nil {
			return dir
		}
		if _, err := os.Stat(filepath.Join(dir, "main.go")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// parseGoCompilerErrors accepts project-relative .gox locations from Builder.Build
// and maps generated Go locations from custom builds back to the open .gox file.
func parseGoCompilerErrors(output, goxFilePath, goxText, genDir, projectDir string) diag.List {
	stem := strings.TrimLeft(strings.TrimSuffix(filepath.Base(goxFilePath), ".gox"), "_")
	if stem == "" {
		stem = "app"
	}
	base := strings.ToLower(stem) + "_gox.go"
	projectPath, _ := filepath.Rel(projectDir, goxFilePath)
	goxLines := strings.Split(goxText, "\n")

	var out diag.List
	for _, rawLine := range strings.Split(output, "\n") {
		parts := strings.SplitN(strings.TrimSpace(rawLine), ":", 4)
		if len(parts) < 4 {
			continue
		}
		line, err := strconv.Atoi(parts[1])
		if err != nil || line <= 0 {
			continue
		}

		path := filepath.FromSlash(parts[0])
		if path != projectPath {
			if filepath.Base(path) != base {
				continue
			}
			// Custom Go builds still report generated paths.
			genFile := filepath.Join(filepath.Dir(genDir), path)
			if _, statErr := os.Stat(genFile); statErr != nil {
				genFile = filepath.Join(genDir, strings.TrimPrefix(parts[0], "gen/"))
			}
			line = mapGenLineToGoxLine(genFile, line, goxLines)
		}
		out = append(out, diag.Diagnostic{
			File:     filepath.Base(goxFilePath),
			Line:     line,
			Col:      1,
			Code:     "GO",
			Severity: diag.Error,
			Message:  strings.TrimSpace(parts[3]),
		})
	}
	return out
}

func mapGenLineToGoxLine(genFile string, genLineNum int, goxLines []string) int {
	data, err := os.ReadFile(genFile)
	if err != nil {
		return 1
	}
	genLines := strings.Split(string(data), "\n")
	if genLineNum < 1 || genLineNum > len(genLines) {
		return 1
	}
	needle := strings.TrimSpace(genLines[genLineNum-1])
	if needle == "" {
		return 1
	}
	for i, gl := range goxLines {
		if strings.TrimSpace(gl) == needle {
			return i + 1
		}
	}
	// Fallback: partial match (e.g. rewritten import path `"github.com/.../pkg/styles"`)
	for i, gl := range goxLines {
		if strings.Contains(needle, "pkg/styles") && strings.Contains(gl, "styles") {
			return i + 1
		}
		if len(needle) > 6 && strings.Contains(gl, needle[:min(len(needle), 16)]) {
			return i + 1
		}
	}
	return 1
}

// unusedImportDiagnostics returns Hint diagnostics with DiagnosticTag.Unnecessary
// for imports that are not referenced in the document.
func (s *Server) unusedImportDiagnostics(uri, text string) []lspDiagnostic {
	astFile, err := parser.Parse(text)
	if err != nil {
		return nil
	}
	lines := strings.Split(text, "\n")
	// Build a "searchable" version of the text: comments and string literals removed,
	// and the import lines blanked out, so references inside them don't count as usage.
	searchable := stripCommentsAndStrings(text)
	searchableLines := strings.Split(searchable, "\n")
	starts := lineStartOffsets(lines)

	blankSpan := func(startOff, endOff int) {
		if startOff < 0 {
			startOff = 0
		}
		if endOff > len(text) {
			endOff = len(text)
		}
		if startOff >= endOff || len(searchableLines) == 0 {
			return
		}
		startLine, startCol := offsetToLineCol(starts, startOff)
		endLine, endCol := offsetToLineCol(starts, endOff-1)
		if startLine < 0 {
			startLine = 0
		}
		if endLine >= len(searchableLines) {
			endLine = len(searchableLines) - 1
		}
		for l := startLine; l <= endLine; l++ {
			from, to := 0, len(searchableLines[l])
			if l == startLine {
				from = startCol
			}
			if l == endLine {
				to = endCol + 1
			}
			if from < 0 {
				from = 0
			}
			if to > len(searchableLines[l]) {
				to = len(searchableLines[l])
			}
			if from < to {
				searchableLines[l] = searchableLines[l][:from] + strings.Repeat(" ", to-from) + searchableLines[l][to:]
			}
		}
	}
	blankLine := func(line int) {
		if line < 0 || line >= len(searchableLines) {
			return
		}
		searchableLines[line] = strings.Repeat(" ", len(searchableLines[line]))
	}

	// Blank every import declaration first so symbols inside one import never
	// count as usage of another (or of themselves).
	for _, imp := range astFile.GoxImports {
		line := imp.Line - 1
		if imp.IsNamed && imp.End > imp.Start && imp.End <= len(text) && line >= 0 && line < len(starts) {
			blankSpan(starts[line], imp.End+1)
		} else {
			blankLine(line)
		}
	}
	for _, imp := range astFile.GoImports {
		blankLine(imp.Line - 1)
	}

	type importCheck struct {
		symbol string
		line   int
		col    int
	}
	var checks []importCheck
	locateFallback := func(imp parser.GoxImport, symbol string) (int, int) {
		if imp.End > imp.Start && imp.Start >= 0 && imp.End <= len(text) {
			if idx := indexIdentInString(text[imp.Start:imp.End], symbol); idx >= 0 {
				return offsetToLineCol(starts, imp.Start+idx)
			}
		}
		line := imp.Line - 1
		if line < 0 {
			line = 0
		}
		if line >= len(lines) {
			line = len(lines) - 1
		}
		col := 0
		if line >= 0 {
			col = strings.Index(lines[line], symbol)
			if col < 0 {
				col = 0
			}
		}
		return line, col
	}

	for _, imp := range astFile.GoxImports {
		if imp.IsExport || imp.IsCSS {
			continue
		}
		spans := importItemSpans(text, imp)
		for idx, item := range imp.Items {
			sym := item.Alias
			if sym == "" {
				sym = item.Name
			}
			if sym == "" {
				continue
			}
			line, col := 0, 0
			if idx < len(spans) && spans[idx].local == sym {
				line, col = offsetToLineCol(starts, spans[idx].offset)
			} else {
				line, col = locateFallback(imp, sym)
			}
			if line < 0 || line >= len(lines) {
				line = 0
			}
			if col < 0 {
				col = 0
			}
			checks = append(checks, importCheck{symbol: sym, line: line, col: col})
		}
	}
	for _, imp := range astFile.GoImports {
		sym := imp.Alias
		if sym == "" {
			sym = goImportDefaultName(imp.Path)
		}
		line := imp.Line - 1
		if line < 0 {
			line = 0
		}
		if line >= len(lines) {
			line = len(lines) - 1
		}
		col := 0
		if line >= 0 {
			col = strings.Index(lines[line], sym)
			if col < 0 {
				col = 0
			}
		}
		checks = append(checks, importCheck{symbol: sym, line: line, col: col})
	}

	var out []lspDiagnostic
	for _, c := range checks {
		if c.symbol == "" {
			continue
		}
		if containsIdent(searchableLines, c.symbol) {
			continue
		}
		out = append(out, lspDiagnostic{
			Range: lspRange{
				Start: lspPosition{Line: c.line, Character: c.col},
				End:   lspPosition{Line: c.line, Character: c.col + len(c.symbol)},
			},
			Severity: 4, // Hint
			Code:     "H001",
			Source:   "vex",
			Message:  "unused import: " + c.symbol,
			Tags:     []int{1}, // DiagnosticTag.Unnecessary
		})
	}
	return out
}

func goImportDefaultName(path string) string {
	p := strings.Trim(path, `"`)
	if i := strings.LastIndex(p, "/"); i >= 0 {
		p = p[i+1:]
	}
	return p
}

// containsIdent reports whether symbol appears as a whole identifier in any line.
func containsIdent(lines []string, symbol string) bool {
	for _, line := range lines {
		idx := 0
		for {
			i := strings.Index(line[idx:], symbol)
			if i < 0 {
				break
			}
			start := idx + i
			end := start + len(symbol)
			beforeOK := start == 0 || !isIdentChar(line[start-1])
			afterOK := end >= len(line) || !isIdentChar(line[end])
			if beforeOK && afterOK {
				return true
			}
			idx = start + 1
		}
	}
	return false
}

func isIdentChar(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}

// stripCommentsAndStrings removes Go/JS line comments, block comments, and quoted string
// literals, replacing them with spaces while preserving line structure.
func stripCommentsAndStrings(text string) string {
	var b strings.Builder
	b.Grow(len(text))
	i := 0
	for i < len(text) {
		c := text[i]
		// Line comment
		if c == '/' && i+1 < len(text) && text[i+1] == '/' {
			for i < len(text) && text[i] != '\n' {
				b.WriteByte(' ')
				i++
			}
			continue
		}
		// Block comment
		if c == '/' && i+1 < len(text) && text[i+1] == '*' {
			for i < len(text) {
				if text[i] == '*' && i+1 < len(text) && text[i+1] == '/' {
					b.WriteString("  ")
					i += 2
					break
				}
				if text[i] == '\n' {
					b.WriteByte('\n')
				} else {
					b.WriteByte(' ')
				}
				i++
			}
			continue
		}
		// Go raw string: only a backtick closes the literal.
		if c == '`' {
			b.WriteByte(' ')
			i++
			for i < len(text) {
				ch := text[i]
				i++
				if ch == '\n' {
					b.WriteByte('\n')
				} else {
					b.WriteByte(' ')
				}
				if ch == '`' {
					break
				}
			}
			continue
		}
		// Double-quoted string (stop at newline so an unclosed quote cannot swallow the file)
		if c == '"' {
			b.WriteByte(' ')
			i++
			for i < len(text) {
				if text[i] == '\\' && i+1 < len(text) {
					if text[i+1] == '\n' {
						b.WriteString(" \n")
						i += 2
						continue
					}
					b.WriteString("  ")
					i += 2
					continue
				}
				if text[i] == '"' {
					b.WriteByte(' ')
					i++
					break
				}
				if text[i] == '\n' {
					b.WriteByte('\n')
					i++
					break
				}
				b.WriteByte(' ')
				i++
			}
			continue
		}
		// Single-quoted rune literal (avoid swallowing JSX text apostrophes like "Here's" or "d'urgence")
		if c == '\'' {
			if i == 0 || !isIdentChar(text[i-1]) {
				j := i + 1
				limit := i + 13
				if limit > len(text) {
					limit = len(text)
				}
				end := -1
				for j < limit && text[j] != '\n' {
					if text[j] == '\\' && j+1 < len(text) && text[j+1] != '\n' {
						j += 2
						continue
					}
					if text[j] == '\'' {
						end = j
						break
					}
					j++
				}
				if end > i {
					for k := i; k <= end; k++ {
						b.WriteByte(' ')
					}
					i = end + 1
					continue
				}
			}
			b.WriteByte('\'')
			i++
			continue
		}
		b.WriteByte(c)
		i++
	}
	return b.String()
}
