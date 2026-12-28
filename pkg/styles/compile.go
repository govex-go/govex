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

const compilePlaceholder = "%CLS%"

func openRule(rules []byte, classOffsets []int, prefix, suffix string) ([]byte, []int, int, int) {
	mark, offs := len(rules), len(classOffsets)
	rules = append(rules, prefix...)
	rules = append(rules, '.')
	classOffsets = append(classOffsets, len(rules))
	rules = append(rules, compilePlaceholder...)
	rules = append(rules, suffix...)
	rules = append(rules, '{')
	return rules, classOffsets, mark, offs
}

func closeRule(rules []byte, classOffsets []int, mark, offs int, sub *Style, end string) ([]byte, []int) {
	declStart := len(rules)
	rules = sub.appendCSS(rules)
	if len(rules) == declStart {
		return rules[:mark], classOffsets[:offs]
	}
	rules = append(rules, end...)
	return rules, classOffsets
}

func writeRule(rules []byte, classOffsets []int, prefix, suffix string, sub *Style, end string) ([]byte, []int) {
	if sub == nil {
		return rules, classOffsets
	}
	var mark, offs int
	rules, classOffsets, mark, offs = openRule(rules, classOffsets, prefix, suffix)
	return closeRule(rules, classOffsets, mark, offs, sub, end)
}

const maxEmitDepth = 12

// CSSProperty defines a typed CSS @property custom property rule
// (for example, animating a conic-gradient angle with syntax "<angle>").
type CSSProperty struct {
	Name         string
	Syntax       string
	Inherits     bool
	InitialValue string
}

// DefineProperty creates a CSS @property rule.
func DefineProperty(name, syntax, initialValue string, inherits bool) CSSProperty {
	return CSSProperty{
		Name:         name,
		Syntax:       syntax,
		Inherits:     inherits,
		InitialValue: initialValue,
	}
}

// CSS serializes CSSProperty into a deterministic `@property --name{...}` rule.
// Returns "" if the name, syntax, or initial value is invalid.
func (p CSSProperty) CSS() string {
	name := strings.TrimSpace(p.Name)
	if !strings.HasPrefix(name, "--") || len(name) <= 2 || !isSafeCSSIdent(name[2:]) {
		return ""
	}
	syntax := strings.TrimSpace(p.Syntax)
	if len(syntax) >= 2 && ((syntax[0] == '"' && syntax[len(syntax)-1] == '"') || (syntax[0] == '\'' && syntax[len(syntax)-1] == '\'')) {
		syntax = strings.TrimSpace(syntax[1 : len(syntax)-1])
	}
	if !isSafePropertySyntax(syntax) {
		return ""
	}
	initVal := strings.TrimSpace(p.InitialValue)
	if syntax != "*" && initVal == "" {
		return ""
	}
	if initVal != "" && !isSafeCSSValue(initVal) {
		return ""
	}
	var b strings.Builder
	b.WriteString("@property ")
	b.WriteString(name)
	b.WriteString(`{syntax:"`)
	b.WriteString(syntax)
	b.WriteString(`";inherits:`)
	b.WriteString(strconv.FormatBool(p.Inherits))
	b.WriteByte(';')
	if initVal != "" {
		b.WriteString("initial-value:")
		b.WriteString(initVal)
		b.WriteByte(';')
	}
	b.WriteString("}\n")
	return b.String()
}

// isAllowedRootProp reports whether name may be emitted as a raw global CSS
// property (not a --* custom property) inside a Theme / :root block.
func isAllowedRootProp(name string) bool {
	switch name {
	case "interpolate-size":
		return true
	}
	return false
}

// Theme defines a global `:root` or `[data-theme="<name>"]` CSS custom-property palette.
type Theme struct {
	Name string
	Vars map[string]string

	// InterpolateSize sets a root-only CSS property independently of Vars.
	InterpolateSize string

	// Keyframes defines global animations shared by components using this stylesheet.
	Keyframes []Keyframes
}

// DefineRootVars creates a `:root` CSS custom-property block.
func DefineRootVars(vars map[string]string) Theme {
	return Theme{Name: ":root", Vars: vars}
}

// DefineTheme creates a named `[data-theme="<name>"]` CSS custom-property block.
func DefineTheme(name string, vars map[string]string) Theme {
	return Theme{Name: name, Vars: vars}
}

// CompileThemes writes the palettes, followed by one global @keyframes rule per animation name.
func CompileThemes(themes ...Theme) string {
	var b strings.Builder
	var frames []Keyframes
	for _, th := range themes {
		b.WriteString(th.paletteCSS())
		frames = append(frames, th.keyframeRules()...)
	}
	if len(frames) > 0 {
		_, rules := (Style{Keyframes: frames}).CompileAtRules()
		for _, rule := range rules {
			b.WriteString(rule)
		}
	}
	return b.String()
}

func (t Theme) keyframeRules() []Keyframes {
	if len(t.Keyframes) == 0 {
		return nil
	}
	if _, _, ok := t.selector(); !ok {
		return nil
	}
	return t.Keyframes
}

func (t Theme) selector() (keyName, cssSel string, ok bool) {
	n := strings.TrimSpace(t.Name)
	if n == "" || n == ":root" {
		return ":root", ":root", true
	}
	if isSafeCSSIdent(n) {
		return n, `[data-theme="` + n + `"]`, true
	}
	return "", "", false
}

// CSS serializes the palette and any global keyframes attached to the theme.
func (t Theme) CSS() string {
	if len(t.Keyframes) == 0 {
		return t.paletteCSS()
	}
	return CompileThemes(t)
}

func (t Theme) paletteCSS() string {
	_, cssSel, ok := t.selector()
	if !ok {
		return ""
	}
	norm := make(map[string]string, len(t.Vars))
	explicit := make(map[string]bool, len(t.Vars))
	if cssSel == ":root" {
		switch v := strings.TrimSpace(t.InterpolateSize); v {
		case "allow-keywords", "numeric-only":
			norm["interpolate-size"] = v
		}
	}
	for rawK, rawV := range t.Vars {
		k := strings.TrimSpace(rawK)
		isExplicit := strings.HasPrefix(k, "--")
		isRawProp := !isExplicit && isAllowedRootProp(k)
		if !isExplicit && !isRawProp && k != "" {
			k = "--" + k
		}
		if isExplicit {
			if len(k) <= 2 || !isSafeCSSIdent(k[2:]) {
				continue
			}
		} else if isRawProp {
			if !isSafeCSSPropName(k) {
				continue
			}
		} else {
			if len(k) <= 2 || !isSafeCSSIdent(k[2:]) {
				continue
			}
		}
		v := strings.TrimSpace(rawV)
		if v == "" || !isSafeCSSValue(v) {
			continue
		}
		if !isExplicit && explicit[k] {
			continue
		}
		norm[k] = v
		if isExplicit {
			explicit[k] = true
		}
	}
	if len(norm) == 0 {
		return ""
	}
	keys := make([]string, 0, len(norm))
	for k := range norm {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString(cssSel)
	b.WriteByte('{')
	for _, k := range keys {
		b.WriteString(k)
		b.WriteByte(':')
		b.WriteString(norm[k])
		b.WriteByte(';')
	}
	b.WriteString("}\n")
	return b.String()
}

type emitCtx struct {
	atPrefix     string
	selPrefix    string
	suffix       string
	atEnd        string
	depth        int
	hasMedia     bool
	hasContainer bool
	hasSupports  bool
	hasStarting  bool
}

func openExitRule(rules []byte, classOffsets []int, ec emitCtx) ([]byte, []int, int, int) {
	mark, offs := len(rules), len(classOffsets)
	rules = append(rules, ec.atPrefix...)
	rules = append(rules, ec.selPrefix...)
	rules = append(rules, '.')
	classOffsets = append(classOffsets, len(rules))
	rules = append(rules, compilePlaceholder...)
	rules = append(rules, ec.suffix...)
	rules = append(rules, "[data-gox-leaving],"...)
	rules = append(rules, ec.selPrefix...)
	rules = append(rules, "[data-gox-leaving] ."...)
	classOffsets = append(classOffsets, len(rules))
	rules = append(rules, compilePlaceholder...)
	rules = append(rules, ec.suffix...)
	rules = append(rules, '{')
	return rules, classOffsets, mark, offs
}

func writeExitRule(rules []byte, classOffsets []int, ec emitCtx, sub *Style) ([]byte, []int) {
	if sub == nil {
		return rules, classOffsets
	}
	var mark, offs int
	rules, classOffsets, mark, offs = openExitRule(rules, classOffsets, ec)
	return closeRule(rules, classOffsets, mark, offs, sub, ec.atEnd)
}

func applyRuleSelector(base emitCtx, k string) (emitCtx, bool) {
	if !isSafeSelectorSuffix(k) {
		return base, false
	}
	next := base
	if before, after, hasAmp := strings.Cut(k, "&"); hasAmp {
		if strings.Contains(after, "&") {
			return base, false
		}
		next.selPrefix = base.selPrefix + before
		next.suffix = base.suffix + after
		return next, true
	}
	next.suffix = base.suffix + k
	return next, true
}

func emitStyle(rules []byte, classOffsets []int, ec emitCtx, sub *Style, visiting []*Style) ([]byte, []int) {
	if sub == nil || ec.depth > maxEmitDepth {
		return rules, classOffsets
	}
	for _, v := range visiting {
		if v == sub {
			return rules, classOffsets
		}
	}
	visiting = append(visiting, sub)
	rules, classOffsets = writeRule(rules, classOffsets, ec.atPrefix+ec.selPrefix, ec.suffix, sub, ec.atEnd)

	next := ec
	next.depth = ec.depth + 1

	next.suffix = ec.suffix + ":hover"
	rules, classOffsets = emitStyle(rules, classOffsets, next, sub.Hover, visiting)
	next.suffix = ec.suffix + ":focus"
	rules, classOffsets = emitStyle(rules, classOffsets, next, sub.Focus, visiting)
	next.suffix = ec.suffix + ":focus-visible"
	rules, classOffsets = emitStyle(rules, classOffsets, next, sub.FocusVisible, visiting)
	next.suffix = ec.suffix + ":active"
	rules, classOffsets = emitStyle(rules, classOffsets, next, sub.Active, visiting)
	next.suffix = ec.suffix + ":disabled"
	rules, classOffsets = emitStyle(rules, classOffsets, next, sub.Disabled, visiting)
	next.suffix = ec.suffix

	if ec.selPrefix == "" {
		next.selPrefix = "body.dark "
		rules, classOffsets = emitStyle(rules, classOffsets, next, sub.Dark, visiting)
		if len(sub.Themes) > 0 {
			var keyScratch [8]string
			keys := keyScratch[:0]
			for k := range sub.Themes {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				child := sub.Themes[k]
				name := strings.TrimSpace(k)
				if child == nil || !isSafeCSSIdent(name) {
					continue
				}
				next.selPrefix = `[data-theme="` + name + `"] `
				rules, classOffsets = emitStyle(rules, classOffsets, next, child, visiting)
			}
		}
		next.selPrefix = ec.selPrefix
	}

	if len(sub.Rules) > 0 {
		var keyScratch [8]string
		keys := keyScratch[:0]
		for k := range sub.Rules {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			child := sub.Rules[k]
			if child == nil {
				continue
			}
			nextRule, ok := applyRuleSelector(next, k)
			if !ok {
				continue
			}
			rules, classOffsets = emitStyle(rules, classOffsets, nextRule, child, visiting)
		}
	}

	if !ec.hasMedia {
		next.hasMedia = true
		next.atEnd = "}" + ec.atEnd
		for _, bp := range sub.breakpoints() {
			if bp.style != nil {
				next.atPrefix = ec.atPrefix + bp.query
				rules, classOffsets = emitStyle(rules, classOffsets, next, bp.style, visiting)
			}
		}
		next.atPrefix = ec.atPrefix + "@media (prefers-reduced-motion: no-preference){"
		rules, classOffsets = emitStyle(rules, classOffsets, next, sub.MotionSafe, visiting)
		next.atPrefix = ec.atPrefix + "@media (forced-colors: active){"
		rules, classOffsets = emitStyle(rules, classOffsets, next, sub.ForcedColors, visiting)
		next.hasMedia = ec.hasMedia
		next.atPrefix = ec.atPrefix
		next.atEnd = ec.atEnd
	}

	if !ec.hasContainer && len(sub.Container) > 0 {
		var keyScratch [8]string
		keys := keyScratch[:0]
		for k := range sub.Container {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var qScratch [128]byte
		next.hasContainer = true
		next.atEnd = "}" + ec.atEnd
		for _, k := range keys {
			child := sub.Container[k]
			if child == nil {
				continue
			}
			q := appendContainerQuery(qScratch[:0], k)
			if !isSafeContainerQuery(q) {
				continue
			}
			next.atPrefix = ec.atPrefix + "@container " + string(q) + "{"
			rules, classOffsets = emitStyle(rules, classOffsets, next, child, visiting)
		}
		next.hasContainer = ec.hasContainer
		next.atPrefix = ec.atPrefix
		next.atEnd = ec.atEnd
	}

	if !ec.hasSupports && len(sub.Supports) > 0 {
		var keyScratch [8]string
		keys := keyScratch[:0]
		for k := range sub.Supports {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var qScratch [128]byte
		next.hasSupports = true
		next.atEnd = "}" + ec.atEnd
		for _, k := range keys {
			child := sub.Supports[k]
			if child == nil {
				continue
			}
			q := appendSupportsQuery(qScratch[:0], k)
			if !isSafeSupportsQuery(q) {
				continue
			}
			next.atPrefix = ec.atPrefix + "@supports " + string(q) + "{"
			rules, classOffsets = emitStyle(rules, classOffsets, next, child, visiting)
		}
		next.hasSupports = ec.hasSupports
		next.atPrefix = ec.atPrefix
		next.atEnd = ec.atEnd
	}

	if !ec.hasStarting && sub.Starting != nil {
		next.hasStarting = true
		next.atPrefix = ec.atPrefix + "@starting-style{"
		next.atEnd = "}" + ec.atEnd
		rules, classOffsets = emitStyle(rules, classOffsets, next, sub.Starting, visiting)
		next.hasStarting = ec.hasStarting
		next.atPrefix = ec.atPrefix
		next.atEnd = ec.atEnd
	}

	if sub.Exit != nil {
		rules, classOffsets = writeExitRule(rules, classOffsets, ec, sub.Exit)
	}

	return rules, classOffsets
}

type breakpoint struct {
	query string
	style *Style
}

// Emit narrower max-width overrides last so they win on small screens.
func (s *Style) breakpoints() [8]breakpoint {
	return [...]breakpoint{
		{"@media (min-width: 640px){", s.Sm},
		{"@media (min-width: 768px){", s.Md},
		{"@media (min-width: 1024px){", s.Lg},
		{"@media (min-width: 1280px){", s.Xl},
		{"@media (max-width: 1279px){", s.BelowXl},
		{"@media (max-width: 1023px){", s.BelowLg},
		{"@media (max-width: 767px){", s.BelowMd},
		{"@media (max-width: 639px){", s.BelowSm},
	}
}

// CompileClass compiles responsive, pseudo-state, dark-mode, theme, container, supports,
// starting-style, exit, and reduced-motion rules into a deterministic CSS class name
// (gx-xxxxxxxx) and stylesheet block.
// Returns ("", "") when HasRules() is false or no declarations are produced.
func (s Style) CompileClass() (string, string) {
	if !s.HasRules() {
		return "", ""
	}
	const ph = compilePlaceholder
	// Typical rule sets fit in these stack buffers, so the hot path only allocates
	// the returned class name and stylesheet.
	var rulesScratch [512]byte
	var offsetScratch [16]int
	var visitingScratch [maxEmitDepth + 2]*Style
	rules := rulesScratch[:0]
	classOffsets := offsetScratch[:0]

	rules, classOffsets = writeRule(rules, classOffsets, "", "", &s, "}\n")
	visiting := visitingScratch[:0]

	rules, classOffsets = emitStyle(rules, classOffsets, emitCtx{suffix: ":hover", atEnd: "}\n", depth: 1}, s.Hover, visiting)
	rules, classOffsets = emitStyle(rules, classOffsets, emitCtx{suffix: ":focus", atEnd: "}\n", depth: 1}, s.Focus, visiting)
	rules, classOffsets = emitStyle(rules, classOffsets, emitCtx{suffix: ":focus-visible", atEnd: "}\n", depth: 1}, s.FocusVisible, visiting)
	rules, classOffsets = emitStyle(rules, classOffsets, emitCtx{suffix: ":active", atEnd: "}\n", depth: 1}, s.Active, visiting)
	rules, classOffsets = emitStyle(rules, classOffsets, emitCtx{suffix: ":disabled", atEnd: "}\n", depth: 1}, s.Disabled, visiting)
	rules, classOffsets = emitStyle(rules, classOffsets, emitCtx{selPrefix: "body.dark ", atEnd: "}\n", depth: 1}, s.Dark, visiting)

	if len(s.Themes) > 0 {
		var keyScratch [8]string
		keys := keyScratch[:0]
		for k := range s.Themes {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			child := s.Themes[k]
			name := strings.TrimSpace(k)
			if child == nil || !isSafeCSSIdent(name) {
				continue
			}
			rules, classOffsets = emitStyle(rules, classOffsets, emitCtx{selPrefix: `[data-theme="` + name + `"] `, atEnd: "}\n", depth: 1}, child, visiting)
		}
	}

	if len(s.Rules) > 0 {
		var keyScratch [8]string
		keys := keyScratch[:0]
		for k := range s.Rules {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			child := s.Rules[k]
			if child == nil {
				continue
			}
			ruleCtx, ok := applyRuleSelector(emitCtx{atEnd: "}\n", depth: 1}, k)
			if !ok {
				continue
			}
			rules, classOffsets = emitStyle(rules, classOffsets, ruleCtx, child, visiting)
		}
	}

	for _, bp := range s.breakpoints() {
		if bp.style != nil {
			rules, classOffsets = emitStyle(rules, classOffsets, emitCtx{atPrefix: bp.query, atEnd: "}}\n", depth: 1, hasMedia: true}, bp.style, visiting)
		}
	}

	if len(s.Container) > 0 {
		var keyScratch [8]string
		keys := keyScratch[:0]
		for k := range s.Container {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var qScratch [128]byte
		for _, k := range keys {
			child := s.Container[k]
			if child == nil {
				continue
			}
			q := appendContainerQuery(qScratch[:0], k)
			if !isSafeContainerQuery(q) {
				continue
			}
			rules, classOffsets = emitStyle(rules, classOffsets, emitCtx{atPrefix: "@container " + string(q) + "{", atEnd: "}}\n", depth: 1, hasContainer: true}, child, visiting)
		}
	}

	if len(s.Supports) > 0 {
		var keyScratch [8]string
		keys := keyScratch[:0]
		for k := range s.Supports {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var qScratch [128]byte
		for _, k := range keys {
			child := s.Supports[k]
			if child == nil {
				continue
			}
			q := appendSupportsQuery(qScratch[:0], k)
			if !isSafeSupportsQuery(q) {
				continue
			}
			rules, classOffsets = emitStyle(rules, classOffsets, emitCtx{atPrefix: "@supports " + string(q) + "{", atEnd: "}}\n", depth: 1, hasSupports: true}, child, visiting)
		}
	}

	if s.Starting != nil {
		rules, classOffsets = emitStyle(rules, classOffsets, emitCtx{atPrefix: "@starting-style{", atEnd: "}}\n", depth: 1, hasStarting: true}, s.Starting, visiting)
	}

	if s.Exit != nil {
		rules, classOffsets = writeExitRule(rules, classOffsets, emitCtx{atEnd: "}\n"}, s.Exit)
	}

	rules, classOffsets = writeRule(rules, classOffsets, "@media (prefers-reduced-motion: reduce){", "", s.ReducedMotion, "}}\n")
	rules, classOffsets = emitStyle(rules, classOffsets, emitCtx{atPrefix: "@media (prefers-reduced-motion: no-preference){", atEnd: "}}\n", depth: 1, hasMedia: true}, s.MotionSafe, visiting)
	rules, classOffsets = emitStyle(rules, classOffsets, emitCtx{atPrefix: "@media (forced-colors: active){", atEnd: "}}\n", depth: 1, hasMedia: true}, s.ForcedColors, visiting)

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

// keyframeRules gives compilation and merging the same view of both fields.
func (s Style) keyframeRules() []Keyframes {
	if s.Keyframe == nil {
		return s.Keyframes
	}
	if len(s.Keyframes) == 0 {
		return []Keyframes{*s.Keyframe}
	}
	all := make([]Keyframes, 0, len(s.Keyframes)+1)
	all = append(all, *s.Keyframe)
	for _, kf := range s.Keyframes {
		if kf.Name != s.Keyframe.Name {
			all = append(all, kf)
		}
	}
	return all
}

// propertyRules gives compilation and merging the same view of both fields.
func (s Style) propertyRules() []CSSProperty {
	if s.Property == nil {
		return s.Properties
	}
	if len(s.Properties) == 0 {
		return []CSSProperty{*s.Property}
	}
	all := make([]CSSProperty, 0, len(s.Properties)+1)
	all = append(all, *s.Property)
	for _, p := range s.Properties {
		if p.Name != s.Property.Name {
			all = append(all, p)
		}
	}
	return all
}

// CompileAtRules compiles attached @property, theme (:root / [data-theme]), and @keyframes rules
// into deduplicated (key, css) pairs.
func (s Style) CompileAtRules() (keys []string, rules []string) {
	return s.CompileAtRulesIfMissing(nil)
}

// CompileAtRulesIfMissing compiles attached @property, theme, and @keyframes rules,
// skipping any rule whose key already satisfies has(key).
func (s Style) CompileAtRulesIfMissing(has func(key string) bool) (keys []string, rules []string) {
	hasSub := s.hasNestedSubStyles()
	hasProps := s.Property != nil || len(s.Properties) > 0
	hasThemes := len(s.ThemeDefs) > 0
	hasFrames := s.Keyframe != nil || len(s.Keyframes) > 0
	if !hasProps && !hasThemes && !hasFrames && !hasSub {
		return nil, nil
	}

	// Fast path for a single keyframe rule (common case).
	if !hasProps && !hasThemes && !hasSub {
		frames := s.keyframeRules()
		if len(frames) == 1 {
			name := strings.TrimSpace(frames[0].Name)
			if name == "" {
				return nil, nil
			}
			key := "@keyframes " + name
			if has != nil && has(key) {
				return nil, nil
			}
			css := frames[0].CSS()
			if css == "" {
				return nil, nil
			}
			return []string{key}, []string{css}
		}
	}

	seen := make(map[string]bool)
	emitProps := func(st *Style) {
		for _, p := range st.propertyRules() {
			name := strings.TrimSpace(p.Name)
			if name == "" {
				continue
			}
			key := "@property " + name
			if seen[key] {
				continue
			}
			if has != nil && has(key) {
				seen[key] = true
				continue
			}
			css := p.CSS()
			if css == "" {
				continue
			}
			seen[key] = true
			keys = append(keys, key)
			rules = append(rules, css)
		}
	}
	emitThemes := func(st *Style) {
		for _, th := range st.ThemeDefs {
			keyName, _, ok := th.selector()
			if !ok {
				continue
			}
			key := "@theme " + keyName
			if seen[key] {
				continue
			}
			if has != nil && has(key) {
				seen[key] = true
				continue
			}
			css := th.paletteCSS()
			if css == "" {
				continue
			}
			seen[key] = true
			keys = append(keys, key)
			rules = append(rules, css)
		}
	}
	emitFrames := func(frames []Keyframes) {
		for _, kf := range frames {
			name := strings.TrimSpace(kf.Name)
			if name == "" {
				continue
			}
			key := "@keyframes " + name
			if seen[key] {
				continue
			}
			if has != nil && has(key) {
				seen[key] = true
				continue
			}
			css := kf.CSS()
			if css == "" {
				continue
			}
			seen[key] = true
			keys = append(keys, key)
			rules = append(rules, css)
		}
	}

	emitStyle := func(st *Style) {
		if st.Property != nil || len(st.Properties) > 0 {
			emitProps(st)
		}
		if len(st.ThemeDefs) > 0 {
			emitThemes(st)
		}
		emitFrames(st.keyframeRules())
		for _, th := range st.ThemeDefs {
			emitFrames(th.keyframeRules())
		}
	}

	if !hasSub {
		emitStyle(&s)
		return keys, rules
	}

	visited := make(map[*Style]bool)
	var walk func(st *Style)
	walk = func(st *Style) {
		if st == nil || visited[st] {
			return
		}
		visited[st] = true
		emitStyle(st)
		for _, sub := range []*Style{
			st.Sm, st.Md, st.Lg, st.Xl,
			st.BelowSm, st.BelowMd, st.BelowLg, st.BelowXl,
			st.Hover, st.Focus, st.FocusVisible, st.Active, st.Disabled,
			st.Dark, st.ReducedMotion, st.MotionSafe, st.ForcedColors,
			st.Starting, st.Exit,
		} {
			walk(sub)
		}
		for _, m := range []map[string]*Style{st.Rules, st.Themes, st.Container, st.Supports} {
			for _, sub := range m {
				walk(sub)
			}
		}
	}
	walk(&s)
	return keys, rules
}

func (s Style) hasNestedSubStyles() bool {
	return s.Sm != nil || s.Md != nil || s.Lg != nil || s.Xl != nil ||
		s.BelowSm != nil || s.BelowMd != nil || s.BelowLg != nil || s.BelowXl != nil ||
		s.Hover != nil || s.Focus != nil || s.FocusVisible != nil || s.Active != nil ||
		s.Disabled != nil || s.Dark != nil || s.ReducedMotion != nil ||
		s.MotionSafe != nil || s.ForcedColors != nil ||
		s.Starting != nil || s.Exit != nil ||
		len(s.Rules) > 0 || len(s.Themes) > 0 || len(s.Container) > 0 || len(s.Supports) > 0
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

func appendSupportsQuery(dst []byte, key string) []byte {
	k := strings.TrimSpace(key)
	if strings.HasPrefix(k, "(") || strings.HasPrefix(k, "not ") || strings.HasPrefix(k, "not(") || strings.HasPrefix(k, "selector(") {
		return append(dst, k...)
	}
	dst = append(dst, '(')
	dst = append(dst, k...)
	return append(dst, ')')
}

func isSafeSupportsQuery[T string | []byte](q T) bool {
	if len(q) == 0 {
		return false
	}
	depth := 0
	for i := 0; i < len(q); i++ {
		switch q[i] {
		case 0, '\r', '\n', '{', '}', ';', '<', '>':
			return false
		case '(':
			depth++
		case ')':
			depth--
			if depth < 0 {
				return false
			}
		}
	}
	return depth == 0
}

func isSafePropertySyntax(syntax string) bool {
	if syntax == "" || strings.Contains(strings.ToLower(syntax), "</style") {
		return false
	}
	for i := 0; i < len(syntax); i++ {
		switch syntax[i] {
		case 0, '\r', '\n', '"', '\'', '\\', '{', '}', ';':
			return false
		}
	}
	return true
}

func isSafeSelectorSuffix(sel string) bool {
	if sel == "" || strings.Contains(strings.ToLower(sel), "</style") {
		return false
	}
	for i := 0; i < len(sel); i++ {
		switch sel[i] {
		case 0, '\r', '\n', '{', '}', ';', '<':
			return false
		}
	}
	return true
}
