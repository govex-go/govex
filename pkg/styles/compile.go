package styles

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strconv"
	"strings"
	"sync"
)

const (
	compiledClassShards      = 64
	compiledClassMaxPerShard = 64
)

type compiledClassEntry struct {
	rules string
	cls   string
	css   string
}

type compiledClassShard struct {
	mu      sync.RWMutex
	entries map[[32]byte]compiledClassEntry
}

var compiledClassCache [compiledClassShards]compiledClassShard

func lookupCompiledClass(sum [32]byte, rules []byte) (string, string, bool) {
	shard := &compiledClassCache[sum[0]&(compiledClassShards-1)]
	shard.mu.RLock()
	entry, ok := shard.entries[sum]
	shard.mu.RUnlock()
	if ok && entry.rules == string(rules) {
		return entry.cls, entry.css, true
	}
	return "", "", false
}

func storeCompiledClass(sum [32]byte, rules []byte, cls, css string) {
	shard := &compiledClassCache[sum[0]&(compiledClassShards-1)]
	shard.mu.Lock()
	if shard.entries == nil {
		shard.entries = make(map[[32]byte]compiledClassEntry, 16)
	} else if len(shard.entries) >= compiledClassMaxPerShard {
		shard.entries = make(map[[32]byte]compiledClassEntry, 16)
	}
	if _, exists := shard.entries[sum]; !exists {
		shard.entries[sum] = compiledClassEntry{
			rules: string(rules),
			cls:   cls,
			css:   css,
		}
	}
	shard.mu.Unlock()
}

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
	// Typical rule sets fit in these stack buffers, so the hot path only allocates
	// the returned class name and stylesheet.
	var rulesScratch [512]byte
	var offsetScratch [16]int
	rules := rulesScratch[:0]
	classOffsets := offsetScratch[:0]

	// openRule writes `<prefix>.%CLS%<suffix>{` and returns the rollback marks.
	openRule := func(prefix, suffix string) (int, int) {
		mark, offs := len(rules), len(classOffsets)
		rules = append(rules, prefix...)
		rules = append(rules, '.')
		classOffsets = append(classOffsets, len(rules))
		rules = append(rules, ph...)
		rules = append(rules, suffix...)
		rules = append(rules, '{')
		return mark, offs
	}
	// closeRule appends sub's declarations and the rule's closing text, or rolls
	// the rule back to mark when sub produces no declarations.
	closeRule := func(mark, offs int, sub *Style, end string) {
		declStart := len(rules)
		rules = sub.appendCSS(rules)
		if len(rules) == declStart {
			rules, classOffsets = rules[:mark], classOffsets[:offs]
			return
		}
		rules = append(rules, end...)
	}
	writeRule := func(prefix, suffix string, sub *Style, end string) {
		if sub == nil {
			return
		}
		mark, offs := openRule(prefix, suffix)
		closeRule(mark, offs, sub, end)
	}

	writeRule("", "", &s, "}\n")
	writeRule("", ":hover", s.Hover, "}\n")
	writeRule("", ":focus", s.Focus, "}\n")
	writeRule("", ":active", s.Active, "}\n")
	writeRule("body.dark ", "", s.Dark, "}\n")

	writeRule("@media (min-width: 640px){", "", s.Sm, "}}\n")
	writeRule("@media (min-width: 768px){", "", s.Md, "}}\n")
	writeRule("@media (min-width: 1024px){", "", s.Lg, "}}\n")
	writeRule("@media (min-width: 1280px){", "", s.Xl, "}}\n")

	if len(s.Container) > 0 {
		var keyScratch [8]string
		keys := keyScratch[:0]
		for k := range s.Container {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			sub := s.Container[k]
			if sub == nil {
				continue
			}
			mark := len(rules)
			rules = append(rules, "@container "...)
			queryStart := len(rules)
			rules = appendContainerQuery(rules, k)
			if !isSafeContainerQuery(rules[queryStart:]) {
				rules = rules[:mark]
				continue
			}
			_, offs := openRule("{", "")
			closeRule(mark, offs, sub, "}}\n")
		}
	}

	writeRule("@media (prefers-reduced-motion: reduce){", "", s.ReducedMotion, "}}\n")

	if len(rules) == 0 {
		return "", ""
	}
	sum := sha256.Sum256(rules)
	if cls, cssStr, ok := lookupCompiledClass(sum, rules); ok {
		return cls, cssStr
	}
	var clsBuf [11]byte
	copy(clsBuf[:], "gx-")
	hex.Encode(clsBuf[3:], sum[:4])
	cls := string(clsBuf[:])
	// Replace only generated selector slots; declarations can contain the same text.
	var css strings.Builder
	css.Grow(len(rules) + len(classOffsets)*(len(cls)-len(ph)))
	start := 0
	for _, offset := range classOffsets {
		css.Write(rules[start:offset])
		css.WriteString(cls)
		start = offset + len(ph)
	}
	css.Write(rules[start:])
	cssStr := css.String()
	storeCompiledClass(sum, rules, cls, cssStr)
	return cls, cssStr
}

// CompileAtRules compiles attached @keyframes rules into deduplicated (key, css) pairs.
func (s Style) CompileAtRules() (keys []string, rules []string) {
	return s.CompileAtRulesIfMissing(nil)
}

// CompileAtRulesIfMissing compiles attached @keyframes rules, skipping any rule
// whose key ("@keyframes <name>") already satisfies has(key).
func (s Style) CompileAtRulesIfMissing(has func(key string) bool) (keys []string, rules []string) {
	if len(s.Keyframes) == 0 {
		return nil, nil
	}
	if len(s.Keyframes) == 1 {
		name := strings.TrimSpace(s.Keyframes[0].Name)
		if name == "" {
			return nil, nil
		}
		key := "@keyframes " + name
		if has != nil && has(key) {
			return nil, nil
		}
		css := s.Keyframes[0].CSS()
		if css == "" {
			return nil, nil
		}
		return []string{key}, []string{css}
	}
	seen := make(map[string]bool, len(s.Keyframes))
	for _, kf := range s.Keyframes {
		name := strings.TrimSpace(kf.Name)
		if name == "" || seen[name] {
			continue
		}
		key := "@keyframes " + name
		if has != nil && has(key) {
			seen[name] = true
			continue
		}
		css := kf.CSS()
		if css == "" {
			continue
		}
		seen[name] = true
		keys = append(keys, key)
		rules = append(rules, css)
	}
	return keys, rules
}

// appendContainerQuery appends the @container query for a Container map key.
func appendContainerQuery(dst []byte, key string) []byte {
	k := strings.TrimSpace(key)
	if strings.Contains(k, "(") {
		return append(dst, k...)
	}
	if name, cond, ok := strings.Cut(k, " "); ok {
		dst = append(dst, strings.TrimSpace(name)...)
		dst = append(dst, " (min-width: "...)
		dst = append(dst, strings.TrimSpace(cond)...)
		return append(dst, ')')
	}
	dst = append(dst, "(min-width: "...)
	dst = append(dst, k...)
	return append(dst, ')')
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

func isSafeContainerQuery[T string | []byte](q T) bool {
	if len(q) == 0 {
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
