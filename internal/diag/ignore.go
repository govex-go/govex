package diag

import "strings"

type ignoreRule struct {
	all   bool
	codes map[string]bool
}

// FilterIgnored suppresses diagnostics on lines targeted by
// `// @govex-ignore` (or `// @gox-ignore`, `{/* @govex-ignore */}`, `<!-- @govex-ignore -->`).
// Standalone comment lines apply to the next line; inline trailing comments apply to the same line.
func FilterIgnored(diags List, text string) List {
	if len(diags) == 0 || (!strings.Contains(text, "@govex-ignore") && !strings.Contains(text, "@gox-ignore")) {
		return diags
	}
	rules := parseIgnoreDirectives(text)
	if len(rules) == 0 {
		return diags
	}
	out := make(List, 0, len(diags))
	for _, d := range diags {
		if rule, ok := rules[d.Line]; ok {
			if rule.all || rule.codes[d.Code] {
				continue
			}
		}
		out = append(out, d)
	}
	return out
}

func parseIgnoreDirectives(text string) map[int]ignoreRule {
	rules := make(map[int]ignoreRule)
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lineNum := i + 1
		rest, standalone, ok := extractIgnoreDirective(line)
		if !ok {
			continue
		}
		targetLine := lineNum
		if standalone {
			targetLine = lineNum + 1
		}
		rule := rules[targetLine]
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			rule.all = true
		} else {
			if rule.codes == nil {
				rule.codes = make(map[string]bool, len(fields))
			}
			for _, f := range fields {
				rule.codes[f] = true
			}
		}
		rules[targetLine] = rule
	}
	return rules
}

func extractIgnoreDirective(line string) (rest string, standalone bool, ok bool) {
	for _, marker := range []string{"@govex-ignore", "@gox-ignore"} {
		idx := strings.Index(line, marker)
		if idx == -1 {
			continue
		}
		prefix := strings.TrimSpace(line[:idx])
		isStandalone := prefix == "//" || prefix == "/*" || prefix == "{/*" || prefix == "<!--"
		// Require a comment opener before the marker so string literals don't accidentally match.
		if !isStandalone && !strings.Contains(prefix, "//") && !strings.Contains(prefix, "/*") && !strings.Contains(prefix, "<!--") {
			continue
		}
		tail := line[idx+len(marker):]
		for _, closer := range []string{"*/}", "*/", "-->"} {
			if end := strings.Index(tail, closer); end != -1 {
				tail = tail[:end]
			}
		}
		return strings.TrimSpace(tail), isStandalone, true
	}
	return "", false, false
}
