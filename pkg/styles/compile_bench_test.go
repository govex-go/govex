package styles

import (
	"strconv"
	"strings"
	"testing"
)

var benchmarkCompiledClass, benchmarkCompiledCSS string

func BenchmarkStyleCompileClass(b *testing.B) {
	for _, tc := range []struct {
		name  string
		style Style
		rule  string
	}{
		{
			name:  "inline_only",
			style: Style{Bg: Colors.White, Padding: Px(12)},
		},
		{
			name:  "hover",
			style: Style{Padding: Px(12), Hover: &Style{Bg: Colors.Gray100}},
			rule:  ":hover{background:#f3f4f6;}",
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
			rule: "@media (min-width: 768px)",
		},
	} {
		b.Run(tc.name, func(b *testing.B) {
			class, css := tc.style.CompileClass()
			if tc.rule == "" {
				if class != "" || css != "" {
					b.Fatalf("inline-only CompileClass() = (%q, %q), want empty class and CSS", class, css)
				}
			} else if !strings.HasPrefix(class, "gx-") || !strings.Contains(css, "."+class) ||
				!strings.Contains(css, tc.rule) {
				b.Fatalf("CompileClass() = (%q, %q), want a generated class and %q", class, css, tc.rule)
			}

			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				benchmarkCompiledClass, benchmarkCompiledCSS = tc.style.CompileClass()
			}
		})
	}

	richRules := Style{
		Display: "flex",
		Gap:     "16px",
		Padding: "20px",
		Radius:  "14px",
		Bg:      "var(--card)",
		Extra:   map[string]string{"border-color": "var(--rule)", "box-shadow": "0 1px 2px rgba(0,0,0,.05)"},
		Md:      &Style{Padding: "32px"},
		Rules: map[string]*Style{
			" > h2":    {FontSize: "20px", FontWeight: "700"},
			" > p":     {Color: "var(--mute)", FontSize: "15px"},
			" a":       {Color: "var(--link)", TextDecoration: "none"},
			" a:hover": {TextDecoration: "underline"},
			" .ic":     {Width: "18px", Height: "18px"},
			" .badge":  {Display: "inline-flex", Padding: "2px 8px"},
			" .meta":   {Color: "var(--mute)", FontSize: "13px"},
			" .foot":   {MarginTop: "12px"},
			" .extra":  {Overflow: "hidden"},
			" .extra2": {MinWidth: "0"},
		},
	}

	b.Run("rich_rules_cached", func(b *testing.B) {
		_, _ = richRules.CompileClass()
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			benchmarkCompiledClass, benchmarkCompiledCSS = richRules.CompileClass()
		}
	})

	override := Style{
		Bg:     "var(--sun)",
		Margin: "8px 0 0",
		Md:     &Style{Margin: "16px 0 0"},
	}
	b.Run("merge_and_compile_cached", func(b *testing.B) {
		_, _ = richRules.Merge(override).CompileClass()
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			benchmarkCompiledClass, benchmarkCompiledCSS = richRules.Merge(override).CompileClass()
		}
	})

	overlapping := Style{Rules: map[string]*Style{
		" > h2": {Color: "var(--accent)"},
		" > p":  {FontSize: "16px"},
		" a":    {FontWeight: "600"},
	}}
	b.Run("overlapping_rules_cached", func(b *testing.B) {
		_, _ = richRules.Merge(overlapping).CompileClass()
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			benchmarkCompiledClass, benchmarkCompiledCSS = richRules.Merge(overlapping).CompileClass()
		}
	})

	b.Run("inline_css", func(b *testing.B) {
		plain := Style{Display: "flex", AlignItems: "center", Gap: "8px", Padding: "12px 16px", Color: "#111"}
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			benchmarkCompiledCSS = plain.CSS()
		}
	})

}
func BenchmarkMergeStyleMapNilEntries(b *testing.B) {
	// 80% nil entries, 20% live entries: exercises the live-count sizing in mergeStyleMap.
	base := make(map[string]*Style, 50)
	for i := 0; i < 50; i++ {
		if i%5 == 0 {
			base[strconv.Itoa(i)] = &Style{Color: "red"}
		} else {
			base[strconv.Itoa(i)] = nil
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = mergeStyleMap(base, nil)
	}
}

func BenchmarkStyleMergeExtraClone(b *testing.B) {
	// s.Extra with ~50 keys, override.Extra empty: exercises the maps.Clone path.
	extra := make(map[string]string, 50)
	for i := 0; i < 50; i++ {
		extra[strconv.Itoa(i)] = "value"
	}
	base := Style{Extra: extra}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = base.Merge(Style{})
	}
}
