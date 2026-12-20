package styles

import (
	"fmt"
	"strings"
	"sync"
	"testing"
)

func TestStyleCSSAndMerge(t *testing.T) {
	base := Style{
		Bg:      Colors.White,
		Padding: EdgeAll(Px(16)),
		Radius:  Px(12),
		Border:  Border(1, Colors.Gray200),
	}

	got := base.CSS()
	for _, want := range []string{"background:#ffffff;", "padding:16px;", "border-radius:12px;", "border:1px solid #e5e7eb;"} {
		if !strings.Contains(got, want) {
			t.Errorf("CSS() = %q, missing %q", got, want)
		}
	}

	danger := base.Merge(Style{Bg: Colors.Red600, Color: Colors.White})
	if !strings.Contains(danger.CSS(), "background:#dc2626;") ||
		!strings.Contains(danger.CSS(), "padding:16px;") {
		t.Errorf("Merge() = %q, unexpected output", danger.CSS())
	}
}

func TestBlendModeAndTextShadow(t *testing.T) {
	base := Style{MixBlendMode: "multiply", TextShadow: "0 1px 2px black"}
	if got := base.Merge(Style{}).CSS(); got != "mix-blend-mode:multiply;text-shadow:0 1px 2px black;" {
		t.Fatalf("unexpected base CSS: %q", got)
	}
	override := Style{MixBlendMode: "screen", TextShadow: "none"}
	merged := base.Merge(override)
	if got := merged.CSS(); got != "mix-blend-mode:screen;text-shadow:none;" {
		t.Errorf("unexpected override CSS: %q", got)
	}
	_, css := (Style{Hover: &merged}).CompileClass()
	if !strings.Contains(css, ":hover{"+merged.CSS()+"}") {
		t.Errorf("missing hover declarations: %q", css)
	}
	invalid := Style{MixBlendMode: "screen;color:red", TextShadow: "none;display:none"}
	if got := invalid.CSS(); got != "" {
		t.Errorf("invalid declarations should be omitted: %q", got)
	}
}

func TestStyleShorthands(t *testing.T) {
	s := MaxW("40rem").Merge(BorderTop(Border(1, "red"))).Merge(BorderBottom("none"))
	if got := s.CSS(); got != "max-width:40rem;border-top:1px solid red;border-bottom:none;" {
		t.Errorf("size and borders: %q", got)
	}
	glass := Glass("#ffffff80", Px(12)).Merge(TextGlow("0.5rem", "cyan"))
	if got := glass.CSS(); got != "background:#ffffff80;backdrop-filter:blur(12px);text-shadow:0 0 0.5rem cyan;" {
		t.Errorf("glass and glow: %q", got)
	}
}

func TestResponsiveStyleCompileClass(t *testing.T) {
	plain := Style{Bg: Colors.White, Padding: Px(12)}
	if plain.HasRules() {
		t.Fatalf("expected plain style HasRules() = false")
	}
	if cls, css := plain.CompileClass(); cls != "" || css != "" {
		t.Fatalf("expected plain CompileClass() empty, got cls=%q css=%q", cls, css)
	}

	responsive := Style{
		Padding: Px(12),
		Color:   Colors.Gray900,
		Hover:   &Style{Bg: Colors.Gray100},
		Focus:   &Style{Border: Border(2, Colors.Blue500)},
		Dark:    &Style{Bg: Colors.Gray900, Color: Colors.White},
		Md:      &Style{Padding: Px(24), GridCols: "repeat(2, 1fr)"},
		Lg:      &Style{GridCols: "repeat(3, 1fr)"},
		Container: map[string]*Style{
			"480px": {FlexDirection: "row"},
		},
	}

	if !responsive.HasRules() {
		t.Fatalf("expected responsive style HasRules() = true")
	}

	cls1, css1 := responsive.CompileClass()
	cls2, css2 := responsive.CompileClass()
	if !strings.HasPrefix(cls1, "gx-") || len(cls1) != 11 {
		t.Fatalf("unexpected class name %q", cls1)
	}
	if cls1 != cls2 || css1 != css2 {
		t.Fatalf("CompileClass() is not deterministic")
	}

	for _, want := range []string{
		"." + cls1 + "{",
		"padding:12px;",
		"." + cls1 + ":hover{background:#f3f4f6;}",
		"." + cls1 + ":focus{border:2px solid #3b82f6;}",
		"body.dark ." + cls1 + "{background:#111827;color:#ffffff;}",
		"@media (min-width: 768px){." + cls1 + "{grid-template-columns:repeat(2, 1fr);padding:24px;}}",
		"@media (min-width: 1024px){." + cls1 + "{grid-template-columns:repeat(3, 1fr);}}",
		"@container (min-width: 480px){." + cls1 + "{flex-direction:row;}}",
	} {
		if !strings.Contains(css1, want) {
			t.Errorf("compiled CSS missing %q\nGot:\n%s", want, css1)
		}
	}

	merged := responsive.Merge(Style{
		Md: &Style{Padding: Px(32)},
	})
	_, mergedCSS := merged.CompileClass()
	if !strings.Contains(mergedCSS, "padding:32px;") ||
		!strings.Contains(mergedCSS, "grid-template-columns:repeat(2, 1fr);") {
		t.Errorf("Merge() did not preserve/override Md sub-style:\n%s", mergedCSS)
	}

	if got := Fluid("1rem", "2.5vw", "2rem"); got != "clamp(1rem, 2.5vw, 2rem)" {
		t.Errorf("Fluid() = %q", got)
	}
	ag := AutoGrid("240px", Px(16))
	if !strings.Contains(ag.CSS(), "grid-template-columns:repeat(auto-fit, minmax(240px, 1fr));") {
		t.Errorf("AutoGrid().CSS() = %q", ag.CSS())
	}
	stk := Stack(Px(16))
	if _, sc := stk.CompileClass(); !strings.Contains(sc, "@media (min-width: 768px)") ||
		!strings.Contains(sc, "flex-direction:row;") {
		t.Errorf("Stack().CompileClass() = %q", sc)
	}
	cb := ContainerBox("card")
	if !strings.Contains(cb.CSS(), "container-type:inline-size;") ||
		!strings.Contains(cb.CSS(), "container-name:card;") {
		t.Errorf("ContainerBox().CSS() = %q", cb.CSS())
	}
}

func TestCompileClassPreservesLiteralPlaceholder(t *testing.T) {
	style := Style{
		Hover:         &Style{Extra: map[string]string{"content": `"%CLS%"`}},
		ReducedMotion: &Style{Extra: map[string]string{"content": `"%CLS%"`}},
	}
	class, css := style.CompileClass()
	want := "." + class + ":hover{content:\"%CLS%\";}\n" +
		"@media (prefers-reduced-motion: reduce){." + class + "{content:\"%CLS%\";}}\n"
	if css != want {
		t.Errorf("CompileClass() CSS = %q, want %q", css, want)
	}
}

func TestKeyframesAndReducedMotion(t *testing.T) {
	floatKF := DefineKeyframes("dm-float", map[string]Style{
		"100%": {Extra: map[string]string{"transform": "translate(0,0)"}},
		"50%":  {Extra: map[string]string{"transform": "translate(20px,10px)"}},
		"0%":   {Extra: map[string]string{"transform": "translate(0,0)"}},
	})
	kfCSS := floatKF.CSS()
	wantKF := "@keyframes dm-float{0%{transform:translate(0,0);}50%{transform:translate(20px,10px);}100%{transform:translate(0,0);}}\n"
	if kfCSS != wantKF {
		t.Fatalf("Keyframes.CSS() =\n%q\nwant:\n%q", kfCSS, wantKF)
	}

	fadeKF := DefineKeyframes("dm-fade", map[string]Style{
		"to":   {Opacity: "1"},
		"from": {Opacity: "0"},
	})
	if got := fadeKF.CSS(); got != "@keyframes dm-fade{from{opacity:0;}to{opacity:1;}}\n" {
		t.Fatalf("fade Keyframes.CSS() = %q", got)
	}

	animated := Style{
		Padding:       Px(16),
		Extra:         map[string]string{"animation": "dm-float 19s ease-in-out infinite"},
		ReducedMotion: ReducedMotionNone(),
		Keyframes:     []Keyframes{floatKF},
	}
	if !animated.HasRules() {
		t.Fatalf("expected animated Style.HasRules() = true")
	}

	cls, css := animated.CompileClass()
	if cls == "" {
		t.Fatalf("expected non-empty compiled class")
	}
	wantMedia := "@media (prefers-reduced-motion: reduce){." + cls + "{animation:none !important;transition:none !important;}}"
	if !strings.Contains(css, wantMedia) {
		t.Errorf("expected reduced-motion media rule in:\n%s", css)
	}

	keys, rules := animated.CompileAtRules()
	if len(keys) != 1 || keys[0] != "@keyframes dm-float" || rules[0] != wantKF {
		t.Fatalf("unexpected CompileAtRules(): keys=%v rules=%v", keys, rules)
	}

	// Merge preserves/overrides ReducedMotion and Keyframes
	merged := animated.Merge(Style{
		Keyframes: []Keyframes{fadeKF},
	})
	mKeys, _ := merged.CompileAtRules()
	if len(mKeys) != 2 || mKeys[0] != "@keyframes dm-float" || mKeys[1] != "@keyframes dm-fade" {
		t.Fatalf("Merge() lost keyframes: %v", mKeys)
	}
}

func TestSingleKeyframe(t *testing.T) {
	fade := DefineKeyframes("fade", map[string]Style{"to": {Opacity: "1"}})
	s := Style{Keyframe: &fade}
	if !s.HasRules() {
		t.Fatal("a single keyframe requires stylesheet injection")
	}
	keys, rules := s.CompileAtRules()
	if len(keys) != 1 || keys[0] != "@keyframes fade" || len(rules) != 1 || rules[0] != "@keyframes fade{to{opacity:1;}}\n" {
		t.Fatalf("single keyframe: keys=%v rules=%v", keys, rules)
	}
	keys, rules = s.CompileAtRulesIfMissing(func(key string) bool { return key == "@keyframes fade" })
	if len(keys) != 0 || len(rules) != 0 {
		t.Fatalf("already emitted: keys=%v rules=%v", keys, rules)
	}
}

func TestSingleKeyframeWithListAndMerge(t *testing.T) {
	fade := DefineKeyframes("fade", map[string]Style{"to": {Opacity: "1"}})
	replacement := DefineKeyframes("fade", map[string]Style{"to": {Opacity: "0"}})
	spin := DefineKeyframes("spin", map[string]Style{"to": {Transform: "rotate(360deg)"}})
	list := Style{Keyframes: []Keyframes{fade, spin}}
	single := Style{Keyframe: &replacement}

	for _, tt := range []struct {
		name  string
		style Style
		want  string
	}{
		{"both fields", Style{Keyframe: &replacement, Keyframes: list.Keyframes}, replacement.CSS()},
		{"override with single", list.Merge(single), replacement.CSS()},
		{"override with list", single.Merge(list), fade.CSS()},
	} {
		t.Run(tt.name, func(t *testing.T) {
			keys, rules := tt.style.CompileAtRules()
			if len(keys) != 2 || keys[0] != "@keyframes fade" || keys[1] != "@keyframes spin" ||
				len(rules) != 2 || rules[0] != tt.want || rules[1] != spin.CSS() {
				t.Fatalf("keys=%v rules=%v", keys, rules)
			}
		})
	}
}

func TestStyleCSSSanitization(t *testing.T) {
	malicious := Style{
		Color: "red}body{display:none",
		Bg:    "white;</style><script>alert(1)</script>",
		Extra: map[string]string{
			"color:red;x": "blue",
			"margin":      "0; position: fixed",
			"--ok":        "url(data:image/png;base64,AAA)",
		},
		Hover: &Style{
			Color: "blue\n}*{display:none}",
		},
		Container: map[string]*Style{
			"400px){body{display:none": {Padding: "10px"},
			"500px":                    {Padding: "20px"},
		},
		Keyframes: []Keyframes{
			DefineKeyframes("bad{}name", map[string]Style{
				"from": {Opacity: "0"},
			}),
			DefineKeyframes("good-name", map[string]Style{
				"from{}": {Opacity: "0"},
				"100%":   {Opacity: "1"},
			}),
		},
	}

	inline := malicious.CSS()
	if strings.Contains(inline, "</style") || strings.Contains(inline, "position: fixed") ||
		strings.Contains(inline, "color:red;x") {
		t.Fatalf("malicious inline CSS leaked through: %s", inline)
	}
	if !strings.Contains(inline, "--ok:url(data:image/png;base64,AAA);") {
		t.Fatalf("legitimate data:image CSS property should be preserved, got: %s", inline)
	}

	_, rules := malicious.CompileClass()
	if strings.Contains(rules, "display:none") || strings.Contains(rules, "</style") {
		t.Fatalf("malicious rule escaped into stylesheet: %s", rules)
	}
	if !strings.Contains(rules, "@container (min-width: 500px){") {
		t.Fatalf("legitimate container rule dropped: %s", rules)
	}

	_, kfRules := malicious.CompileAtRules()
	if len(kfRules) != 1 ||
		!strings.Contains(kfRules[0], "@keyframes good-name{100%{opacity:1;}}") {
		t.Fatalf("unexpected compiled keyframes: %v", kfRules)
	}
}

func TestLayoutAndPositionFields(t *testing.T) {
	overlay := Style{
		Display:   "block",
		Position:  "absolute",
		Inset:     "0",
		Top:       "8px",
		Right:     "auto",
		Bottom:    "auto",
		Left:      "50%",
		ZIndex:    "0",
		Overflow:  "hidden",
		BoxSizing: "border-box",
		Width:     Pct(100),
		Transform: "translateX(-50%)",
		Animation: "dm-fade .3s ease both",
	}
	want := "display:block;width:100%;position:absolute;inset:0;top:8px;right:auto;bottom:auto;left:50%;z-index:0;overflow:hidden;box-sizing:border-box;transform:translateX(-50%);animation:dm-fade .3s ease both;"
	if got := overlay.CSS(); got != want {
		t.Fatalf("CSS() =\n%q\nwant:\n%q", got, want)
	}
	if got := overlay.CSS(); got != want {
		t.Fatalf("CSS() is not deterministic: %q", got)
	}

	// Typed fields still sit before Extra, so Extra keeps the last word.
	withExtra := Style{Position: "relative", Extra: map[string]string{"position": "sticky"}}
	if got := withExtra.CSS(); got != "position:relative;position:sticky;" {
		t.Fatalf("CSS() with Extra = %q", got)
	}

	// Unsafe values are dropped like any other typed field.
	unsafe := Style{Position: "fixed;color:red", Transform: "none}body{display:none", ZIndex: "1"}
	if got := unsafe.CSS(); got != "z-index:1;" {
		t.Fatalf("unsafe CSS() = %q", got)
	}

	responsive := Style{
		Position: "relative",
		Overflow: "auto",
		Sm:       &Style{Position: "sticky", Top: "0"},
		Md:       &Style{Inset: "auto 0 0 auto", ZIndex: "10"},
		Hover:    &Style{Transform: "scale(1.02)"},
		Dark:     &Style{Overflow: "visible", Animation: "none"},
	}
	cls, css := responsive.CompileClass()
	if cls == "" {
		t.Fatalf("expected non-empty compiled class")
	}
	for _, want := range []string{
		"." + cls + "{position:relative;overflow:auto;}",
		"." + cls + ":hover{transform:scale(1.02);}",
		"body.dark ." + cls + "{overflow:visible;animation:none;}",
		"@media (min-width: 640px){." + cls + "{position:sticky;top:0;}}",
		"@media (min-width: 768px){." + cls + "{inset:auto 0 0 auto;z-index:10;}}",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("compiled CSS missing %q\nGot:\n%s", want, css)
		}
	}

	merged := overlay.Merge(Style{Position: "fixed", ZIndex: "50", Animation: "none"})
	wantMerged := "display:block;width:100%;position:fixed;inset:0;top:8px;right:auto;bottom:auto;left:50%;z-index:50;overflow:hidden;box-sizing:border-box;transform:translateX(-50%);animation:none;"
	if got := merged.CSS(); got != wantMerged {
		t.Fatalf("Merge().CSS() =\n%q\nwant:\n%q", got, wantMerged)
	}
	if kept := overlay.Merge(Style{}); kept.CSS() != want {
		t.Fatalf("Merge(Style{}) lost fields: %q", kept.CSS())
	}

	kf := DefineKeyframes("dm-slide", map[string]Style{
		"from": {Transform: "translateY(12px)", Opacity: "0"},
		"to":   {Transform: "none", Opacity: "1"},
	})
	if got := kf.CSS(); got != "@keyframes dm-slide{from{opacity:0;transform:translateY(12px);}to{opacity:1;transform:none;}}\n" {
		t.Fatalf("Keyframes.CSS() = %q", got)
	}
}

func TestLetterSpacingFlexGrowFlexShrink(t *testing.T) {
	s := Style{
		LetterSpacing: "0.05em",
		FlexGrow:      "1",
		FlexShrink:    "0",
	}
	got := s.CSS()
	for _, want := range []string{"letter-spacing:0.05em;", "flex-grow:1;", "flex-shrink:0;"} {
		if !strings.Contains(got, want) {
			t.Errorf("CSS() = %q, missing %q", got, want)
		}
	}

	merged := s.Merge(Style{LetterSpacing: "0.1em", FlexGrow: "2"})
	mergedCSS := merged.CSS()
	if !strings.Contains(mergedCSS, "letter-spacing:0.1em;") {
		t.Errorf("Merge() did not override LetterSpacing: %q", mergedCSS)
	}
	if !strings.Contains(mergedCSS, "flex-grow:2;") {
		t.Errorf("Merge() did not override FlexGrow: %q", mergedCSS)
	}
	if !strings.Contains(mergedCSS, "flex-shrink:0;") {
		t.Errorf("Merge() lost FlexShrink: %q", mergedCSS)
	}

	empty := Style{}.Merge(Style{})
	if empty.CSS() != "" {
		t.Errorf("empty Merge().CSS() = %q, want empty", empty.CSS())
	}
}

func TestGridAndUtilityFields(t *testing.T) {
	full := Style{
		Display:             "grid",
		GridTemplateColumns: "1fr 2fr",
		GridTemplateRows:    "auto 1fr",
		GridColumn:          "1 / span 2",
		GridRow:             "span 3",
		GridAutoFlow:        "column",
		Cursor:              "pointer",
		UserSelect:          "none",
		Transition:          "background 0.2s ease",
		BackdropFilter:      "blur(16px)",
	}
	got := full.CSS()
	for _, want := range []string{
		"display:grid;",
		"grid-template-columns:1fr 2fr;",
		"grid-template-rows:auto 1fr;",
		"grid-column:1 / span 2;",
		"grid-row:span 3;",
		"grid-auto-flow:column;",
		"cursor:pointer;",
		"user-select:none;",
		"transition:background 0.2s ease;",
		"backdrop-filter:blur(16px);",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("CSS() = %q, missing %q", got, want)
		}
	}
	if again := full.CSS(); again != got {
		t.Errorf("CSS() is not deterministic: %q vs %q", got, again)
	}

	// GridTemplateColumns wins over the legacy GridCols alias without duplicating the declaration.
	alias := Style{GridCols: "1fr", GridTemplateColumns: "2fr"}
	if got := alias.CSS(); got != "grid-template-columns:2fr;" {
		t.Errorf("GridCols/GridTemplateColumns CSS() = %q", got)
	}
	legacy := Style{GridCols: "repeat(3, 1fr)"}
	if got := legacy.CSS(); got != "grid-template-columns:repeat(3, 1fr);" {
		t.Errorf("legacy GridCols CSS() = %q", got)
	}

	// Unsafe values are dropped like any other typed field.
	unsafe := Style{
		GridTemplateRows: "auto;}body{display:none",
		BackdropFilter:   "blur(1x);color:red",
		Cursor:           "pointer",
	}
	if got := unsafe.CSS(); got != "cursor:pointer;" {
		t.Errorf("unsafe CSS() = %q", got)
	}

	responsive := Style{
		Display:        "grid",
		GridAutoFlow:   "dense",
		Cursor:         "pointer",
		BackdropFilter: "blur(8px)",
		Hover:          &Style{Cursor: "zoom-in", UserSelect: "none"},
		Md:             &Style{GridTemplateColumns: "repeat(2, 1fr)", GridTemplateRows: "auto"},
		Dark:           &Style{BackdropFilter: "blur(20px)"},
	}
	if !responsive.HasRules() {
		t.Fatalf("expected responsive style HasRules() = true")
	}
	cls, css := responsive.CompileClass()
	if cls == "" {
		t.Fatalf("expected non-empty compiled class")
	}
	for _, want := range []string{
		"." + cls + "{display:grid;grid-auto-flow:dense;backdrop-filter:blur(8px);cursor:pointer;}",
		"." + cls + ":hover{cursor:zoom-in;user-select:none;}",
		"@media (min-width: 768px){." + cls + "{grid-template-columns:repeat(2, 1fr);grid-template-rows:auto;}}",
		"body.dark ." + cls + "{backdrop-filter:blur(20px);}",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("compiled CSS missing %q\nGot:\n%s", want, css)
		}
	}

	base := Style{
		GridTemplateColumns: "1fr 1fr",
		GridTemplateRows:    "1fr",
		GridColumn:          "span 2",
		GridRow:             "1",
		GridAutoFlow:        "row",
		Cursor:              "pointer",
		UserSelect:          "auto",
		Transition:          "all .2s",
		BackdropFilter:      "blur(4px)",
	}
	merged := base.Merge(Style{
		GridTemplateColumns: "1fr 2fr 1fr",
		GridRow:             "span 2",
		Cursor:              "grab",
		Transition:          "transform .3s ease",
	})
	wantMerged := "grid-template-columns:1fr 2fr 1fr;grid-template-rows:1fr;grid-column:span 2;grid-row:span 2;grid-auto-flow:row;backdrop-filter:blur(4px);cursor:grab;user-select:auto;transition:transform .3s ease;"
	if got := merged.CSS(); got != wantMerged {
		t.Fatalf("Merge().CSS() =\n%q\nwant:\n%q", got, wantMerged)
	}
	if kept := base.Merge(Style{}); kept.CSS() != base.CSS() {
		t.Fatalf("Merge(Style{}) lost fields: %q want %q", kept.CSS(), base.CSS())
	}
	emptyBase := Style{}
	if empty := emptyBase.Merge(Style{}); empty.CSS() != "" {
		t.Fatalf("empty Merge().CSS() = %q, want empty", empty.CSS())
	}
}

func TestCompileClassCacheAndZeroAllocs(t *testing.T) {
	s := Style{
		Bg:      Colors.Blue600,
		Padding: EdgeAll(Px(12)),
		Radius:  Px(8),
		Hover:   &Style{Bg: Colors.Blue500},
		Dark:    &Style{Bg: Colors.Gray900},
	}

	cls1, css1 := s.CompileClass()
	if cls1 == "" || css1 == "" {
		t.Fatalf("expected non-empty compiled class/css, got %q %q", cls1, css1)
	}
	cls2, css2 := s.CompileClass()
	if cls1 != cls2 || css1 != css2 {
		t.Fatalf("cache mismatch: (%q, %q) vs (%q, %q)", cls1, css1, cls2, css2)
	}

	if !testing.Short() {
		allocs := testing.AllocsPerRun(100, func() {
			c, out := s.CompileClass()
			if c == "" || out == "" {
				t.Fatal("unexpected empty result")
			}
		})
		if allocs != 0 {
			t.Fatalf("expected 0 allocs on cached CompileClass, got %.2f", allocs)
		}
	}

	// Concurrent CompileClass across distinct styles exercises shard locking & eviction.
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 150; i++ {
				st := Style{
					Color: fmt.Sprintf("#%06x", (id*1000+i)&0xffffff),
					Hover: &Style{Opacity: "0.9"},
				}
				c, out := st.CompileClass()
				if c == "" || !strings.Contains(out, c) {
					t.Errorf("invalid CompileClass output: %q %q", c, out)
					return
				}
			}
		}(g)
	}
	wg.Wait()
}

func TestCompileAtRulesIfMissingSkipsExisting(t *testing.T) {
	fade := DefineKeyframes("fade", map[string]Style{
		"from": {Opacity: "0"},
		"to":   {Opacity: "1"},
	})
	pop := DefineKeyframes("pop", map[string]Style{
		"from": {Transform: "scale(0.9)"},
		"to":   {Transform: "scale(1)"},
	})

	s1 := Style{Keyframes: []Keyframes{fade}}
	keys, rules := s1.CompileAtRulesIfMissing(func(key string) bool {
		return key == "@keyframes fade"
	})
	if len(keys) != 0 || len(rules) != 0 {
		t.Fatalf("expected registered keyframe to be skipped, got keys=%v rules=%v", keys, rules)
	}

	s2 := Style{Keyframes: []Keyframes{fade, pop}}
	keys, rules = s2.CompileAtRulesIfMissing(func(key string) bool {
		return key == "@keyframes fade"
	})
	if len(keys) != 1 || keys[0] != "@keyframes pop" || len(rules) != 1 {
		t.Fatalf("expected only @keyframes pop, got keys=%v rules=%v", keys, rules)
	}
}
