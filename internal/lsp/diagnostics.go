package lsp

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/govex-go/govex/internal/diag"
	"github.com/govex-go/govex/internal/modfile"
	"github.com/govex-go/govex/internal/parser"
	"github.com/govex-go/govex/internal/vex"
)

func (s *Server) publishDiagnostics(uri, text string, runGoCheck bool) {
	filePath := uriToPath(uri)
	diags := ValidateDocument(filePath, text)
	if !diags.HasErrors() && runGoCheck && filePath != "" && !modfile.IsModFile(filepath.Base(filePath)) {
		diags = append(diags, s.gopls.typecheckGoInProject(filePath, text)...)
	}
	diags = diag.FilterIgnored(diags, text)
	lspDiags := make([]lspDiagnostic, 0, len(diags))
	for _, d := range diags {
		line := d.Line - 1
		if line < 0 {
			line = 0
		}
		col := d.Col - 1
		if col < 0 {
			col = 0
		}
		sev := 1
		if d.Severity == diag.Warning {
			sev = 2
		}
		msg := d.Message
		if len(d.Hints) > 0 {
			msg += "\n" + strings.Join(d.Hints, "\n")
		}
		lspDiags = append(lspDiags, lspDiagnostic{
			Range: lspRange{
				Start: lspPosition{Line: line, Character: col},
				End:   lspPosition{Line: line, Character: col + 20},
			},
			Severity: sev,
			Code:     d.Code,
			Source:   "vex",
			Message:  msg,
		})
	}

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
			return diag.List{{File: base, Line: 1, Code: "E010", Severity: diag.Error, Message: err.Error()}}
		}
		if filePath != "" {
			mf.RootDir = filepath.Dir(filePath)
			return mf.ValidatePaths()
		}
		return nil
	}

	astFile, err := parser.Parse(text)
	if err != nil {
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
	projDir := findProjectRoot(filepath.Dir(filePath))
	if projDir == "" {
		return nil
	}
	b, err := m.newBuilder(projDir)
	if err != nil {
		return nil
	}
	if !b.HasCustomMain {
		// Build compiles the GoX sources before generating the main and running go build.
		if _, err := b.Build(os.DevNull, true); err != nil {
			return parseGoCompilerErrors(err.Error(), filePath, goxText, b.GenDir, projDir)
		}
		return nil
	}

	// A custom main invokes go build directly, so compile its GoX sources here.
	if _, _, _, err := b.CompileGox(); err != nil {
		return nil
	}
	cmd := exec.Command("go", "build", "-o", os.DevNull, ".")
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
