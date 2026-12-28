package theme

import "github.com/govex-go/govex/pkg/styles"

// Site header, brand, navigation, and theme/menu icon button styles.
var (
	SiteHeader = styles.Style{
		Position:     "sticky",
		Top:          "0",
		ZIndex:       "30",
		Bg:           "var(--bg)",
		BorderBottom: "1px solid var(--rule)",
		Rules: map[string]*styles.Style{
			`[data-home="true"]`: {
				Position:       "sticky",
				Top:            "0",
				Bg:             "rgba(255, 255, 255, 0.78)",
				BackdropFilter: "blur(12px)",
				BorderColor:    "rgba(0, 87, 255, 0.12)",
				Color:          "var(--ink)",
				Extra:          map[string]string{"-webkit-backdrop-filter": "blur(12px)"},
				Dark: &styles.Style{
					Bg:          "rgba(11, 17, 32, 0.85)",
					BorderColor: "var(--rule)",
					Extra:       map[string]string{"--ink": "#f1f5fb"},
				},
			},
		},
	}

	Brand = styles.Style{
		Display:        "flex",
		AlignItems:     "center",
		Gap:            "10px",
		Color:          "var(--ink)",
		TextDecoration: "none",
		FontFamily:     "var(--display)",
		FontWeight:     "900",
		FontSize:       "20px",
		LineHeight:     "24px",
		LetterSpacing:  "-0.02em",
		Rules: map[string]*styles.Style{
			" img": {
				Display:     "block",
				Width:       "44px",
				Height:      "auto",
				AspectRatio: "92 / 72",
			},
		},
	}

	HeaderEnd = styles.Style{
		Display:     "flex",
		AlignItems:  "center",
		Gap:         "4px",
		MarginRight: "-10px",
	}

	IconBtn = styles.Style{
		Display: "grid",
		Padding: "0",
		Width:   "44px",
		Height:  "44px",
		Border:  "0",
		Radius:  "8px",
		Bg:      "none",
		Color:   "var(--ink)",
		Extra:   map[string]string{"place-items": "center"},
		Hover:   &styles.Style{Bg: "color-mix(in srgb, currentColor 9%, transparent)"},
		Rules: map[string]*styles.Style{
			" .ic-sun": {
				Display: "none",
				Dark:    &styles.Style{Display: "inline-block"},
			},
			" .ic-moon": {
				Dark: &styles.Style{Display: "none"},
			},
			" .ic-x": {Display: "none"},
		},
	}

	MenuBtn = IconBtn.Merge(styles.Style{
		Md: &styles.Style{Display: "none"},
	})

	SiteNav = styles.Style{
		Position: "absolute",
		Left:     "0",
		Right:    "0",
		Top:      "100%",
		Display:  "none",
		Padding:  "12px 20px 32px",
		Bg:       "var(--bg)",
		Height:   "calc(100dvh - 60px)",
		Md: &styles.Style{
			Position:    "static",
			Display:     "flex",
			Padding:     "0",
			Bg:          "transparent",
			Height:      "auto",
			Gap:         "32px",
			MarginRight: "20px",
		},
	}

	NavLink = styles.Style{
		Position:       "relative",
		Display:        "flex",
		AlignItems:     "center",
		Gap:            "18px",
		Padding:        "18px 0",
		BorderBottom:   "1px solid var(--rule)",
		Color:          "var(--ink)",
		TextDecoration: "none",
		FontFamily:     "var(--display)",
		FontWeight:     "800",
		FontSize:       "30px",
		LineHeight:     "36px",
		LetterSpacing:  "-0.02em",
		Md: &styles.Style{
			Gap:           "8px",
			Padding:       "0",
			BorderBottom:  "0",
			Height:        "72px",
			FontFamily:    "var(--text)",
			FontWeight:    "500",
			FontSize:      "17px",
			LineHeight:    "28px",
			LetterSpacing: "0",
		},
		Rules: map[string]*styles.Style{
			" .ic-github": {
				Width:  "30px",
				Height: "30px",
				Margin: "0 5px",
				Md:     &styles.Style{Width: "19px", Height: "19px", Margin: "0"},
			},
			" .ic": {
				Md: &styles.Style{Width: "19px", Height: "19px"},
			},
			" .px": {
				Md: &styles.Style{Display: "none"},
			},
			":hover::after": {
				Md: &styles.Style{
					Content:  `""`,
					Position: "absolute",
					Left:     "0",
					Right:    "0",
					Bottom:   "0",
					Height:   "3px",
					Bg:       "currentColor",
				},
			},
			"[aria-current]": {
				Md: &styles.Style{FontWeight: "700"},
			},
			"[aria-current]::after": {
				Md: &styles.Style{
					Content:  `""`,
					Position: "absolute",
					Left:     "0",
					Right:    "0",
					Bottom:   "0",
					Height:   "3px",
					Bg:       "var(--blue)",
				},
			},
		},
	}
)
