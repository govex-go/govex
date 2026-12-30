package lsp

import (
	"fmt"
	"sort"
	"strings"

	"github.com/govex-go/govex/internal/modfile"
	"github.com/govex-go/govex/internal/parser"
)

func lineStartOffsets(lines []string) []int {
	starts := make([]int, len(lines))
	off := 0
	for i, line := range lines {
		starts[i] = off
		off += len(line) + 1
	}
	return starts
}

func offsetToLineCol(starts []int, off int) (int, int) {
	if len(starts) == 0 {
		return 0, 0
	}
	line := sort.Search(len(starts), func(i int) bool { return starts[i] > off }) - 1
	if line < 0 {
		line = 0
	}
	if line >= len(starts) {
		line = len(starts) - 1
	}
	col := off - starts[line]
	if col < 0 {
		col = 0
	}
	return line, col
}

func isIdentStart(b byte) bool {
	return b == '_' || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func indexIdentInString(s, symbol string) int {
	if symbol == "" {
		return -1
	}
	idx := 0
	for {
		i := strings.Index(s[idx:], symbol)
		if i < 0 {
			return -1
		}
		start := idx + i
		end := start + len(symbol)
		beforeOK := start == 0 || !isIdentChar(s[start-1])
		afterOK := end >= len(s) || !isIdentChar(s[end])
		if beforeOK && afterOK {
			return start
		}
		idx = start + 1
	}
}

type fromImportBlock struct {
	alias    string
	openLine int
	openCol  int
}

func parseFromBlockHeader(line string) (string, bool) {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, "from") {
		return "", false
	}
	rest := trimmed[len("from"):]
	if len(rest) == 0 || (rest[0] != ' ' && rest[0] != '\t') {
		return "", false
	}
	rest = strings.TrimSpace(rest)
	if len(rest) < 2 || rest[0] != '"' {
		return "", false
	}
	end := strings.IndexByte(rest[1:], '"')
	if end < 0 {
		return "", false
	}
	alias := rest[1 : 1+end]
	after := strings.TrimSpace(rest[1+end+1:])
	for _, action := range []string{"use", "export"} {
		if !strings.HasPrefix(after, action) {
			continue
		}
		remainder := after[len(action):]
		if len(remainder) > 0 && isIdentChar(remainder[0]) {
			continue
		}
		remainder = strings.TrimSpace(remainder)
		if strings.HasPrefix(remainder, "{") {
			return alias, true
		}
	}
	return "", false
}

// findEnclosingFromBlock reports whether (line, char) sits inside a
// `from "<alias>" use/export { ... }` brace block, including incomplete blocks
// while they are being edited.
func findEnclosingFromBlock(text string, lines []string, line, char int) (fromImportBlock, bool) {
	if line < 0 || line >= len(lines) {
		return fromImportBlock{}, false
	}
	codeLines := strings.Split(stripCommentsAndStrings(text), "\n")
	var cur fromImportBlock
	inBlock := false
	depth := 0
	for i := 0; i <= line && i < len(lines); i++ {
		code := ""
		if i < len(codeLines) {
			code = codeLines[i]
		}
		if i == line {
			if char < 0 {
				char = 0
			}
			if char > len(code) {
				char = len(code)
			}
			code = code[:char]
		}
		if !inBlock {
			alias, ok := parseFromBlockHeader(lines[i])
			if !ok {
				continue
			}
			openCol := strings.IndexByte(code, '{')
			if openCol < 0 {
				continue
			}
			cur = fromImportBlock{alias: alias, openLine: i, openCol: openCol}
			inBlock = true
			depth = countBraceDelta(code)
			if i == line {
				if depth > 0 {
					return cur, true
				}
				return fromImportBlock{}, false
			}
			if depth <= 0 {
				inBlock = false
				cur = fromImportBlock{}
				depth = 0
			}
			continue
		}
		depth += countBraceDelta(code)
		if i == line {
			if depth > 0 {
				return cur, true
			}
			return fromImportBlock{}, false
		}
		if depth <= 0 {
			inBlock = false
			cur = fromImportBlock{}
			depth = 0
		}
	}
	return fromImportBlock{}, false
}

// scanImportListContent collects identifiers and quoted filenames written inside
// an import/export list while ignoring comments.
func scanImportListContent(content string) (names map[string]bool, files map[string]bool) {
	names = make(map[string]bool)
	files = make(map[string]bool)
	i := 0
	for i < len(content) {
		c := content[i]
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == ',' {
			i++
			continue
		}
		if c == '/' && i+1 < len(content) && content[i+1] == '/' {
			i += 2
			for i < len(content) && content[i] != '\n' {
				i++
			}
			continue
		}
		if c == '/' && i+1 < len(content) && content[i+1] == '*' {
			i += 2
			for i+1 < len(content) && !(content[i] == '*' && content[i+1] == '/') {
				i++
			}
			if i+1 < len(content) {
				i += 2
			}
			continue
		}
		if c == '"' {
			i++
			var sb strings.Builder
			for i < len(content) {
				if content[i] == '\\' && i+1 < len(content) {
					sb.WriteByte(content[i+1])
					i += 2
					continue
				}
				if content[i] == '"' {
					i++
					break
				}
				sb.WriteByte(content[i])
				i++
			}
			if sb.Len() > 0 {
				files[sb.String()] = true
			}
			continue
		}
		if isIdentStart(c) {
			start := i
			i++
			for i < len(content) && isIdentChar(content[i]) {
				i++
			}
			names[content[start:i]] = true
			continue
		}
		i++
	}
	return names, files
}

func filteredCSSCompletions(targetDir string, existing map[string]bool) []completionItem {
	var items []completionItem
	for _, f := range cssFilesInDir(targetDir) {
		if existing[f] {
			continue
		}
		items = append(items, completionItem{
			Label:  fmt.Sprintf("%q", f),
			Kind:   17,
			Detail: "CSS stylesheet",
		})
	}
	return items
}

func fromBlockItems(text string, lines []string, block fromImportBlock, mf *modfile.ModFile) []completionItem {
	if mf == nil {
		return nil
	}
	targetDir, err := mf.Resolve(block.alias)
	if err != nil {
		return nil
	}
	starts := lineStartOffsets(lines)
	openOff := 0
	if block.openLine >= 0 && block.openLine < len(starts) {
		openOff = starts[block.openLine] + block.openCol + 1
	}
	if openOff < 0 {
		openOff = 0
	}
	if openOff > len(text) {
		openOff = len(text)
	}
	code := stripCommentsAndStrings(text)
	end := len(text)
	if openOff <= len(code) {
		depth := 1
		for i := openOff; i < len(code); i++ {
			if code[i] == '{' {
				depth++
			} else if code[i] == '}' {
				depth--
				if depth == 0 {
					end = i
					break
				}
			}
		}
	}
	if end > len(text) {
		end = len(text)
	}
	content := ""
	if openOff <= end {
		content = text[openOff:end]
	}
	names, files := scanImportListContent(content)
	if len(files) > 0 {
		return filteredCSSCompletions(targetDir, files)
	}
	comps := exportedComponentsInDir(targetDir)
	filtered := make([]completionItem, 0, len(comps))
	for _, comp := range comps {
		if names[comp.Label] {
			continue
		}
		filtered = append(filtered, comp)
	}
	if len(filtered) > 0 {
		return filtered
	}
	return filteredCSSCompletions(targetDir, files)
}

type importItemSpan struct {
	name   string
	local  string
	offset int
}

func importItemSpans(text string, imp parser.GoxImport) []importItemSpan {
	return scanImportList(text, imp.Start, imp.End)
}

func scanImportList(text string, start, end int) []importItemSpan {
	if start < 0 {
		start = 0
	}
	if end > len(text) {
		end = len(text)
	}
	if end <= start {
		return nil
	}
	var spans []importItemSpan
	i := start
	skipTrivia := func() {
		for i < end {
			c := text[i]
			if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
				i++
				continue
			}
			if c == '/' && i+1 < end && text[i+1] == '/' {
				i += 2
				for i < end && text[i] != '\n' {
					i++
				}
				continue
			}
			if c == '/' && i+1 < end && text[i+1] == '*' {
				i += 2
				for i+1 < end && !(text[i] == '*' && text[i+1] == '/') {
					i++
				}
				if i+1 < end {
					i += 2
				}
				continue
			}
			break
		}
	}
	readIdent := func() (string, int) {
		if i >= end || !isIdentStart(text[i]) {
			return "", i
		}
		from := i
		i++
		for i < end && isIdentChar(text[i]) {
			i++
		}
		return text[from:i], from
	}
	for {
		for {
			skipTrivia()
			if i < end && text[i] == ',' {
				i++
				continue
			}
			break
		}
		if i >= end {
			break
		}
		if text[i] == '"' {
			i++
			for i < end {
				if text[i] == '\\' && i+1 < end {
					i += 2
					continue
				}
				if text[i] == '"' {
					i++
					break
				}
				i++
			}
			continue
		}
		name, nameOff := readIdent()
		if name == "" {
			i++
			continue
		}
		local, localOff := name, nameOff
		skipTrivia()
		if i < end && isIdentStart(text[i]) {
			save := i
			word, _ := readIdent()
			if word == "as" {
				skipTrivia()
				alias, aliasOff := readIdent()
				if alias != "" {
					local, localOff = alias, aliasOff
				} else {
					i = save
				}
			} else {
				i = save
			}
		}
		spans = append(spans, importItemSpan{name: name, local: local, offset: localOff})
	}
	return spans
}
