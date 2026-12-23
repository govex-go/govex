package theme

import "github.com/govex-go/govex/pkg/styles"

// Compare page layout and typography styles.
var (
	Compare = Wrap.Merge(styles.Style{
		Display:       "grid",
		Gap:           "24px",
		PaddingBottom: "72px",
		Md:            &styles.Style{PaddingBottom: "80px"},
		Xl:            &styles.Style{PaddingBottom: "88px"},
	})

	ComparePair = styles.Style{
		Display: "grid",
		Gap:     "24px",
		Lg:      &styles.Style{GridTemplateColumns: "1fr 1fr"},
	}

	compareSideBase = styles.Style{
		Display:       "flex",
		FlexDirection: "column",
		Overflow:      "hidden",
		Border:        "1px solid var(--rule)",
		Radius:        "14px",
		Bg:            "var(--card)",
		Rules: map[string]*styles.Style{
			" h2": {
				Display:       "flex",
				AlignItems:    "center",
				Gap:           "10px",
				Margin:        "0",
				Padding:       "14px 20px",
				Color:         "var(--ink)",
				FontFamily:    "var(--display)",
				FontWeight:    "800",
				FontSize:      "19px",
				LineHeight:    "26px",
				LetterSpacing: "-0.02em",
			},
			" h2 code": {
				MarginLeft:    "auto",
				FontFamily:    "var(--mono)",
				FontWeight:    "400",
				FontSize:      "14px",
				LineHeight:    "24px",
				LetterSpacing: "0",
			},
			" h2 small": {
				MarginLeft:    "auto",
				FontFamily:    "var(--text)",
				FontWeight:    "400",
				FontSize:      "14px",
				LineHeight:    "24px",
				LetterSpacing: "0",
				Color:         "var(--body)",
			},
			" .dot": {
				Width:      "10px",
				Height:     "10px",
				Radius:     "2px",
				FlexShrink: "0",
			},
			" move-timer": {
				Display:   "block",
				MarginTop: "auto",
				BorderTop: "1px solid var(--rule)",
				Bg:        "var(--soft)",
			},
		},
	}

	CompareSideBrowser = compareSideBase.Merge(styles.Style{
		Rules: map[string]*styles.Style{
			" h2": {
				Bg:           "#fff6d6",
				BorderBottom: "1px solid #f0df9c",
				Dark:         &styles.Style{Bg: "#2a2410", BorderColor: "#4a3d12"},
			},
			" h2 code": {
				Color: "#5c4300",
				Dark:  &styles.Style{Color: "var(--sun)"},
			},
			" .dot": {Bg: "#e0a800"},
		},
	})

	CompareSideServer = compareSideBase.Merge(styles.Style{
		Rules: map[string]*styles.Style{
			" h2": {
				Bg:           "#eaf1ff",
				BorderBottom: "1px solid #c9daff",
				Dark:         &styles.Style{Bg: "#12203f", BorderColor: "#1f3566"},
			},
			" .dot": {Bg: "var(--cobalt)"},
		},
	})

	CompareSideBody = styles.Style{
		FlexGrow: "1",
		Padding:  "28px 32px",
		Rules: map[string]*styles.Style{
			" video": {
				Display: "block",
				Width:   "100%",
				Height:  "auto",
				Radius:  "8px",
				Bg:      "var(--soft)",
			},
		},
	}

	CompareRun = styles.Style{
		Display:    "grid",
		Gap:        "12px",
		AlignItems: "center",
		Lg:         &styles.Style{GridCols: "330px 1fr", Gap: "20px"},
		Rules: map[string]*styles.Style{
			" p":   {Margin: "0", FontSize: "16px", LineHeight: "24px"},
			" pre": {Margin: "0", Padding: "12px 16px", Overflow: "auto", Radius: "10px", Bg: "var(--code)", Color: "#dce4f2", FontSize: "15px", LineHeight: "24px"},
		},
	}

	CompareHead = styles.Style{
		Display:        "flex",
		FlexWrap:       "wrap",
		AlignItems:     "flex-end",
		JustifyContent: "space-between",
		Gap:            "16px",
		Padding:        "32px 0 0",
		Rules: map[string]*styles.Style{
			" h2": {Margin: "0 0 8px"},
			" p":  {Margin: "0", MaxWidth: "720px", FontSize: "18px", LineHeight: "28px"},
		},
	}

	CompareWhen = styles.Style{
		Color:      "var(--mute)",
		FontSize:   "15px",
		LineHeight: "22px",
		Lg:         &styles.Style{TextAlign: "right"},
	}

	CompareNotes = styles.Style{
		Display: "grid",
		Gap:     "24px",
		Padding: "8px 0 0",
		Lg:      &styles.Style{GridCols: "repeat(3, 1fr)", Gap: "40px"},
		Rules: map[string]*styles.Style{
			" h3": {Margin: "0 0 6px", Color: "var(--ink)", FontFamily: "var(--display)", FontWeight: "800", FontSize: "19px", LineHeight: "26px", LetterSpacing: "-.02em"},
			" p":  {Margin: "0", FontSize: "16px", LineHeight: "25px"},
		},
	}

	CompareTable = styles.Style{
		OverflowX: "auto",
		Rules: map[string]*styles.Style{
			" table": {
				Width:          "100%",
				MinWidth:       "880px",
				BorderCollapse: "collapse",
				BorderTop:      "2px solid var(--ink)",
			},
			" :is(th, td)": {
				Padding:       "14px 16px",
				BorderBottom:  "1px solid var(--rule)",
				TextAlign:     "left",
				VerticalAlign: "middle",
			},
			" thead th": {
				Color:         "var(--ink)",
				FontFamily:    "var(--display)",
				FontWeight:    "800",
				FontSize:      "18px",
				LineHeight:    "24px",
				VerticalAlign: "bottom",
			},
			" th small": {
				Display:    "block",
				Color:      "var(--mute)",
				FontFamily: "var(--text)",
				FontWeight: "400",
				FontSize:   "14px",
				LineHeight: "20px",
			},
			" tbody th": {
				Width:      "22%",
				Color:      "var(--ink)",
				FontWeight: "600",
			},
			" td": {
				Color:              "var(--ink)",
				FontFamily:         "var(--mono)",
				FontWeight:         "400",
				FontSize:           "18px",
				LineHeight:         "26px",
				FontVariantNumeric: "tabular-nums",
			},
			" td.text": {
				FontFamily: "var(--text)",
				FontWeight: "400",
				FontSize:   "16px",
				LineHeight: "24px",
			},
			" .mark":              {Bg: "color-mix(in srgb, var(--sun) 14%, transparent)"},
			" tr > :first-child":  {PaddingLeft: "0"},
			" td.mark:not(.text)": {FontWeight: "600"},
			" .sr": {
				Position: "absolute",
				Width:    "1px",
				Height:   "1px",
				Overflow: "hidden",
				ClipPath: "inset(50%)",
			},
		},
	}

	CompareLink = styles.Style{
		Margin:     "0",
		FontSize:   "17px",
		LineHeight: "26px",
		Rules: map[string]*styles.Style{
			" a": {
				Display:    "inline-flex",
				AlignItems: "center",
				Gap:        "6px",
				FontWeight: "600",
			},
		},
	}
)
