package styles

import (
	"strings"
	"testing"
)

func TestModernCSSFieldsEmit(t *testing.T) {
	s := Style{
		Order:              "1",
		BackgroundImage:    "url(x.svg)",
		BackgroundRepeat:   "no-repeat",
		TransitionBehavior: "allow-discrete",
		ScrollbarWidth:     "thin",
		ScrollbarColor:     "red blue",
		ScrollbarGutter:    "stable",
		OverscrollBehavior: "contain",
		ScrollBehavior:     "smooth",
		InterpolateSize:    "allow-keywords",
	}
	css := s.CSS()
	for _, want := range []string{
		"order:1;",
		"background-image:url(x.svg);",
		"background-repeat:no-repeat;",
		"transition-behavior:allow-discrete;",
		"scrollbar-width:thin;",
		"scrollbar-color:red blue;",
		"scrollbar-gutter:stable;",
		"overscroll-behavior:contain;",
		"scroll-behavior:smooth;",
		"interpolate-size:allow-keywords;",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("expected %q in %q", want, css)
		}
	}
}

func TestModernCSSFieldsMerge(t *testing.T) {
	base := Style{Order: "1", ScrollBehavior: "smooth"}
	ovr := Style{Order: "2", OverscrollBehavior: "contain"}
	m := base.Merge(ovr)
	if m.Order != "2" || m.ScrollBehavior != "smooth" || m.OverscrollBehavior != "contain" {
		t.Fatalf("unexpected merge: %+v", m)
	}
}

func TestRootAllowsInterpolateSize(t *testing.T) {
	css := DefineRootVars(map[string]string{
		"interpolate-size": "allow-keywords",
		"brand":            "#fff",
	}).CSS()
	if !strings.Contains(css, "interpolate-size:allow-keywords;") {
		t.Errorf("expected raw interpolate-size, got %q", css)
	}
	if !strings.Contains(css, "--brand:#fff;") {
		t.Errorf("expected --brand custom prop, got %q", css)
	}
	if strings.Contains(css, "--interpolate-size") {
		t.Errorf("interpolate-size must not be prefixed, got %q", css)
	}
}

func TestCSSPropertyAndAtRules(t *testing.T) {
	angle := DefineProperty("--angle", "<angle>", "0deg", false)
	want := "@property --angle{syntax:\"<angle>\";inherits:false;initial-value:0deg;}\n"
	if got := angle.CSS(); got != want {
		t.Fatalf("angle.CSS() = %q, want %q", got, want)
	}

	// Quotes around syntax are normalized; "*" allows empty initial-value.
	anyProp := DefineProperty("--any", `"*"`, "", true)
	wantAny := "@property --any{syntax:\"*\";inherits:true;}\n"
	if got := anyProp.CSS(); got != wantAny {
		t.Fatalf("anyProp.CSS() = %q, want %q", got, wantAny)
	}

	// Invalid / unsafe inputs are dropped.
	bad := []CSSProperty{
		DefineProperty("angle", "<angle>", "0deg", false),
		DefineProperty("--bad name", "<angle>", "0deg", false),
		DefineProperty("--angle", "<angle>", "", false),
		DefineProperty("--angle", `<angle>"}body{x:1`, "0deg", false),
		DefineProperty("--angle", "<angle>", "0deg;color:red", false),
		DefineProperty("--angle", "</style>", "0deg", false),
	}
	for i, p := range bad {
		if got := p.CSS(); got != "" {
			t.Errorf("bad[%d].CSS() = %q, want empty", i, got)
		}
	}

	// Property overrides matching name in Properties; CompileAtRulesIfMissing skips existing.
	override := DefineProperty("--angle", "<angle>", "90deg", true)
	s := Style{
		Property:   &override,
		Properties: []CSSProperty{angle, DefineProperty("--glow", "<color>", "#fff", false)},
	}
	if !s.HasRules() {
		t.Fatal("expected HasRules() == true with Property/Properties")
	}
	keys, rules := s.CompileAtRules()
	if len(keys) != 2 || keys[0] != "@property --angle" || keys[1] != "@property --glow" {
		t.Fatalf("unexpected keys: %v", keys)
	}
	if !strings.Contains(rules[0], "initial-value:90deg;") || !strings.Contains(rules[0], "inherits:true;") {
		t.Fatalf("expected Property to override Properties entry, got %q", rules[0])
	}
	keysFiltered, _ := s.CompileAtRulesIfMissing(func(k string) bool { return k == "@property --angle" })
	if len(keysFiltered) != 1 || keysFiltered[0] != "@property --glow" {
		t.Fatalf("expected --angle skipped, got %v", keysFiltered)
	}
}

func TestThemesAndVarHelper(t *testing.T) {
	if got := Var("surface"); got != "var(--surface)" {
		t.Fatalf("Var(surface) = %q", got)
	}
	if got := Var("--surface", "#fff"); got != "var(--surface, #fff)" {
		t.Fatalf("Var(--surface, #fff) = %q", got)
	}

	root := DefineRootVars(map[string]string{
		"surface":     "#ffffff",
		"--surface":   "#f8fafc", // explicit --key wins
		"bad;key":     "red",
		"unsafe":      "red;}body{color:blue",
		"text-accent": "#2563eb",
	})
	ocean := DefineTheme("ocean", map[string]string{
		"surface": "#082f49",
		"accent":  "#38bdf8",
	})
	badTheme := DefineTheme(`x"]{body{`, map[string]string{"surface": "#000"})
	if badTheme.CSS() != "" {
		t.Fatalf("expected unsafe theme name to return empty, got %q", badTheme.CSS())
	}

	gotCSS := CompileThemes(root, ocean, badTheme)
	wantRoot := ":root{--surface:#f8fafc;--text-accent:#2563eb;}\n"
	wantOcean := "[data-theme=\"ocean\"]{--accent:#38bdf8;--surface:#082f49;}\n"
	if gotCSS != wantRoot+wantOcean {
		t.Fatalf("CompileThemes() =\n%q\nwant\n%q", gotCSS, wantRoot+wantOcean)
	}

	// Per-style Themes and ThemeDefs integration.
	s := Style{
		Bg:        Var("surface"),
		ThemeDefs: []Theme{root, ocean},
		Themes: map[string]*Style{
			"ocean": {Color: "#e0f2fe"},
			"bad\"": {Color: "red"},
		},
	}
	if !s.HasRules() {
		t.Fatal("expected HasRules() == true with Themes/ThemeDefs")
	}
	keys, _ := s.CompileAtRules()
	if len(keys) != 2 || keys[0] != "@theme :root" || keys[1] != "@theme ocean" {
		t.Fatalf("unexpected theme at-rule keys: %v", keys)
	}
	cls, css := s.CompileClass()
	if !strings.Contains(css, `[data-theme="ocean"] .`+cls+`{color:#e0f2fe;}`) {
		t.Fatalf("missing [data-theme=\"ocean\"] override in:\n%s", css)
	}
	if strings.Contains(css, "bad\"") {
		t.Fatalf("unsafe theme name leaked into CSS:\n%s", css)
	}
}

func TestStartingExitSupportsAndScrollTimeline(t *testing.T) {
	s := Style{
		Opacity:           "1",
		Transform:         "translateY(0)",
		Transition:        "opacity 0.2s ease, transform 0.2s ease",
		AnimationTimeline: "view()",
		AnimationRange:    "entry 0% cover 40%",
		Starting:          &Style{Opacity: "0", Transform: "translateY(12px)"},
		Exit:              &Style{Opacity: "0", Transform: "scale(0.96)"},
		Supports: map[string]*Style{
			"animation-timeline: view()": {Animation: "reveal linear both"},
			"not (display: grid)":        {Display: "flex"},
			"unbalanced (a: b":           {Display: "none"},
			"bad;query":                  {Display: "none"},
		},
	}
	cls, css := s.CompileClass()
	for _, want := range []string{
		"animation-timeline:view();",
		"animation-range:entry 0% cover 40%;",
		"@starting-style{." + cls + "{opacity:0;transform:translateY(12px);}}",
		"." + cls + "[data-gox-leaving],[data-gox-leaving] ." + cls + "{opacity:0;transform:scale(0.96);}",
		"@supports (animation-timeline: view()){." + cls + "{animation:reveal linear both;}}",
		"@supports not (display: grid){." + cls + "{display:flex;}}",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("missing %q in:\n%s", want, css)
		}
	}
	for _, bad := range []string{"unbalanced", "bad;query"} {
		if strings.Contains(css, bad) {
			t.Errorf("unsafe @supports %q leaked into:\n%s", bad, css)
		}
	}
}

func TestDeepNestingAndCycleSafety(t *testing.T) {
	// Depth 5+: Dark -> Lg -> Container -> Supports -> Hover -> Starting
	s := Style{
		Color: "black",
		Dark: &Style{
			Lg: &Style{
				Container: map[string]*Style{
					"480px": {
						Supports: map[string]*Style{
							"display: grid": {
								Hover: &Style{
									Bg: "#111",
									Starting: &Style{
										Opacity: "0",
									},
								},
							},
						},
					},
				},
			},
		},
	}
	cls, css := s.CompileClass()
	wantDeep := `@media (min-width: 1024px){@container (min-width: 480px){@supports (display: grid){body.dark .` + cls + `:hover{background:#111;}}}}`
	if !strings.Contains(css, wantDeep) {
		t.Fatalf("missing deep nested rule:\nwant: %s\ngot:\n%s", wantDeep, css)
	}
	wantStart := `@media (min-width: 1024px){@container (min-width: 480px){@supports (display: grid){@starting-style{body.dark .` + cls + `:hover{opacity:0;}}}}}`
	if !strings.Contains(css, wantStart) {
		t.Fatalf("missing deep @starting-style rule:\nwant: %s\ngot:\n%s", wantStart, css)
	}

	// Self-referential pointer cycle must terminate cleanly without stack overflow.
	cyclic := &Style{Color: "red"}
	cyclic.Hover = cyclic
	cyclic.Focus = cyclic
	cCls, cCSS := cyclic.CompileClass()
	if cCls == "" || !strings.Contains(cCSS, "."+cCls+"{color:red;}") {
		t.Fatalf("unexpected cyclic CompileClass output: cls=%q css=%q", cCls, cCSS)
	}

	// Shared sibling pointer (non-cyclic DAG) must emit for both siblings.
	shared := &Style{Color: "blue"}
	sib := Style{Hover: shared, Focus: shared}
	sCls, sCSS := sib.CompileClass()
	if !strings.Contains(sCSS, "."+sCls+":hover{color:blue;}") || !strings.Contains(sCSS, "."+sCls+":focus{color:blue;}") {
		t.Fatalf("expected shared sibling pointer in both :hover and :focus, got:\n%s", sCSS)
	}
}

func TestIsolationMaskAndMediaRules(t *testing.T) {
	s := Style{
		Isolation:       "isolate",
		MaskImage:       "radial-gradient(ellipse at center, black 40%, transparent 100%)",
		WebkitMaskImage: "radial-gradient(ellipse at center, black 40%, transparent 100%)",
		MotionSafe:      &Style{Animation: "pulse 2s infinite"},
		ForcedColors:    &Style{Outline: "2px solid Highlight"},
	}
	if !s.HasRules() {
		t.Fatal("expected HasRules() == true with MotionSafe/ForcedColors")
	}
	inline := s.CSS()
	for _, want := range []string{
		"isolation:isolate;",
		"mask-image:radial-gradient(ellipse at center, black 40%, transparent 100%);",
		"-webkit-mask-image:radial-gradient(ellipse at center, black 40%, transparent 100%);",
	} {
		if !strings.Contains(inline, want) {
			t.Errorf("missing %q in inline CSS: %s", want, inline)
		}
	}
	cls, css := s.CompileClass()
	for _, want := range []string{
		"@media (prefers-reduced-motion: no-preference){." + cls + "{animation:pulse 2s infinite;}}",
		"@media (forced-colors: active){." + cls + "{outline:2px solid Highlight;}}",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("missing %q in compiled CSS:\n%s", want, css)
		}
	}

	// Merge preserves and overrides the new fields.
	merged := s.Merge(Style{
		Isolation:    "auto",
		ForcedColors: &Style{BorderColor: "ButtonText"},
	})
	if merged.Isolation != "auto" || merged.MaskImage == "" || merged.WebkitMaskImage == "" {
		t.Fatalf("unexpected merged fields: %+v", merged)
	}
	if merged.MotionSafe == nil || merged.MotionSafe.Animation != "pulse 2s infinite" {
		t.Fatalf("expected MotionSafe preserved in Merge, got %+v", merged.MotionSafe)
	}
	if merged.ForcedColors == nil || merged.ForcedColors.Outline != "2px solid Highlight" || merged.ForcedColors.BorderColor != "ButtonText" {
		t.Fatalf("expected ForcedColors merged, got %+v", merged.ForcedColors)
	}
	// Mutating cloned sub-styles must not affect the original style.
	merged.MotionSafe.Animation = "none"
	if s.MotionSafe.Animation != "pulse 2s infinite" {
		t.Fatalf("expected cloneStyle to deep-copy MotionSafe, original mutated to %q", s.MotionSafe.Animation)
	}
	mergedOnly := (Style{}).Merge(s)
	mergedOnly.ForcedColors.Outline = "none"
	if s.ForcedColors.Outline != "2px solid Highlight" {
		t.Fatalf("expected cloneStyle to deep-copy ForcedColors, original mutated to %q", s.ForcedColors.Outline)
	}
}

func TestBelowBreakpoints(t *testing.T) {
	s := Style{
		BelowSm: &Style{Gap: "4px"},
		BelowMd: &Style{Gap: "8px"},
		BelowLg: &Style{Gap: "12px"},
		BelowXl: &Style{Gap: "16px"},
	}
	cls, css := s.CompileClass()
	want := "@media (max-width: 1279px){." + cls + "{gap:16px;}}\n" +
		"@media (max-width: 1023px){." + cls + "{gap:12px;}}\n" +
		"@media (max-width: 767px){." + cls + "{gap:8px;}}\n" +
		"@media (max-width: 639px){." + cls + "{gap:4px;}}\n"
	if cls == "" || css != want {
		t.Fatalf("got %q, want widest to narrowest %q", css, want)
	}

	merged := s.Merge(Style{BelowMd: &Style{Color: "red"}})
	other, rules := merged.CompileClass()
	if other == cls || !strings.Contains(rules, "@media (max-width: 767px){."+other+"{gap:8px;color:red;}") {
		t.Fatalf("missing merged override or stale class: %s", rules)
	}
}

func TestNestedBelowBreakpoint(t *testing.T) {
	fade := DefineKeyframes("fade", map[string]Style{"to": {Opacity: "1"}})
	s := Style{Hover: &Style{BelowSm: &Style{Color: "red", Keyframe: &fade}}}
	clone := s.Merge(Style{})
	clone.Hover.BelowSm.Color = "blue"
	cls, css := s.CompileClass()
	if !strings.Contains(css, "@media (max-width: 639px){."+cls+":hover{color:red;}") {
		t.Fatalf("missing or mutated nested rule: %s", css)
	}
	keys, _ := (Style{BelowSm: s.Hover.BelowSm}).CompileAtRules()
	if len(keys) != 1 || keys[0] != "@keyframes fade" {
		t.Fatalf("missing breakpoint keyframes: %v", keys)
	}
}

func TestCompileAtRulesCollectsNestedSubStyles(t *testing.T) {
	fade := DefineKeyframes("rmFade", map[string]Style{
		"from": {Opacity: "0"},
		"to":   {Opacity: "1"},
	})
	s := Style{
		Color: "inherit",
		ReducedMotion: &Style{
			Animation: "rmFade 0.2s ease both",
			Keyframes: []Keyframes{fade},
		},
	}
	keys, rules := s.CompileAtRules()
	if len(keys) != 1 || keys[0] != "@keyframes rmFade" || !strings.Contains(rules[0], "@keyframes rmFade") {
		t.Fatalf("expected @keyframes rmFade collected from ReducedMotion, got keys=%v rules=%v", keys, rules)
	}
}

func TestBackgroundClipAndWebkitTextFill(t *testing.T) {
	s := Style{
		Bg:                   "linear-gradient(90deg, #fbbf24, #fde68a)",
		BackgroundClip:       "text",
		WebkitBackgroundClip: "text",
		WebkitTextFillColor:  "transparent",
	}
	inline := s.CSS()
	for _, want := range []string{
		"background-clip:text;",
		"-webkit-background-clip:text;",
		"-webkit-text-fill-color:transparent;",
	} {
		if !strings.Contains(inline, want) {
			t.Errorf("missing %q in inline CSS: %s", want, inline)
		}
	}
	merged := (Style{}).Merge(s)
	if merged.BackgroundClip != "text" || merged.WebkitBackgroundClip != "text" || merged.WebkitTextFillColor != "transparent" {
		t.Fatalf("unexpected merged gradient text fields: %+v", merged)
	}
}

func TestMergeModernCSSFields(t *testing.T) {
	base := Style{
		AnimationTimeline: "scroll()",
		Starting:          &Style{Opacity: "0"},
		Exit:              &Style{Opacity: "0"},
		Themes:            map[string]*Style{"ocean": {Color: "#fff"}},
		ThemeDefs:         []Theme{DefineRootVars(map[string]string{"a": "1", "b": "2"})},
		Properties:        []CSSProperty{DefineProperty("--angle", "<angle>", "0deg", false)},
		Supports:          map[string]*Style{"display: grid": {Display: "grid"}},
	}
	override := Style{
		AnimationRange: "entry 0% cover 50%",
		Starting:       &Style{Transform: "translateY(8px)"},
		Exit:           &Style{Transform: "translateY(4px)"},
		Themes:         map[string]*Style{"ocean": {Bg: "#000"}, "sunset": {Color: "#fff"}},
		ThemeDefs:      []Theme{DefineRootVars(map[string]string{"b": "20", "c": "3"})},
		Property:       &CSSProperty{Name: "--angle", Syntax: "<angle>", InitialValue: "45deg", Inherits: true},
		Supports:       map[string]*Style{"display: grid": {Gap: "8px"}},
	}
	merged := base.Merge(override)
	if merged.AnimationTimeline != "scroll()" || merged.AnimationRange != "entry 0% cover 50%" {
		t.Fatalf("unexpected animation fields: %q / %q", merged.AnimationTimeline, merged.AnimationRange)
	}
	if merged.Starting.Opacity != "0" || merged.Starting.Transform != "translateY(8px)" {
		t.Fatalf("unexpected Starting merge: %+v", merged.Starting)
	}
	if merged.Exit.Opacity != "0" || merged.Exit.Transform != "translateY(4px)" {
		t.Fatalf("unexpected Exit merge: %+v", merged.Exit)
	}
	if merged.Themes["ocean"].Color != "#fff" || merged.Themes["ocean"].Bg != "#000" || merged.Themes["sunset"].Color != "#fff" {
		t.Fatalf("unexpected Themes merge: %+v", merged.Themes)
	}
	if merged.Supports["display: grid"].Display != "grid" || merged.Supports["display: grid"].Gap != "8px" {
		t.Fatalf("unexpected Supports merge: %+v", merged.Supports)
	}
	if len(merged.Properties) != 1 || merged.Properties[0].InitialValue != "45deg" || !merged.Properties[0].Inherits {
		t.Fatalf("unexpected Properties merge: %+v", merged.Properties)
	}
	if len(merged.ThemeDefs) != 1 || merged.ThemeDefs[0].Vars["a"] != "1" || merged.ThemeDefs[0].Vars["b"] != "20" || merged.ThemeDefs[0].Vars["c"] != "3" {
		t.Fatalf("unexpected ThemeDefs merge: %+v", merged.ThemeDefs)
	}
	// Mutating base ThemeDefs map must not mutate merged copy.
	base.ThemeDefs[0].Vars["a"] = "mutated"
	if merged.ThemeDefs[0].Vars["a"] != "1" {
		t.Fatalf("ThemeDefs merge aliased base map")
	}
}

func TestParentSelectorsInRules(t *testing.T) {
	s := Style{
		Display: "none",
		Rules: map[string]*Style{
			"::after": {Content: `""`},
			`#gox-root[data-gox-state="reconnecting"] &`: {
				Display: "block",
				Hover:   &Style{Opacity: "0.9"},
				Lg:      &Style{Padding: Px(12)},
			},
			`.group:hover & > span`: {Color: "#38bdf8"},
			`& .bad &`:              {Display: "inline"},
			`bad { &`:               {Display: "inline"},
			`</style> &`:            {Display: "inline"},
		},
		Dark: &Style{
			Rules: map[string]*Style{
				`[data-busy="1"] &`: {Opacity: "0.5"},
			},
		},
	}
	cls, css := s.CompileClass()
	for _, want := range []string{
		"." + cls + `::after{content:"";}`,
		`#gox-root[data-gox-state="reconnecting"] .` + cls + `{display:block;}`,
		`#gox-root[data-gox-state="reconnecting"] .` + cls + `:hover{opacity:0.9;}`,
		`@media (min-width: 1024px){#gox-root[data-gox-state="reconnecting"] .` + cls + `{padding:12px;}}`,
		`.group:hover .` + cls + ` > span{color:#38bdf8;}`,
		`body.dark [data-busy="1"] .` + cls + `{opacity:0.5;}`,
	} {
		if !strings.Contains(css, want) {
			t.Errorf("missing %q in:\n%s", want, css)
		}
	}
	for _, bad := range []string{".bad", "bad {", "</style>"} {
		if strings.Contains(css, bad) {
			t.Errorf("unsafe or multi-& selector %q leaked into:\n%s", bad, css)
		}
	}
}

func TestAdvancedAnimationAndSVGProps(t *testing.T) {
	base := Style{
		BackgroundSize:     "200% 200%",
		BackgroundPosition: "0% 50%",
		TransformOrigin:    "center center",
		TransformStyle:     "preserve-3d",
		Perspective:        "800px",
		BackfaceVisibility: "hidden",
		WillChange:         "transform, opacity",
		StrokeDasharray:    "100",
		StrokeDashoffset:   "40",
	}
	wantCSS := strings.Join([]string{
		"background-size:200% 200%;",
		"background-position:0% 50%;",
		"transform-origin:center center;",
		"transform-style:preserve-3d;",
		"perspective:800px;",
		"backface-visibility:hidden;",
		"will-change:transform, opacity;",
		"stroke-dasharray:100;",
		"stroke-dashoffset:40;",
	}, "")
	if got := base.CSS(); got != wantCSS {
		t.Fatalf("CSS() =\n%q\nwant\n%q", got, wantCSS)
	}

	s := base
	s.Hover = &Style{BackgroundPosition: "100% 50%", StrokeDashoffset: "0"}
	cls, compiled := s.CompileClass()
	if !strings.Contains(compiled, "."+cls+":hover{background-position:100% 50%;stroke-dashoffset:0;}") {
		t.Fatalf("unexpected compiled hover rule:\n%s", compiled)
	}

	merged := base.Merge(Style{
		BackgroundSize:   "cover",
		TransformOrigin:  "top left",
		Perspective:      "1200px",
		WillChange:       "opacity",
		StrokeDashoffset: "0",
	})
	if merged.BackgroundSize != "cover" || merged.BackgroundPosition != "0% 50%" ||
		merged.TransformOrigin != "top left" || merged.TransformStyle != "preserve-3d" ||
		merged.Perspective != "1200px" || merged.BackfaceVisibility != "hidden" ||
		merged.WillChange != "opacity" || merged.StrokeDasharray != "100" ||
		merged.StrokeDashoffset != "0" {
		t.Fatalf("unexpected Merge() result: %+v", merged)
	}
}

func TestModernStyleFields(t *testing.T) {
	s := Style{
		Order: "1", BackgroundImage: "url(icon.svg)", BackgroundRepeat: "no-repeat",
		TransitionBehavior: "allow-discrete", InterpolateSize: "allow-keywords",
		ScrollbarWidth: "thin", ScrollbarColor: "blue white", ScrollbarGutter: "stable",
		OverscrollBehavior: "contain", ScrollBehavior: "smooth",
	}
	want := "order:1;scrollbar-width:thin;scrollbar-color:blue white;scrollbar-gutter:stable;" +
		"overscroll-behavior:contain;scroll-behavior:smooth;background-image:url(icon.svg);" +
		"background-repeat:no-repeat;transition-behavior:allow-discrete;interpolate-size:allow-keywords;"
	for _, style := range []Style{s, s.Merge(Style{}), (Style{}).Merge(s)} {
		if got := style.CSS(); got != want {
			t.Fatalf("CSS() = %q, want %q", got, want)
		}
	}
	if got := s.Merge(Style{Order: "2"}).CSS(); !strings.HasPrefix(got, "order:2;") {
		t.Fatalf("order override missing in %q", got)
	}
}

func TestRootInterpolateSize(t *testing.T) {
	root := DefineRootVars(map[string]string{"interpolate-size": "token"})
	root.InterpolateSize = "allow-keywords"
	if got := root.CSS(); got != ":root{--interpolate-size:token;interpolate-size:allow-keywords;}\n" {
		t.Fatalf("custom property collision: %q", got)
	}
	base := Style{ThemeDefs: []Theme{root}}
	override := Theme{InterpolateSize: "numeric-only"}
	if got := override.CSS(); got != ":root{interpolate-size:numeric-only;}\n" {
		t.Fatalf("standalone root declaration: %q", got)
	}
	merged := base.Merge(Style{ThemeDefs: []Theme{override}})
	if got := merged.ThemeDefs[0].CSS(); got != ":root{--interpolate-size:token;interpolate-size:numeric-only;}\n" {
		t.Fatalf("merged root: %q", got)
	}
	for _, th := range []Theme{
		{Name: "ocean", InterpolateSize: "allow-keywords"},
		{InterpolateSize: "unknown"},
		{InterpolateSize: "allow-keywords;color:red"},
	} {
		if got := th.CSS(); got != "" {
			t.Fatalf("unexpected declaration: %q", got)
		}
	}
}

func TestThemeKeyframes(t *testing.T) {
	fade := DefineKeyframes("fade", map[string]Style{"to": {Opacity: "1"}})
	root := Theme{Keyframes: []Keyframes{fade}}
	ocean := DefineTheme("ocean", map[string]string{"accent": "blue"})
	ocean.Keyframes = []Keyframes{fade}
	const rule = "@keyframes fade{to{opacity:1;}}\n"

	if got := root.CSS(); got != rule {
		t.Fatalf("keyframes without variables: %q", got)
	}
	if got := CompileThemes(root, ocean); strings.Count(got, rule) != 1 || !strings.Contains(got, `[data-theme="ocean"]{--accent:blue;}`) {
		t.Fatalf("expected one shared animation and the ocean palette: %q", got)
	}
	s := Style{ThemeDefs: []Theme{root, ocean}, Keyframe: &fade}
	keys, rules := s.CompileAtRules()
	if len(keys) != 2 || strings.Count(strings.Join(rules, ""), rule) != 1 {
		t.Fatalf("expected one palette and one animation, got %v %v", keys, rules)
	}
	nested := Style{Hover: &Style{ThemeDefs: []Theme{root}}}
	keys, rules = nested.CompileAtRules()
	if len(keys) != 1 || keys[0] != "@keyframes fade" || rules[0] != rule {
		t.Fatalf("unexpected nested rules: %v %v", keys, rules)
	}
	keys, _ = nested.CompileAtRulesIfMissing(func(key string) bool { return key == "@keyframes fade" })
	if len(keys) != 0 {
		t.Fatalf("re-emitted a registered animation: %v", keys)
	}
}

func TestThemeKeyframesUseIndependentRuleKeys(t *testing.T) {
	fade := DefineKeyframes("fade", map[string]Style{"to": {Opacity: "1"}})
	dim := DefineKeyframes("fade", map[string]Style{"to": {Opacity: "0.5"}})
	invalid := Theme{Name: "bad;name", Keyframes: []Keyframes{dim}}
	if got := invalid.CSS(); got != "" {
		t.Fatalf("invalid theme emitted %q", got)
	}
	root := Theme{Vars: map[string]string{"ink": "blue"}, Keyframes: []Keyframes{fade}}
	s := Style{ThemeDefs: []Theme{invalid, root}}
	keys, rules := s.CompileAtRulesIfMissing(func(key string) bool { return key == "@theme :root" })
	if len(keys) != 1 || keys[0] != "@keyframes fade" || rules[0] != fade.CSS() {
		t.Fatalf("a cached palette must not hide new keyframes: %v %v", keys, rules)
	}
	s.Keyframe = &dim
	_, rules = s.CompileAtRules()
	if got := strings.Join(rules, ""); !strings.Contains(got, dim.CSS()) || strings.Contains(got, fade.CSS()) {
		t.Fatalf("expected the style's explicit keyframe to win, got %q", got)
	}
}

func TestMergeThemeKeyframes(t *testing.T) {
	fade := DefineKeyframes("fade", map[string]Style{"to": {Opacity: "1"}})
	dim := DefineKeyframes("fade", map[string]Style{"to": {Opacity: "0.5"}})
	base := Style{ThemeDefs: []Theme{{Keyframes: []Keyframes{fade}}}}
	override := Style{ThemeDefs: []Theme{{Keyframes: []Keyframes{dim}}}}
	merged := base.Merge(override)
	nested := Style{Hover: &base}.Merge(Style{})
	fade.Steps["to"] = Style{Opacity: "0"}
	dim.Steps["to"] = Style{Opacity: "0"}
	if got := merged.ThemeDefs[0].CSS(); got != "@keyframes fade{to{opacity:0.5;}}\n" {
		t.Fatalf("expected an independent copy of the override, got %q", got)
	}
	if got := nested.Hover.ThemeDefs[0].CSS(); got != "@keyframes fade{to{opacity:1;}}\n" {
		t.Fatalf("nested theme shared keyframe steps: %q", got)
	}
}
