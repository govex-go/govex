package theme

import "github.com/govex-go/govex/pkg/styles"

// Extensions page styles.
var (
	ExtSearch = styles.Style{
		Display:       "flex",
		FlexDirection: "column",
		Gap:           "12px",
		Width:         "100%",
		Margin:        "8px 0 0",
		Lg:            &styles.Style{FlexDirection: "row", AlignItems: "center"},
	}

	ExtPublishBtn = Btn.Merge(styles.Style{AlignSelf: "flex-start", FlexShrink: "0", Lg: &styles.Style{AlignSelf: "center"}})

	ExtGrid = Wrap.Merge(styles.Style{
		Display:             "grid",
		GridTemplateColumns: "minmax(0, 1fr)",
		Gap:                 "20px",
		Md:                  &styles.Style{GridTemplateColumns: "repeat(2, minmax(0, 1fr))", Gap: "24px"},
	})

	ExtCard = styles.Style{
		Display:       "flex",
		FlexDirection: "column",
		MinWidth:      "0",
		Overflow:      "hidden",
		Border:        "1px solid var(--rule)",
		Radius:        "14px",
		Bg:            "var(--card)",
	}

	ExtArt = styles.Style{
		Display:  "grid",
		Height:   "200px",
		Padding:  "20px",
		Overflow: "hidden",
		Bg:       "var(--cyan)",
		Color:    "var(--navy)",
		Extra:    map[string]string{"place-items": "center"},
		Lg:       &styles.Style{Height: "240px"},
	}
	ExtArtIcons      = ExtArt.Merge(styles.Style{Bg: "var(--sun)"})
	ExtArtComponents = ExtArt.Merge(styles.Style{Bg: "var(--cobalt)"})

	ExtIcons = styles.Style{
		Display:             "grid",
		GridTemplateColumns: "repeat(6, 26px)",
		Gap:                 "30px 14px",
		Lg:                  &styles.Style{GridTemplateColumns: "repeat(6, 32px)", Gap: "36px 32px"},
		Rules: map[string]*styles.Style{
			" .ic": {Width: "100%", Height: "auto", AspectRatio: "1"},
		},
	}

	// ExtParts is a small picture of a component library: a dialog, a toast and
	// a chart. The colours are fixed because the ground behind it is.
	ExtParts = styles.Style{
		Display:             "grid",
		GridTemplateColumns: "minmax(0, 1fr)",
		Gap:                 "16px",
		Width:               "100%",
		MaxWidth:            "250px",
		FontSize:            "15px",
		LineHeight:          "22px",
		Color:               "#2b3446",
		Lg: &styles.Style{
			GridTemplateColumns: "minmax(0, 1fr) minmax(0, 1fr)",
			MaxWidth:            "540px",
		},
		Rules: map[string]*styles.Style{
			" > div": {Radius: "10px", Bg: white},
			" .dialog": {
				Display:       "flex",
				FlexDirection: "column",
				Gap:           "10px",
				Padding:       "16px 18px",
			},
			" .dialog b": {Color: ink, FontSize: "17px", LineHeight: "24px"},
			" .dialog > span": {
				Display: "flex",
				Gap:     "8px",
			},
			" .dialog i": {
				Padding:    "5px 13px",
				Border:     "1px solid #8a94a6",
				Radius:     "7px",
				Color:      ink,
				FontStyle:  "normal",
				FontWeight: "700",
			},
			" .dialog i.danger": {Bg: "#c42b0e", BorderColor: "#c42b0e", Color: white},
			" .side": {
				Display:       "none",
				FlexDirection: "column",
				Gap:           "10px",
				Bg:            "none",
				Lg:            &styles.Style{Display: "flex"},
			},
			" .toast": {
				Display:    "flex",
				AlignItems: "center",
				Gap:        "10px",
				Padding:    "9px 14px",
				Radius:     "10px",
				Bg:         ink,
				Color:      white,
				FontWeight: "600",
			},
			" .toast .ic": {Width: "18px", Height: "18px", Color: "#5fd9a0"},
			" .bars": {
				Display:    "flex",
				AlignItems: "flex-end",
				Gap:        "6px",
				FlexGrow:   "1",
				Height:     "84px",
				Padding:    "12px 14px",
				Radius:     "10px",
				Bg:         white,
			},
			" .bars i": {
				Flex:   "1",
				Radius: "3px",
				Bg:     "var(--cyan)",
				Extra:  map[string]string{"height": "var(--h)"},
			},
			" .bars i.top": {Bg: "var(--cobalt)"},
		},
	}

	ExtBody = styles.Style{
		Display:       "flex",
		FlexDirection: "column",
		Gap:           "8px",
		FlexGrow:      "1",
		Padding:       "20px",
		Md:            &styles.Style{Padding: "24px"},
		Rules: map[string]*styles.Style{
			" h2": {
				Margin:        "0",
				FontFamily:    "var(--display)",
				FontWeight:    "900",
				FontSize:      "28px",
				LineHeight:    "32px",
				LetterSpacing: "-0.03em",
			},
			" h2 a": {
				Color:          "var(--ink)",
				TextDecoration: "none",
				Hover: &styles.Style{
					TextDecoration:      "underline",
					TextUnderlineOffset: "4px",
				},
			},
			" p": {Margin: "0", FontSize: "16px", LineHeight: "25px"},
		},
	}

	ExtFoot = styles.Style{
		Display:        "flex",
		FlexWrap:       "wrap",
		AlignItems:     "center",
		JustifyContent: "space-between",
		Gap:            "8px 16px",
		Margin:         "auto 0 0",
		Padding:        "10px 0 0",
		Rules: map[string]*styles.Style{
			" > span": {
				Padding: "4px 4px 4px 14px",
				Radius:  "9px",
				Bg:      "var(--code)",
				Color:   white,
				Dark:    &styles.Style{Shadow: "inset 0 0 0 1px var(--code-rule)"},
			},
			" > span code":        {FontWeight: "500"},
			" > span .copy":       {Color: "#8fb8ff"},
			" > span .copy:hover": {Color: white},
			" > a": {
				Color:      "var(--mute)",
				FontSize:   "15px",
				LineHeight: "24px",
				Hover:      &styles.Style{Color: "var(--ink)"},
			},
		},
	}

	ExtEmpty = styles.Style{
		Padding: "28px 0",
		Extra:   map[string]string{"grid-column": "1 / -1"},
		Rules: map[string]*styles.Style{
			" h2": {
				Margin:     "0 0 4px",
				Color:      "var(--ink)",
				FontFamily: "var(--display)",
				FontWeight: "800",
				FontSize:   "26px",
				LineHeight: "32px",
			},
			" p": {Margin: "0"},
		},
	}

	ExtPublish = styles.Style{
		Margin: "56px 0 0",
		Bg:     "var(--soft)",
		Md:     &styles.Style{Margin: "72px 0 0"},
	}
	ExtPublishRow  = wrap("44px", "56px", "72px").Merge(between("24px", "flex-start"))
	ExtPublishText = column("10px").Merge(styles.Style{
		Lg: &styles.Style{Width: "36%", MaxWidth: "420px", FlexShrink: "0"},
	})
	ExtSteps = styles.Style{
		Width: "100%",
		Lg:    &styles.Style{Width: "58%"},
		Rules: map[string]*styles.Style{
			" > a": {
				Display:             "grid",
				GridTemplateColumns: "minmax(0, 1fr) 20px",
				AlignItems:          "center",
				Gap:                 "0 16px",
				Padding:             "12px 0",
				BorderBottom:        "1px solid var(--rule)",
				Color:               "var(--body)",
				FontSize:            "16px",
				LineHeight:          "25px",
				TextDecoration:      "none",
				Md:                  &styles.Style{GridTemplateColumns: "190px minmax(0, 1fr) 20px"},
			},
			" > a b": {Color: "var(--ink)", FontSize: "17px"},
			" > a .ic": {
				Color: "var(--link)",
				Extra: map[string]string{"grid-area": "1 / 2 / span 2"},
				Md:    &styles.Style{Extra: map[string]string{"grid-area": "1 / 3"}},
			},
			" > a:hover b": {TextDecoration: "underline", TextUnderlineOffset: "4px"},
		},
	}
)

// ExtArtFor returns the ground for an extension's picture.
func ExtArtFor(kind string) styles.Style {
	switch kind {
	case "icons":
		return ExtArtIcons
	case "components":
		return ExtArtComponents
	}
	return ExtArt
}
