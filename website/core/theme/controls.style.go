package theme

import "github.com/govex-go/govex/pkg/styles"

// Shared action row and button styles.
var (
	Actions = styles.Style{
		Display:    "flex",
		FlexWrap:   "wrap",
		Gap:        "12px",
		PaddingTop: "6px",
	}

	Btn = styles.Style{
		Display:        "inline-flex",
		AlignItems:     "center",
		JustifyContent: "center",
		Gap:            "8px",
		MinHeight:      "50px",
		Padding:        "11px 22px",
		Border:         "1.5px solid var(--blue)",
		Radius:         "8px",
		Bg:             "var(--blue)",
		Color:          "#fff",
		FontWeight:     "700",
		FontSize:       "17px",
		LineHeight:     "24px",
		TextDecoration: "none",
		Transition:     "background-color 0.12s, border-color 0.12s",
		Hover:          &styles.Style{Bg: "var(--blue-hover)", BorderColor: "var(--blue-hover)"},
		Active:         &styles.Style{Bg: "var(--blue-press)", BorderColor: "var(--blue-press)"},
		Disabled: &styles.Style{
			Bg:          "var(--soft)",
			BorderColor: "var(--rule)",
			Color:       "var(--mute)",
			Cursor:      "not-allowed",
		},
		Rules: map[string]*styles.Style{
			"[data-gox-pending]": {Opacity: "0.7", Transition: "opacity 0.1s 0.15s"},
		},
	}

	BtnQuiet = Btn.Merge(styles.Style{
		Bg:          "none",
		BorderColor: "var(--control)",
		Color:       "var(--ink)",
		Hover:       &styles.Style{BorderColor: "var(--ink)", Bg: "var(--soft)"},
		Rules: map[string]*styles.Style{
			`[aria-pressed="true"]`: {
				Bg:          "var(--pick)",
				BorderColor: "var(--link)",
				Color:       "var(--link)",
			},
		},
	})

	BtnInk = Btn.Merge(styles.Style{
		BorderColor: "var(--navy)",
		Bg:          "var(--navy)",
		Hover:       &styles.Style{Bg: "#24304a", BorderColor: "#24304a"},
	})

	BtnInkLine = Btn.Merge(styles.Style{
		BorderColor: "var(--navy)",
		Bg:          "none",
		Color:       "var(--navy)",
		Hover:       &styles.Style{Bg: "rgba(11, 17, 32, 0.08)"},
	})

	Link = styles.Style{
		Padding:        "0",
		Border:         "0",
		Bg:             "none",
		Color:          "var(--link)",
		FontWeight:     "700",
		TextDecoration: "underline",
		Extra:          map[string]string{"text-underline-offset": "3px"},
	}

	Hint = styles.Style{
		Margin:     "0",
		Color:      "var(--mute)",
		FontSize:   "15px",
		LineHeight: "24px",
	}

	HintBad = Hint.Merge(styles.Style{
		Color:      "var(--bad)",
		FontWeight: "600",
	})

	Chips = styles.Style{
		Display:  "flex",
		Gap:      "8px",
		MaxWidth: "100%",
		Margin:   "0 -20px",
		Padding:  "4px 20px",
		Overflow: "auto",
		Extra:    map[string]string{"scrollbar-width": "none"},
		Md: &styles.Style{
			Margin:   "0",
			Padding:  "4px 0",
			FlexWrap: "wrap",
			Overflow: "visible",
		},
	}

	Chip = styles.Style{
		Display:    "flex",
		Gap:        "8px",
		FlexShrink: "0",
		Padding:    "7px 14px",
		Border:     "1px solid var(--control)",
		Radius:     "8px",
		Bg:         "var(--bg)",
		Color:      "var(--ink)",
		FontWeight: "600",
		FontSize:   "16px",
		LineHeight: "24px",
		Hover:      &styles.Style{BorderColor: "var(--ink)"},
		Rules: map[string]*styles.Style{
			" span":                      {FontWeight: "400", Color: "var(--mute)"},
			`[aria-pressed="true"]`:      {Bg: "var(--ink)", BorderColor: "var(--ink)", Color: "var(--bg)"},
			`[aria-pressed="true"] span`: {Color: "inherit"},
		},
	}

	// Controls scopes shared form, hint, code, and copy-button rules under the
	// layout shell (migrated from controls.css).
	// Note: `#gox-root[data-gox-state="reconnecting"] .stage button` and
	// `#gox-root[data-gox-state="static"] .stage button` target an ancestor
	// (#gox-root) outside the layout shell, which pkg/styles Rules cannot prefix.
	Controls = buildControlsStyle()
)

func buildControlsStyle() styles.Style {
	textInput := styles.Style{
		Width:      "100%",
		MinHeight:  "50px",
		Padding:    "11px 14px",
		Border:     "1px solid var(--control)",
		Radius:     "8px",
		Bg:         "var(--bg)",
		Color:      "var(--ink)",
		FontSize:   "16px",
		LineHeight: "26px",
		Appearance: "none",
	}
	textarea := textInput.Merge(styles.Style{
		Display: "block",
		Resize:  "vertical",
	})
	monoInput := styles.Style{
		FontSize:   "15px",
		LineHeight: "24px",
	}
	focusInput := styles.Style{
		Outline:       "2px solid var(--blue)",
		OutlineOffset: "-1px",
		BorderColor:   "var(--blue)",
	}
	invalidInput := styles.Style{
		Outline:       "2px solid var(--bad)",
		OutlineOffset: "-1px",
		BorderColor:   "var(--bad)",
	}
	codeScrollPre := styles.Style{
		MaxHeight: "min(600px, 70vh)",
		Overflow:  "auto",
		Extra: map[string]string{
			"scrollbar-width": "thin",
			"scrollbar-color": "#4a5875 transparent",
		},
	}
	darkCodeBox := styles.Style{
		Shadow: "inset 0 0 0 1px var(--code-rule)",
	}
	rangeThumb := styles.Style{
		Border: "3px solid var(--bg)",
		Radius: "6px",
		Bg:     "var(--blue)",
		Shadow: "0 0 0 2px var(--blue)",
	}

	return styles.Style{
		Rules: map[string]*styles.Style{
			" .link": &Link,
			" .more": {
				Display:        "inline-flex",
				AlignItems:     "center",
				Gap:            "7px",
				Color:          "var(--link)",
				FontWeight:     "700",
				FontSize:       "16px",
				LineHeight:     "24px",
				TextDecoration: "none",
				Hover: &styles.Style{
					TextDecoration:      "underline",
					TextUnderlineOffset: "4px",
				},
				Rules: map[string]*styles.Style{
					" .ic-pencil":         {Width: "17px", Height: "17px"},
					" .ic-message-circle": {Width: "17px", Height: "17px"},
				},
			},
			" .hint":     &Hint,
			" .hint.bad": &HintBad,
			" .hint.good": {
				Display:    "flex",
				AlignItems: "center",
				Gap:        "6px",
				Color:      "var(--link)",
				FontWeight: "600",
				Rules: map[string]*styles.Style{
					"::before": {
						Content: `""`,
						Width:   "18px",
						Height:  "18px",
						Bg:      "currentColor",
						Extra: map[string]string{
							"-webkit-mask": "url(/icons/line/check.svg) center / contain no-repeat",
							"mask":         "url(/icons/line/check.svg) center / contain no-repeat",
						},
					},
				},
			},
			" .path": {
				Color:        "var(--ink)",
				FontSize:     "0.94em",
				OverflowWrap: "anywhere",
			},
			` input[type="text"]`:            &textInput,
			` input[type="search"]`:          &textInput,
			" textarea":                      &textarea,
			" textarea.mono":                 &monoInput,
			" input.mono":                    &monoInput,
			" input::placeholder":            {Color: "var(--mute)", Opacity: "1"},
			" input:focus":                   &focusInput,
			" textarea:focus":                &focusInput,
			` input[aria-invalid="true"]`:    &invalidInput,
			` textarea[aria-invalid="true"]`: &invalidInput,
			` input[type="search"]::-webkit-search-cancel-button`: {
				Appearance: "none",
				Width:      "18px",
				Height:     "18px",
				Bg:         "var(--mute)",
				Cursor:     "pointer",
				Extra: map[string]string{
					"-webkit-mask": "url(/icons/line/x.svg) center / contain no-repeat",
					"mask":         "url(/icons/line/x.svg) center / contain no-repeat",
				},
			},
			" .field": {
				Display:  "grid",
				Gap:      "6px",
				Flex:     "1",
				MinWidth: "0",
				Rules: map[string]*styles.Style{
					" > span": {
						Color:      "var(--ink)",
						FontWeight: "600",
						FontSize:   "15px",
						LineHeight: "22px",
					},
				},
			},
			" .search": {
				Position: "relative",
				Display:  "block",
				Rules: map[string]*styles.Style{
					" .ic": {
						Position:      "absolute",
						Left:          "14px",
						Top:           "15px",
						Color:         "var(--mute)",
						PointerEvents: "none",
					},
					// The type selector outranks the shared text input padding.
					` input[type="search"]`: {PaddingLeft: "44px"},
				},
			},
			" .slider": {
				Display:             "grid",
				GridTemplateColumns: "1fr auto",
				Gap:                 "8px",
				Color:               "var(--ink)",
				FontSize:            "16px",
				LineHeight:          "24px",
				FontWeight:          "500",
				Rules: map[string]*styles.Style{
					" b": {
						FontWeight:         "700",
						FontVariantNumeric: "tabular-nums",
					},
					" input": {
						GridColumn: "1 / -1",
						Width:      "100%",
						Height:     "24px",
						Margin:     "0",
						Bg:         "none",
						Appearance: "none",
						Cursor:     "pointer",
						Extra:      map[string]string{"--fill": "50%"},
						FocusVisible: &styles.Style{
							OutlineOffset: "5px",
						},
						Rules: map[string]*styles.Style{
							"::-webkit-slider-runnable-track": {
								Height: "6px",
								Radius: "3px",
								Bg:     "linear-gradient(90deg, var(--blue) var(--fill), var(--rule) var(--fill))",
							},
							"::-moz-range-track": {
								Height: "6px",
								Radius: "3px",
								Bg:     "var(--rule)",
							},
							"::-moz-range-progress": {
								Height: "6px",
								Radius: "3px",
								Bg:     "var(--blue)",
							},
							"::-webkit-slider-thumb": func() *styles.Style {
								s := rangeThumb.Merge(styles.Style{
									Appearance: "none",
									Width:      "22px",
									Height:     "22px",
									MarginTop:  "-8px",
								})
								return &s
							}(),
							"::-moz-range-thumb": func() *styles.Style {
								s := rangeThumb.Merge(styles.Style{
									Width:  "16px",
									Height: "16px",
								})
								return &s
							}(),
						},
					},
				},
			},
			" pre": {
				Margin:     "0",
				OverflowX:  "auto",
				WhiteSpace: "pre",
				Color:      "#dce4f2",
				FontSize:   "15px",
				LineHeight: "24px",
				Extra:      map[string]string{"tab-size": "4"},
				FocusVisible: &styles.Style{
					OutlineOffset: "-3px",
					Extra:         map[string]string{"outline-color": "var(--sun)"},
				},
			},
			" .source pre": &codeScrollPre,
			" .code pre":   &codeScrollPre,
			" .t-key":      {Color: "#7fb2ff"},
			" .t-str":      {Color: "#a9e5b5"},
			" .t-num":      {Color: "#7fe0f5"},
			" .t-com":      {Color: "#8c9ab5"},
			" .t-tag":      {Color: "#ffd98a"},
			" .copy": {
				Display:    "inline-flex",
				AlignItems: "center",
				Gap:        "6px",
				Padding:    "8px 14px",
				Border:     "0",
				Bg:         "none",
				Color:      "#b7c2d6",
				Extra:      map[string]string{"font": "600 15px/22px var(--text)"},
				Hover:      &styles.Style{Color: "#fff"},
				FocusVisible: &styles.Style{
					Extra: map[string]string{"outline-color": "var(--sun)"},
				},
				Rules: map[string]*styles.Style{
					" .ic": {Width: "18px", Height: "18px"},
					".icon": {
						Padding: "9px",
						Radius:  "8px",
						Rules: map[string]*styles.Style{
							" .ic": {Width: "20px", Height: "20px"},
						},
					},
					".copied .ic": {
						Extra: map[string]string{
							"-webkit-mask-image": "url(/icons/line/check.svg)",
							"mask-image":         "url(/icons/line/check.svg)",
						},
					},
				},
			},
			" .source button:focus-visible": {
				Extra: map[string]string{"outline-color": "var(--sun)"},
			},
			" .source": {Dark: &darkCodeBox},
			" .code":   {Dark: &darkCodeBox},
		},
	}
}

// ShellControls pre-merges Shell and Controls so Main renders without per-request cloning.
var ShellControls = Shell.Merge(Controls)
