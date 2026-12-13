package styles

import (
	"sort"
	"strconv"
	"strings"
	"testing"
)

var (
	largeShadow      = strings.Repeat("0 1px 2px rgba(0, 0, 0, 0.05), ", 24) + "none"
	largeFont        = strings.Repeat("Inter, ", 40) + "sans-serif"
	largeHoverShadow = strings.Repeat("0 4px 8px rgba(0, 0, 0, 0.1), ", 24) + "none"
	largeCustom      = strings.Repeat("x", 600)
)

// manyContainers returns 20 container queries (more rules and keys than any
// fixed scratch buffer) and the stylesheet CompileClass emits for them.
func manyContainers(cls string) (map[string]*Style, string) {
	m := make(map[string]*Style, 20)
	var css strings.Builder
	css.WriteString("." + cls + "{display:flex;}\n")
	keys := make([]string, 0, 20)
	for i := 1; i <= 20; i++ {
		keys = append(keys, strconv.Itoa(i*100)+"px")
	}
	for _, k := range keys {
		m[k] = &Style{Gap: k}
	}
	sort.Strings(keys)
	for _, k := range keys {
		css.WriteString("@container (min-width: " + k + "){." + cls + "{gap:" + k + ";}}\n")
	}
	return m, css.String()
}

var manyContainerRules, manyContainerCSS = manyContainers("gx-7abde201")

// compileClassGoldenCases covers every rule kind CompileClass emits, plus the
// skip paths (nil/empty sub-styles, unsafe values and container queries).
var compileClassGoldenCases = []struct {
	name     string
	style    Style
	wantCls  string
	wantCSS  string
	wantDecl string
}{
	{
		name:     "hover",
		style:    Style{Padding: Px(12), Hover: &Style{Bg: Colors.Gray100}},
		wantCls:  "gx-d38cc400",
		wantCSS:  ".gx-d38cc400{padding:12px;}\n.gx-d38cc400:hover{background:#f3f4f6;}\n",
		wantDecl: "padding:12px;",
	},
	{
		name: "pseudo_states_and_dark",
		style: Style{
			Display: "flex",
			Color:   Colors.Gray900,
			Hover:   &Style{Bg: Colors.Gray100, Cursor: "pointer"},
			Focus:   &Style{Border: Border(2, Colors.Blue500)},
			Active:  &Style{Transform: "scale(0.98)"},
			Dark:    &Style{Bg: Colors.Gray900, Color: Colors.White},
		},
		wantCls:  "gx-a7be3271",
		wantCSS:  ".gx-a7be3271{display:flex;color:#111827;}\n.gx-a7be3271:hover{background:#f3f4f6;cursor:pointer;}\n.gx-a7be3271:focus{border:2px solid #3b82f6;}\n.gx-a7be3271:active{transform:scale(0.98);}\nbody.dark .gx-a7be3271{background:#111827;color:#ffffff;}\n",
		wantDecl: "display:flex;color:#111827;",
	},
	{
		name: "responsive",
		style: Style{
			Padding: Px(12),
			Hover:   &Style{Bg: Colors.Gray100},
			Dark:    &Style{Color: Colors.White},
			Md:      &Style{Padding: Px(24)},
			Container: map[string]*Style{
				"480px": {FlexDirection: "row"},
				"720px": {FlexDirection: "column"},
			},
		},
		wantCls:  "gx-f79ce97b",
		wantCSS:  ".gx-f79ce97b{padding:12px;}\n.gx-f79ce97b:hover{background:#f3f4f6;}\nbody.dark .gx-f79ce97b{color:#ffffff;}\n@media (min-width: 768px){.gx-f79ce97b{padding:24px;}}\n@container (min-width: 480px){.gx-f79ce97b{flex-direction:row;}}\n@container (min-width: 720px){.gx-f79ce97b{flex-direction:column;}}\n",
		wantDecl: "padding:12px;",
	},
	{
		name: "all_breakpoints_containers_reduced_motion",
		style: Style{
			GridCols:            "1fr",
			GridTemplateColumns: "repeat(4, 1fr)",
			Transition:          "all 0.2s ease",
			Extra:               map[string]string{"z-extra": "1", "a-extra": "url(x;y)"},
			Sm:                  &Style{Gap: Px(4)},
			Md:                  &Style{Gap: Px(8), Extra: map[string]string{"--gap": "8px"}},
			Lg:                  &Style{Gap: Px(12)},
			Xl:                  &Style{Gap: Px(16), MaxWidth: Px(1280)},
			Container: map[string]*Style{
				"card 480px":                      {FlexDirection: "row"},
				"(max-width: 300px)":              {Display: "none"},
				" 900px ":                         {Width: "50%"},
				"bad{":                            {Display: "block"},
				"empty":                           {},
				"nil":                             nil,
				"sidebar (orientation: portrait)": {Height: "auto"},
			},
			ReducedMotion: ReducedMotionNone(),
		},
		wantCls:  "gx-12f4d22d",
		wantCSS:  ".gx-12f4d22d{grid-template-columns:repeat(4, 1fr);transition:all 0.2s ease;a-extra:url(x;y);z-extra:1;}\n@media (min-width: 640px){.gx-12f4d22d{gap:4px;}}\n@media (min-width: 768px){.gx-12f4d22d{gap:8px;--gap:8px;}}\n@media (min-width: 1024px){.gx-12f4d22d{gap:12px;}}\n@media (min-width: 1280px){.gx-12f4d22d{gap:16px;max-width:1280px;}}\n@container (min-width: 900px){.gx-12f4d22d{width:50%;}}\n@container (max-width: 300px){.gx-12f4d22d{display:none;}}\n@container card (min-width: 480px){.gx-12f4d22d{flex-direction:row;}}\n@container sidebar (orientation: portrait){.gx-12f4d22d{height:auto;}}\n@media (prefers-reduced-motion: reduce){.gx-12f4d22d{animation:none !important;transition:none !important;}}\n",
		wantDecl: "grid-template-columns:repeat(4, 1fr);transition:all 0.2s ease;a-extra:url(x;y);z-extra:1;",
	},
	{
		name: "empty_and_unsafe_subrules_skipped",
		style: Style{
			Hover:         &Style{},
			Focus:         &Style{Bg: "red;}body{x:y"},
			Active:        &Style{Color: "</style><b>"},
			Dark:          &Style{Opacity: "0.5"},
			ReducedMotion: &Style{},
			Extra:         map[string]string{"bad prop": "1", "good-prop": "2"},
		},
		wantCls:  "gx-7c4bbda2",
		wantCSS:  ".gx-7c4bbda2{good-prop:2;}\nbody.dark .gx-7c4bbda2{opacity:0.5;}\n",
		wantDecl: "good-prop:2;",
	},
	{
		name: "literal_placeholder_in_declaration",
		style: Style{
			Extra: map[string]string{"--label": "\"%CLS%\""},
			Hover: &Style{Extra: map[string]string{"content": "\"%CLS%\""}},
		},
		wantCls:  "gx-c4b92d36",
		wantCSS:  ".gx-c4b92d36{--label:\"%CLS%\";}\n.gx-c4b92d36:hover{content:\"%CLS%\";}\n",
		wantDecl: "--label:\"%CLS%\";",
	},
	{
		name:     "only_nil_container_rule",
		style:    Style{Bg: Colors.White, Container: map[string]*Style{"480px": nil}},
		wantCls:  "gx-a7c58ac2",
		wantCSS:  ".gx-a7c58ac2{background:#ffffff;}\n",
		wantDecl: "background:#ffffff;",
	},
	{
		name:     "inline_only",
		style:    Style{Bg: Colors.White, Padding: Px(12)},
		wantDecl: "padding:12px;background:#ffffff;",
	},
	{
		name:  "rules_without_declarations",
		style: Style{Hover: &Style{}, Dark: &Style{Bg: "red;"}, Container: map[string]*Style{"480px": {}}},
	},
	{
		// Larger than any fixed scratch buffer, so the growth path is pinned too.
		name: "large_stylesheet",
		style: Style{
			Shadow:     largeShadow,
			FontFamily: largeFont,
			Hover:      &Style{Shadow: largeHoverShadow},
			Lg:         &Style{Extra: map[string]string{"--long": largeCustom}},
		},
		wantCls: "gx-731fb300",
		wantCSS: ".gx-731fb300{box-shadow:" + largeShadow + ";font-family:" + largeFont + ";}\n" +
			".gx-731fb300:hover{box-shadow:" + largeHoverShadow + ";}\n" +
			"@media (min-width: 1024px){.gx-731fb300{--long:" + largeCustom + ";}}\n",
		wantDecl: "box-shadow:" + largeShadow + ";font-family:" + largeFont + ";",
	},
	{
		name:     "many_container_queries",
		style:    Style{Display: "flex", Container: manyContainerRules},
		wantCls:  "gx-7abde201",
		wantCSS:  manyContainerCSS,
		wantDecl: "display:flex;",
	},
	{
		name: "keyframes_only",
		style: Style{
			Animation: "spin 1s linear infinite",
			Keyframes: []Keyframes{DefineKeyframes("spin", map[string]Style{"to": {Transform: "rotate(360deg)"}})},
		},
		wantCls:  "gx-f2481aa6",
		wantCSS:  ".gx-f2481aa6{animation:spin 1s linear infinite;}\n",
		wantDecl: "animation:spin 1s linear infinite;",
	},
}

// TestCompileClassOutputIsStable pins the exact class names and stylesheet
// bytes CompileClass produces, so allocation work cannot change rendered CSS
// or the gx-xxxxxxxx hashes clients already hold.
func TestCompileClassOutputIsStable(t *testing.T) {
	for _, tc := range compileClassGoldenCases {
		t.Run(tc.name, func(t *testing.T) {
			cls, css := tc.style.CompileClass()
			if cls != tc.wantCls || css != tc.wantCSS {
				t.Errorf("CompileClass() =\n(%q,\n %q)\nwant\n(%q,\n %q)", cls, css, tc.wantCls, tc.wantCSS)
			}
			if decl := tc.style.CSS(); decl != tc.wantDecl {
				t.Errorf("CSS() = %q, want %q", decl, tc.wantDecl)
			}
		})
	}
}
