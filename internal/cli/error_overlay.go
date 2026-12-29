package cli

import (
	_ "embed"
	"html/template"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

//go:embed error_overlay.html
var errorOverlayHTML string

var errorOverlayTmpl = template.Must(template.New("overlay").Parse(errorOverlayHTML))

// buildProblem is the first problem in a build error, with the code around it.
type buildProblem struct {
	Label   string // which step failed
	Message string
	Hint    string
	File    string // relative to the project, "" when the error names no file in it
	Line    int
	Code    []codeLine
	Output  string // the whole error, as the terminal shows it
}

type codeLine struct {
	N     int
	Parts []codePart
	Bad   bool
}

type codePart struct {
	Text string
	Mark bool
}

const codeAround = 3 // lines shown before and after the failing one

var (
	goErrorRE  = regexp.MustCompile(`(?m)^\s*(\S.*?\.(?:gox|go)):(\d+)(?::\d+)?: (.+)$`)
	vexErrorRE = regexp.MustCompile(`(?s)vex \w+ (.+?\.gox): (.+)`)
	vexLineRE  = regexp.MustCompile(`^(?:line |\S+\.gox:)(\d+)(?::\d+)?:?\s+`)
	vexCodeRE  = regexp.MustCompile(`^[EW]\d{3}\s+`)
	undefRE    = regexp.MustCompile(`^undefined: (?:\w+\.)*(\w+)`)
)

// newBuildProblem reads the place of the error out of message.
func newBuildProblem(projectDir, stage, message string) buildProblem {
	message = strings.TrimSpace(strings.ReplaceAll(message, "\r\n", "\n"))
	p := buildProblem{Output: message}
	switch stage {
	case "Vex Parse Error":
		p.Label = "Vex could not read this file"
	case "Vex Compile Error":
		p.Label = "Vex could not compile this file"
	case "Go Build Error":
		p.Label = "Go could not build this app"
	default:
		p.Label = "The app did not start"
	}

	file, text := "", message
	if m := goErrorRE.FindStringSubmatch(message); m != nil && strings.Contains(stage, "Go") {
		file, text = m[1], m[3]
		p.Line, _ = strconv.Atoi(m[2])
	} else if m := vexErrorRE.FindStringSubmatch(message); m != nil {
		file, text = m[1], m[2]
		if at := vexLineRE.FindStringSubmatch(text); at != nil {
			p.Line, _ = strconv.Atoi(at[1])
			text = text[len(at[0]):]
		}
		text = vexCodeRE.ReplaceAllString(text, "")
	}
	p.Message, p.Hint, _ = strings.Cut(text, "\n")
	p.Hint = strings.Join(strings.Fields(p.Hint), " ")
	p.File, p.Code = codeFrame(projectDir, file, p.Line, p.Message)
	if p.File == "" {
		p.Line, p.Hint = 0, "" // The output is shown in full instead.
	}
	return p
}

// codeFrame returns the lines around line of file, without the indent they share.
func codeFrame(projectDir, file string, line int, message string) (string, []codeLine) {
	if file == "" || line < 1 {
		return "", nil
	}
	abs := filepath.FromSlash(file)
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(projectDir, abs)
	}
	rel, err := filepath.Rel(projectDir, abs)
	if err != nil || !filepath.IsLocal(rel) {
		return "", nil
	}
	src, err := os.ReadFile(abs)
	if err != nil {
		return "", nil
	}
	lines := strings.Split(strings.ReplaceAll(string(src), "\r\n", "\n"), "\n")
	if line > len(lines) {
		return "", nil
	}
	name := ""
	if m := undefRE.FindStringSubmatch(message); m != nil {
		name = m[1]
	}
	from, to := max(1, line-codeAround), min(len(lines), line+codeAround)
	indent := -1
	shown := make([]string, 0, to-from+1)
	for _, s := range lines[from-1 : to] {
		s = strings.ReplaceAll(strings.TrimRight(s, " \t"), "\t", "    ")
		if own := len(s) - len(strings.TrimLeft(s, " ")); s != "" && (indent < 0 || own < indent) {
			indent = own
		}
		shown = append(shown, s)
	}
	code := make([]codeLine, len(shown))
	for i, s := range shown {
		if s != "" {
			s = s[indent:]
		}
		n := from + i
		code[i] = codeLine{N: n, Bad: n == line, Parts: []codePart{{Text: s}}}
		if n == line && name != "" {
			code[i].Parts = markWord(s, name)
		}
	}
	return filepath.ToSlash(rel), code
}

// markWord splits s so that every whole word equal to word is on its own.
func markWord(s, word string) []codePart {
	var parts []codePart
	last := 0
	for _, at := range regexp.MustCompile(`\b`+regexp.QuoteMeta(word)+`\b`).FindAllStringIndex(s, -1) {
		if at[0] > last {
			parts = append(parts, codePart{Text: s[last:at[0]]})
		}
		parts = append(parts, codePart{Text: s[at[0]:at[1]], Mark: true})
		last = at[1]
	}
	return append(parts, codePart{Text: s[last:]})
}

// RenderErrorOverlayHTML returns the page that govex dev shows in place of an app that does
// not build. It has the failing code, and reloads when /_gox/dev-status reports a change.
func RenderErrorOverlayHTML(projectDir, stage, message string) string {
	var b strings.Builder
	if err := errorOverlayTmpl.Execute(&b, newBuildProblem(projectDir, stage, message)); err != nil {
		return template.HTMLEscapeString(message)
	}
	return b.String()
}
