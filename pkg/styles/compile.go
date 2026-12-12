package styles

import (
	"crypto/sha256"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Keyframes defines a named CSS @keyframes animation rule.
// Steps maps keyframe selectors (e.g. "from", "to", "0%", "50%", "100%") to Style declarations.
type Keyframes struct {
	Name  string
	Steps map[string]Style
}

// DefineKeyframes creates a named CSS @keyframes rule from step styles.
func DefineKeyframes(name string, steps map[string]Style) Keyframes {
	return Keyframes{Name: name, Steps: steps}
}

// CSS serializes Keyframes into a deterministic `@keyframes <name>{...}` rule.
// Returns "" when Name is empty or no step produces declarations.
func (k Keyframes) CSS() string {
	name := strings.TrimSpace(k.Name)
	if !isSafeCSSIdent(name) || len(k.Steps) == 0 {
		return ""
	}
	selectors := make([]string, 0, len(k.Steps))
	for sel := range k.Steps {
		if isSafeKeyframeSelector(sel) {
			selectors = append(selectors, sel)
		}
	}
	sort.Slice(selectors, func(i, j int) bool {
		pi, oki := keyframeStepPercent(selectors[i])
		pj, okj := keyframeStepPercent(selectors[j])
		if oki && okj && pi != pj {
			return pi < pj
		}
		if oki != okj {
			return oki
		}
		return selectors[i] < selectors[j]
	})

	var body strings.Builder
	for _, sel := range selectors {
		decl := k.Steps[sel].CSS()
		if decl == "" {
			continue
		}
		body.WriteString(strings.TrimSpace(sel))
		body.WriteByte('{')
		body.WriteString(decl)
		body.WriteByte('}')
	}
	if body.Len() == 0 {
		return ""
	}
	return "@keyframes " + name + "{" + body.String() + "}\n"
}

func keyframeStepPercent(sel string) (float64, bool) {
	s := strings.TrimSpace(strings.ToLower(sel))
	switch s {
	case "from":
		return 0, true
	case "to":
		return 100, true
	}
	if strings.HasSuffix(s, "%") {
		if v, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(s, "%")), 64); err == nil {
			return v, true
		}
	}
	return 0, false
}

// CompileClass compiles responsive, pseudo-state, dark-mode, and container rules into
// a deterministic CSS class name (gx-xxxxxxxx) and stylesheet block.
// Returns ("", "") when HasRules() is false or no declarations are produced.
func (s Style) CompileClass() (string, string) {
	if !s.HasRules() {
		return "", ""
	}
	const ph = "%CLS%"
	var rules strings.Builder
	var classOffsets []int
	writeClass := func() {
		classOffsets = append(classOffsets, rules.Len())
		rules.WriteString(ph)
	}
	writeRule := func(prefix, suffix, decl string) {
		if decl == "" {
			return
		}
		rules.WriteString(prefix)
		rules.WriteByte('.')
		writeClass()
		rules.WriteString(suffix)
		rules.WriteByte('{')
		rules.WriteString(decl)
		rules.WriteString("}\n")
	}
	writeMedia := func(minWidth string, sub *Style) {
		if sub == nil {
			return
		}
		decl := sub.CSS()
		if decl == "" {
			return
		}
		rules.WriteString("@media (min-width: ")
		rules.WriteString(minWidth)
		rules.WriteString("){.")
		writeClass()
		rules.WriteByte('{')
		rules.WriteString(decl)
		rules.WriteString("}}\n")
	}

	writeRule("", "", s.CSS())
	if s.Hover != nil {
		writeRule("", ":hover", s.Hover.CSS())
	}
	if s.Focus != nil {
		writeRule("", ":focus", s.Focus.CSS())
	}
	if s.Active != nil {
		writeRule("", ":active", s.Active.CSS())
	}
	if s.Dark != nil {
		writeRule("body.dark ", "", s.Dark.CSS())
	}

	writeMedia("640px", s.Sm)
	writeMedia("768px", s.Md)
	writeMedia("1024px", s.Lg)
	writeMedia("1280px", s.Xl)

	if len(s.Container) > 0 {
		keys := make([]string, 0, len(s.Container))
		for k := range s.Container {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			sub := s.Container[k]
			if sub == nil {
				continue
			}
			decl := sub.CSS()
			if decl == "" {
				continue
			}
			query := formatContainerQuery(k)
			if !isSafeContainerQuery(query) {
				continue
			}
			rules.WriteString("@container ")
			rules.WriteString(query)
			rules.WriteString("{.")
			writeClass()
			rules.WriteByte('{')
			rules.WriteString(decl)
			rules.WriteString("}}\n")
		}
	}

	if s.ReducedMotion != nil {
		if decl := s.ReducedMotion.CSS(); decl != "" {
			rules.WriteString("@media (prefers-reduced-motion: reduce){.")
			writeClass()
			rules.WriteByte('{')
			rules.WriteString(decl)
			rules.WriteString("}}\n")
		}
	}

	raw := rules.String()
	if raw == "" {
		return "", ""
	}
	sum := sha256.Sum256([]byte(raw))
	cls := fmt.Sprintf("gx-%x", sum[:4])
	// Replace only generated selector slots; declarations can contain the same text.
	var css strings.Builder
	css.Grow(len(raw) + len(classOffsets)*(len(cls)-len(ph)))
	start := 0
	for _, offset := range classOffsets {
		css.WriteString(raw[start:offset])
		css.WriteString(cls)
		start = offset + len(ph)
	}
	css.WriteString(raw[start:])
	return cls, css.String()
}

// CompileAtRules compiles attached @keyframes rules into deduplicated (key, css) pairs.
func (s Style) CompileAtRules() (keys []string, rules []string) {
	if len(s.Keyframes) == 0 {
		return nil, nil
	}
	seen := make(map[string]bool, len(s.Keyframes))
	for _, kf := range s.Keyframes {
		name := strings.TrimSpace(kf.Name)
		if name == "" || seen[name] {
			continue
		}
		css := kf.CSS()
		if css == "" {
			continue
		}
		seen[name] = true
		keys = append(keys, "@keyframes "+name)
		rules = append(rules, css)
	}
	return keys, rules
}

func formatContainerQuery(key string) string {
	k := strings.TrimSpace(key)
	if strings.Contains(k, "(") {
		return k
	}
	if name, cond, ok := strings.Cut(k, " "); ok {
		return strings.TrimSpace(name) + " (min-width: " + strings.TrimSpace(cond) + ")"
	}
	return "(min-width: " + k + ")"
}

func isSafeCSSPropName(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		isLetter := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		isDigit := c >= '0' && c <= '9'
		if !isLetter && !isDigit && c != '-' {
			return false
		}
	}
	return true
}

func isSafeCSSIdent(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		isLetter := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		isDigit := c >= '0' && c <= '9'
		if !isLetter && !isDigit && c != '-' && c != '_' {
			return false
		}
	}
	return true
}

func isSafeKeyframeSelector(sel string) bool {
	s := strings.TrimSpace(sel)
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isLetter := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		isDigit := c >= '0' && c <= '9'
		if !isLetter && !isDigit && c != '.' && c != '%' && c != ',' && c != ' ' {
			return false
		}
	}
	return true
}

func isSafeCSSValue(val string) bool {
	if val == "" || strings.Contains(strings.ToLower(val), "</style") {
		return false
	}
	parenDepth := 0
	for i := 0; i < len(val); i++ {
		c := val[i]
		switch c {
		case 0, '\r', '\n', '{', '}':
			return false
		case '(':
			parenDepth++
		case ')':
			if parenDepth > 0 {
				parenDepth--
			}
		case ';':
			if parenDepth == 0 {
				return false
			}
		}
	}
	return true
}

func isSafeContainerQuery(q string) bool {
	if q == "" {
		return false
	}
	for i := 0; i < len(q); i++ {
		switch q[i] {
		case 0, '\r', '\n', '{', '}', ';', '<', '>':
			return false
		}
	}
	return true
}
