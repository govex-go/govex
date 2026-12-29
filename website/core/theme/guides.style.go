package theme

import "github.com/govex-go/govex/pkg/styles"

// Guide page layout, sidebar, outline, step links, and prose styles (migrated from guides.css).
var (
	GuideNav = styles.Style{
		Lg: &styles.Style{
			BorderRight: "1px solid var(--rule)",
		},
		Rules: map[string]*styles.Style{
			" a": {
				Display:        "flex",
				AlignItems:     "center",
				Gap:            "12px",
				MarginBottom:   "2px",
				Padding:        "8px 12px",
				Radius:         "8px",
				Color:          "var(--body)",
				FontSize:       "16px",
				LineHeight:     "24px",
				TextDecoration: "none",
				Lg:             &styles.Style{Padding: "5px 12px"},
				Hover: &styles.Style{
					Bg: "var(--soft)",
				},
			},
			" nav p": {
				Margin:     "18px 0 4px",
				Padding:    "0 12px",
				Color:      "var(--ink)",
				FontWeight: "700",
				FontSize:   "16px",
				LineHeight: "24px",
			},
			" nav p:first-child": {MarginTop: "0"},
			" a[aria-current]": {
				Bg:         "var(--pick)",
				Color:      "var(--link)",
				FontWeight: "700",
			},
		},
	}

	GuidePicker = styles.Style{
		Margin:       "0 -20px",
		BorderBottom: "1px solid var(--rule)",
		Bg:           "var(--soft)",
		Md: &styles.Style{
			Margin: "0 -40px",
		},
		Lg: &styles.Style{
			Display: "none",
		},
		Rules: map[string]*styles.Style{
			" summary": {
				Display:    "flex",
				AlignItems: "center",
				Gap:        "10px",
				Padding:    "12px 20px",
				Color:      "var(--ink)",
				FontWeight: "600",
				FontSize:   "16px",
				LineHeight: "24px",
				ListStyle:  "none",
				Cursor:     "pointer",
				Md: &styles.Style{
					Padding: "12px 40px",
				},
			},
			" summary::-webkit-details-marker": {
				Display: "none",
			},
			" .ic": {
				MarginLeft: "auto",
			},
			"[open] .ic": {
				Transform: "rotate(180deg)",
			},
			" nav": {
				Padding: "6px 8px 12px",
				Md: &styles.Style{
					Padding: "6px 28px 12px",
				},
			},
		},
	}

	GuideSide = styles.Style{
		Display: "none",
		Lg: &styles.Style{
			Position:   "sticky",
			Top:        "73px",
			Display:    "block",
			MaxHeight:  "calc(100vh - 73px)",
			OverflowY:  "auto",
			Padding:    "40px 32px 40px 3px",
			MarginLeft: "-3px",
		},
	}

	GuideOutline = styles.Style{
		Display: "none",
		Xl: &styles.Style{
			Position:  "sticky",
			Top:       "73px",
			Display:   "block",
			MaxHeight: "calc(100vh - 73px)",
			OverflowY: "auto",
			Padding:   "56px 0 40px",
		},
		Rules: map[string]*styles.Style{
			" p": {
				Margin:     "0 0 9px",
				Color:      "var(--ink)",
				FontWeight: "700",
				FontSize:   "15px",
				LineHeight: "24px",
			},
			" a": {
				Display:        "block",
				MarginBottom:   "9px",
				Color:          "var(--mute)",
				FontSize:       "15px",
				LineHeight:     "22px",
				TextDecoration: "none",
				OverflowWrap:   "anywhere",
				Hover: &styles.Style{
					Color:               "var(--ink)",
					TextDecoration:      "underline",
					TextUnderlineOffset: "3px",
				},
			},
			` a[data-level="3"]`: {
				PaddingLeft: "14px",
			},
			" a.here": {
				Color:      "var(--link)",
				FontWeight: "600",
			},
		},
	}

	Step = styles.Style{
		Display:        "flex",
		AlignItems:     "center",
		Gap:            "16px",
		Padding:        "16px 18px",
		Border:         "1px solid var(--rule)",
		Radius:         "10px",
		Color:          "var(--ink)",
		FontFamily:     "var(--display)",
		FontWeight:     "800",
		FontSize:       "20px",
		LineHeight:     "26px",
		LetterSpacing:  "-0.02em",
		TextDecoration: "none",
		Hover: &styles.Style{
			BorderColor: "var(--ink)",
		},
		Rules: map[string]*styles.Style{
			" small": {
				Display:       "block",
				Color:         "var(--mute)",
				FontFamily:    "var(--text)",
				FontWeight:    "400",
				FontSize:      "15px",
				LineHeight:    "22px",
				LetterSpacing: "0",
			},
			" .ic": {
				Color: "var(--link)",
			},
		},
	}

	StepNext = Step.Merge(styles.Style{
		JustifyContent: "flex-end",
		TextAlign:      "right",
		GridColumn:     "-2",
	})

	Prose = styles.Style{
		Rules: map[string]*styles.Style{
			" > :first-child": {MarginTop: "0"},
			" p":              {Margin: "14px 0"},
			" :is(h2, h3, h4)": {
				Color:         "var(--ink)",
				FontFamily:    "var(--display)",
				FontWeight:    "800",
				LetterSpacing: "-0.02em",
				OverflowWrap:  "break-word",
			},
			" h2": {
				Margin:     "56px 0 14px",
				FontSize:   "28px",
				LineHeight: "34px",
				Md: &styles.Style{
					FontSize:   "34px",
					LineHeight: "42px",
				},
			},
			" h3": {
				Margin:     "36px 0 14px",
				FontSize:   "21px",
				LineHeight: "28px",
				Md: &styles.Style{
					FontSize:   "23px",
					LineHeight: "28px",
				},
			},
			" h4": {
				Margin:     "28px 0 14px",
				FontSize:   "18px",
				LineHeight: "24px",
				Md: &styles.Style{
					FontSize: "19px",
				},
			},
			" :is(h2, h3, h4) a": {
				Color:          "inherit",
				TextDecoration: "none",
				Hover: &styles.Style{
					TextDecoration:      "underline",
					TextUnderlineOffset: "5px",
					Extra:               map[string]string{"text-decoration-thickness": "2px"},
				},
			},
			" a": {
				TextUnderlineOffset: "3px",
			},
			" strong": {
				Color:      "var(--ink)",
				FontWeight: "700",
			},
			" :not(pre) > code": {
				Color:        "var(--ink)",
				FontWeight:   "500",
				FontSize:     "0.94em",
				OverflowWrap: "anywhere",
			},
			" :is(h2, h3, h4) code": {
				Extra: map[string]string{"font": "inherit"},
			},
			" a code": {
				Color: "inherit !important",
			},
			" :is(ul, ol)": {
				Margin:    "14px 0",
				Padding:   "0",
				ListStyle: "none",
			},
			" li": {
				Position:    "relative",
				Margin:      "8px 0",
				PaddingLeft: "24px",
			},
			" ul > li::before": {
				Content:  `""`,
				Position: "absolute",
				Left:     "2px",
				Top:      "11px",
				Width:    "6px",
				Height:   "6px",
				Bg:       "var(--blue)",
			},
			" ol": {
				Extra: map[string]string{"counter-reset": "n"},
			},
			" ol > li": {
				Extra: map[string]string{"counter-increment": "n"},
			},
			" ol > li::before": {
				Content:    `counter(n) "."`,
				Position:   "absolute",
				Left:       "0",
				Color:      "var(--link)",
				FontWeight: "600",
			},
			" blockquote": {
				Display: "flex",
				Gap:     "14px",
				Margin:  "20px 0",
				Padding: "18px 22px",
				Radius:  "10px",
				Bg:      "var(--pick)",
			},
			" blockquote .ic": {
				Width:     "22px",
				Height:    "22px",
				MarginTop: "3px",
				Color:     "var(--link)",
			},
			" blockquote > div": {
				MinWidth: "0",
			},
			" blockquote > div > :first-child": {
				MarginTop: "0",
			},
			" blockquote > div > :last-child": {
				MarginBottom: "0",
			},
			" .code": {
				Position: "relative",
				Margin:   "16px 0",
				Overflow: "hidden",
				Radius:   "10px",
				Bg:       "var(--code)",
			},
			" .code p": {
				Display:      "flex",
				AlignItems:   "center",
				Gap:          "8px",
				Margin:       "0",
				Padding:      "10px 16px",
				BorderBottom: "1px solid var(--code-rule)",
				Color:        "#b7c2d6",
				FontWeight:   "500",
				FontSize:     "14px",
				LineHeight:   "20px",
			},
			" .code p .ic": {
				Width:  "18px",
				Height: "18px",
				Color:  "#8c9ab5",
			},
			" .code .copy": {
				Position: "absolute",
				Right:    "2px",
				Top:      "1px",
				FontSize: "14px",
			},
			" .code pre": {
				Padding:    "16px 16px 18px",
				FontSize:   "13px",
				LineHeight: "21px",
				Md: &styles.Style{
					FontSize:   "15px",
					LineHeight: "24px",
				},
			},
		},
	}

	// ProseFull pre-merges Prose with ProseTables so Docs renders without per-request cloning.
	ProseFull = Prose.Merge(ProseTables)
)
