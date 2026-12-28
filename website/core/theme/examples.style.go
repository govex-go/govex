package theme

import "github.com/govex-go/govex/pkg/styles"

// Example and Compare page component styles (migrated from examples.css).
var (
	Crumb = styles.Style{
		Display:    "flex",
		AlignItems: "center",
		Gap:        "6px",
		Color:      "var(--mute)",
		FontSize:   "16px",
		LineHeight: "24px",
		Rules: map[string]*styles.Style{
			" a":       {FontWeight: "600", TextDecoration: "none"},
			" a:hover": {TextDecoration: "underline", Extra: map[string]string{"text-underline-offset": "4px"}},
			" .ic":     {Width: "17px", Height: "17px"},
		},
	}

	Neighbours = styles.Style{
		Display: "none",
		Md:      &styles.Style{Display: "flex", FlexWrap: "wrap", Gap: "4px 32px"},
		Rules: map[string]*styles.Style{
			" .more": {FontWeight: "600"},
		},
	}

	Detail = styles.Style{
		Margin:     "8px 0 0",
		MaxWidth:   "760px",
		FontSize:   "18px",
		LineHeight: "28px",
		Md:         &styles.Style{FontSize: "20px", LineHeight: "31px"},
	}

	Stage = styles.Style{
		Padding: "20px",
		Border:  "1px solid var(--rule)",
		Radius:  "14px",
		Bg:      "var(--card)",
		Md:      &styles.Style{Padding: "36px"},
		Rules: map[string]*styles.Style{
			":has(.wall)": {Padding: "12px"},
		},
	}

	SourceBox = styles.Style{
		Overflow: "hidden",
		MinWidth: "0",
		Radius:   "14px",
		Bg:       "var(--code)",
		Rules: map[string]*styles.Style{
			" pre": {
				Padding:    "18px 20px",
				FontSize:   "13px",
				LineHeight: "21px",
				Md:         &styles.Style{FontSize: "15px", LineHeight: "24px"},
			},
			" .copy span": {
				Position: "absolute",
				Width:    "1px",
				Height:   "1px",
				Overflow: "hidden",
				Extra:    map[string]string{"clip-path": "inset(50%)"},
				Md: &styles.Style{
					Position: "static",
					Width:    "auto",
					Height:   "auto",
					Overflow: "visible",
					Extra:    map[string]string{"clip-path": "none"},
				},
			},
		},
	}

	SourceBar = styles.Style{
		Display:        "flex",
		JustifyContent: "space-between",
		Extra:          map[string]string{"border-bottom": "1px solid #253047"},
	}

	SourceFiles = styles.Style{
		Display:  "flex",
		MinWidth: "0",
		Overflow: "auto",
		Extra:    map[string]string{"scrollbar-width": "none"},
		Rules: map[string]*styles.Style{
			" button":                      {Display: "flex", AlignItems: "center", Gap: "7px", FlexShrink: "0", Padding: "13px 14px 11px", Border: "0", Extra: map[string]string{"border-bottom": "2px solid transparent"}, Bg: "none", Color: "#b7c2d6", FontSize: "15px", LineHeight: "22px"},
			" button .ic":                  {Width: "17px", Height: "17px"},
			" button:hover":                {Color: white},
			` button[aria-pressed="true"]`: {Extra: map[string]string{"border-color": "var(--sun)"}, Color: white, FontWeight: "600"},
			" button:only-child":           {Cursor: "default"},
		},
	}

	WireBox = styles.Style{
		Overflow: "hidden",
		Border:   "1px solid var(--rule)",
		Radius:   "14px",
		Rules: map[string]*styles.Style{
			" h2": {
				Display:        "flex",
				AlignItems:     "center",
				JustifyContent: "space-between",
				Gap:            "12px",
				Margin:         "0",
				Padding:        "14px 20px",
				Extra:          map[string]string{"border-bottom": "1px solid var(--rule)"},
				Bg:             "var(--soft)",
				Color:          "var(--ink)",
				FontFamily:     "var(--display)",
				FontWeight:     "800",
				FontSize:       "19px",
				LineHeight:     "26px",
				LetterSpacing:  "-0.02em",
			},
			" h2 span": {
				Color:         "var(--mute)",
				FontFamily:    "var(--text)",
				FontWeight:    "400",
				FontSize:      "15px",
				LineHeight:    "24px",
				LetterSpacing: "0",
			},
			" .wire-note": {
				Display: "none",
				Sm:      &styles.Style{Display: "inline"},
			},
			" wire-log":           {Display: "block", MinHeight: "41px"},
			` wire-log[rows="4"]`: {MinHeight: "164px"},
		},
	}

	BehindLink = styles.Style{
		Display:        "flex",
		AlignItems:     "center",
		Gap:            "18px",
		Color:          "var(--ink)",
		FontFamily:     "var(--display)",
		FontWeight:     "800",
		FontSize:       "22px",
		LineHeight:     "28px",
		LetterSpacing:  "-0.02em",
		TextDecoration: "none",
		Rules: map[string]*styles.Style{
			":hover span": {TextDecoration: "underline", Extra: map[string]string{"text-underline-offset": "4px"}},
			" small":      {TextDecoration: "none"},
		},
	}
)
