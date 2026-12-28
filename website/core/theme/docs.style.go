package theme

import "github.com/govex-go/govex/pkg/styles"

// Docs index page styles (getting started banner and guide cards).
var (
	DocsStart = styles.Style{
		Display:    "flex",
		FlexWrap:   "wrap",
		AlignItems: "center",
		Gap:        "20px",
		Padding:    "20px",
		Radius:     "14px",
		Bg:         "var(--sun)",
		Color:      "var(--navy)",
		Md: &styles.Style{
			FlexWrap: "nowrap",
			Gap:      "32px",
			Padding:  "36px 40px",
		},
		Rules: map[string]*styles.Style{
			" .px": {
				Extra: map[string]string{"--s": "64px"},
				Md:    &styles.Style{Extra: map[string]string{"--s": "96px"}},
			},
			" > div": {Flex: "1 1 200px"},
			" h2": {
				Margin:        "0",
				FontFamily:    "var(--display)",
				FontWeight:    "900",
				FontSize:      "28px",
				LineHeight:    "32px",
				LetterSpacing: "-0.03em",
				Md:            &styles.Style{FontSize: "40px", LineHeight: "44px"},
			},
			" h2 a": {
				Color:          "inherit",
				TextDecoration: "none",
				Hover: &styles.Style{
					TextDecoration:      "underline",
					TextUnderlineOffset: "5px",
					Extra:               map[string]string{"text-decoration-thickness": "3px"},
				},
			},
			" p": {Margin: "0", FontSize: "18px"},
		},
	}

	DocsStartCmd = styles.Style{
		Display:        "flex",
		AlignItems:     "center",
		JustifyContent: "space-between",
		Gap:            "20px",
		Width:          "100%",
		Padding:        "10px 10px 10px 20px",
		Radius:         "10px",
		Bg:             "var(--navy)",
		Color:          "#fff",
		FontWeight:     "500",
		Md:             &styles.Style{Width: "360px"},
		Rules: map[string]*styles.Style{
			" code": {
				FontSize: "16px",
				Md:       &styles.Style{FontSize: "18px"},
			},
			" .copy": {Color: "#8fb8ff"},
		},
	}

	DocsGuide = styles.Style{
		Display:   "flex",
		Gap:       "18px",
		Padding:   "20px 0",
		BorderTop: "1px solid var(--rule)",
		Md:        &styles.Style{Gap: "28px", Padding: "28px 0"},
		Rules: map[string]*styles.Style{
			" > .px": {
				Extra: map[string]string{"--s": "40px"},
				Md:    &styles.Style{Extra: map[string]string{"--s": "56px"}},
			},
			" > div": {Flex: "1", MinWidth: "0"},
			" h2": {
				Margin:        "0",
				Color:         "var(--ink)",
				FontFamily:    "var(--display)",
				FontWeight:    "800",
				FontSize:      "22px",
				LineHeight:    "32px",
				LetterSpacing: "-0.02em",
				OverflowWrap:  "anywhere",
				Md:            &styles.Style{FontSize: "26px"},
			},
			" h2 a": {
				Display:        "flex",
				AlignItems:     "center",
				JustifyContent: "space-between",
				Gap:            "12px",
				Color:          "inherit",
				TextDecoration: "none",
				Hover:          &styles.Style{TextDecoration: "underline", TextUnderlineOffset: "4px"},
			},
			" h2 .ic": {Color: "var(--link)"},
			" p":      {Margin: "2px 0 8px"},
			" ul":     {Margin: "0", Padding: "0", ListStyle: "none"},
			" li":     {FontSize: "15px", LineHeight: "24px", Padding: "1px 0"},
			" li a": {
				TextDecoration: "none",
				Hover:          &styles.Style{TextDecoration: "underline", TextUnderlineOffset: "3px"},
			},
		},
	}
)
