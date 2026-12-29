package theme

import "github.com/govex-go/govex/pkg/styles"

// Home page hero, demo panel, chores table, and command list styles.
var (
	Hero = styles.Style{
		Position: "relative",
		Bg:       "#e7efff",
		Color:    "var(--ink)",
		Overflow: "hidden",
		Dark:     &styles.Style{Bg: "#0f1a33"},
		Lg: &styles.Style{
			Bg:   "url(/art/hero-bands.svg) right top / auto 100% no-repeat #e7efff",
			Dark: &styles.Style{Bg: "url(/art/hero-bands-dark.svg) right top / auto 100% no-repeat #0f1a33"},
		},
	}

	HeroRow  = Wrap.Merge(between("8px", "flex-end"))
	HeroText = column("22px").Merge(styles.Style{
		Padding: "36px 0 44px",
		Md:      &styles.Style{Padding: "52px 0 104px"},
		Lg:      &styles.Style{Padding: "72px 0 128px", Gap: "24px"},
	})
	HeroTitle = heading("clamp(48px, 5.9vw, 84px)", "1").Merge(styles.Style{MaxWidth: "650px"})
	HeroLead  = Lead.Merge(styles.Style{MaxWidth: "560px"})

	HeroAccent = styles.Style{Color: "var(--blue)", Dark: &styles.Style{Color: "var(--link)"}}

	HeroQuiet = styles.Style{Bg: "var(--bg)", BorderColor: "var(--ink)"}

	Mascot = styles.Style{
		Display: "none",
		Height:  "auto",
		Lg: &styles.Style{
			Display:    "block",
			Width:      "min(590px, 42vw)",
			FlexShrink: "0",
			AlignSelf:  "center",
			Margin:     "0 0 52px",
		},
	}

	// The demo panel overlaps the bottom of the hero band.
	DemoBand = styles.Style{
		MarginTop: "-20px",
		Position:  "relative",
		ZIndex:    "2",
		Md:        &styles.Style{MarginTop: "-56px"},
	}
	DemoCols = styles.Style{
		Display:             "grid",
		GridTemplateColumns: "minmax(0, 1fr)",
		Lg:                  &styles.Style{GridTemplateColumns: "412px minmax(0, 1fr)"},
		Border:              "none",
	}
	DemoApp = styles.Style{
		Padding: "24px 20px",
		Md:      &styles.Style{Padding: "32px 36px"},
	}

	Panel = styles.Style{
		Overflow: "hidden",
		Border:   "1.5px solid var(--navy)",
		Radius:   "14px",
		Bg:       "var(--bg)",
		Dark:     &styles.Style{BorderColor: "var(--rule)"},
		Rules: map[string]*styles.Style{
			" wire-log": {
				Display:   "block",
				MinHeight: "41px",
				BorderTop: "1px solid var(--rule)",
				Bg:        "var(--soft)",
			},
			` wire-log[rows="2"]`: {MinHeight: "82px"},
		},
	}

	PanelCode = styles.Style{
		Padding: "20px",
		Bg:      "var(--code)",
		Md:      &styles.Style{Padding: "32px 36px"},
		Rules: map[string]*styles.Style{
			" p": {
				Display:    "flex",
				AlignItems: "center",
				Gap:        "8px",
				Margin:     "0 0 16px",
				Color:      "#b7c2d6",
				FontWeight: "500",
				FontSize:   "15px",
				LineHeight: "22px",
			},
			" .ic": {Width: "18px", Height: "18px", Color: "#8c9ab5"},
			" pre": {
				FontSize:   "11px",
				LineHeight: "19px",
				Md:         &styles.Style{FontSize: "16px", LineHeight: "26px"},
			},
		},
	}

	Chores = styles.Style{
		Width:          "100%",
		MarginTop:      "24px",
		BorderCollapse: "collapse",
		TextAlign:      "left",
		Border:         "0",
		Lg: &styles.Style{
			MarginTop:    "36px",
			BorderBottom: "1px solid var(--rule)",
		},
		Rules: map[string]*styles.Style{
			" thead": {
				Position: "absolute",
				Width:    "1px",
				Height:   "1px",
				Overflow: "hidden",
				ClipPath: "inset(50%)",
				Lg: &styles.Style{
					Position: "static",
					Width:    "auto",
					Height:   "auto",
					Overflow: "visible",
					ClipPath: "none",
				},
			},
			" thead th": {
				Padding:    "0 48px 12px 0",
				Color:      "var(--mute)",
				FontWeight: "600",
				FontSize:   "15px",
				LineHeight: "22px",
			},
			" tbody tr": {
				BorderTop:           "1px solid var(--rule)",
				Display:             "grid",
				GridTemplateColumns: "40px 1fr",
				Gap:                 "4px 20px",
				Padding:             "18px 0",
				Lg: &styles.Style{
					Display: "table-row",
					Padding: "0",
				},
			},
			" td": {
				Display: "none",
				Lg: &styles.Style{
					Display: "table-cell",
					Padding: "24px 48px 24px 0",
					Color:   "var(--mute)",
				},
			},
			" td:last-child": {
				Display:    "block",
				Padding:    "0",
				FontSize:   "16px",
				LineHeight: "25px",
				FontWeight: "400",
				Color:      "var(--mute)",
				Lg: &styles.Style{
					Display:    "table-cell",
					Padding:    "24px 0 24px 0",
					Color:      "var(--ink)",
					FontWeight: "500",
					FontSize:   "inherit",
					LineHeight: "inherit",
				},
			},
			" tbody th": {
				Display:       "contents",
				Color:         "var(--ink)",
				FontFamily:    "var(--display)",
				FontWeight:    "800",
				FontSize:      "21px",
				LineHeight:    "26px",
				LetterSpacing: "-0.02em",
				Lg: &styles.Style{
					Display:    "table-cell",
					Width:      "33%",
					Padding:    "24px 24px 24px 0",
					FontSize:   "23px",
					LineHeight: "30px",
				},
			},
			" tbody th .px": {
				GridRow:       "1 / 3",
				Margin:        "0",
				VerticalAlign: "middle",
				Extra:         map[string]string{"--s": "40px"},
				Lg: &styles.Style{
					GridRow:     "auto",
					MarginRight: "28px",
					Extra:       map[string]string{"--s": "48px"},
				},
			},
			" tbody th span": {
				Display:       "inline-block",
				MaxWidth:      "none",
				VerticalAlign: "middle",
				Lg:            &styles.Style{MaxWidth: "calc(100% - 84px)"},
			},
		},
	}

	Section = wrap("64px", "88px", "112px")
	// SectionNext follows another Section, which already leaves the space above.
	SectionNext = Wrap.Merge(styles.Style{
		Padding: "0 20px 64px",
		Md:      &styles.Style{Padding: "0 40px 88px"},
		Xl:      &styles.Style{Padding: "0 80px 112px"},
	})
	Band      = styles.Style{Bg: cobalt, Color: white}
	BandRow   = wrap("56px", "72px", "96px").Merge(between("28px", "center"))
	BandText  = column("22px").Merge(styles.Style{MaxWidth: "570px"})
	BandTitle = SectionTitle.Merge(styles.Style{Color: white})
	BandLead  = styles.Style{
		Margin:   "0",
		MaxWidth: "420px",
		Color:    "#e3ecff",
		Md:       &styles.Style{FontSize: "19px", LineHeight: "30px"},
		Rules: map[string]*styles.Style{
			" + .more": {Color: white},
		},
	}
	BandWall = styles.Style{Lg: &styles.Style{Width: "52%", MaxWidth: "660px", FlexShrink: "0"}}

	TitleRow = between("12px", "flex-end").Merge(styles.Style{
		Margin: "0 0 28px",
		Lg:     &styles.Style{Margin: "0 0 40px"},
	})
	Picks = styles.Style{
		Display:             "grid",
		Gap:                 "32px 24px",
		GridTemplateColumns: "minmax(0, 1fr)",
		Md:                  &styles.Style{GridTemplateColumns: "repeat(2, minmax(0, 1fr))"},
		Lg:                  &styles.Style{GridTemplateColumns: "2fr 1fr 1fr"},
		Rules: map[string]*styles.Style{
			" .card-board":       {Display: "none", Lg: &styles.Style{Display: "block"}},
			" .card-board + .px": {Lg: &styles.Style{Display: "none"}},
		},
	}

	StartRow  = wrap("0", "0", "0").Merge(between("28px", "center"))
	StartText = column("16px").Merge(styles.Style{MaxWidth: "440px"})
	Commands  = styles.Style{
		Margin:    "0",
		Padding:   "0",
		ListStyle: "none",
		Overflow:  "hidden",
		Radius:    "14px",
		Bg:        "var(--code)",
		Lg:        &styles.Style{Width: "61%", MaxWidth: "780px"},
		Dark:      &styles.Style{Shadow: "inset 0 0 0 1px var(--code-rule)"},
		Rules: map[string]*styles.Style{
			" li": {
				Display:    "flex",
				AlignItems: "center",
				Gap:        "16px",
				Padding:    "18px",
				Md:         &styles.Style{Gap: "28px", Padding: "24px 24px 24px 32px"},
			},
			" li + li": {BorderTop: "1px solid #253047"},
			" .px": {
				Extra: map[string]string{"--s": "40px"},
				Md:    &styles.Style{Extra: map[string]string{"--s": "48px"}},
			},
			" span": {
				Display:  "grid",
				Flex:     "1",
				Gap:      "2px",
				MinWidth: "0",
			},
			" code": {
				Color:      "#fff",
				FontWeight: "500",
				FontSize:   "17px",
				LineHeight: "28px",
				Md:         &styles.Style{FontSize: "22px", LineHeight: "32px"},
			},
			" small": {
				Color:      "#b7c2d6",
				FontSize:   "16px",
				LineHeight: "25px",
			},
			" .copy": {Color: "#8fb8ff"},
		},
	}
	StartGap     = styles.Style{Height: "48px", Md: &styles.Style{Height: "72px"}}
	HeroQuietBtn = BtnQuiet.Merge(HeroQuiet)

	BenchTable = styles.Style{
		OverflowX: "auto",
		Rules: map[string]*styles.Style{
			" table": {
				Width:          "100%",
				MinWidth:       "560px",
				FontSize:       "15px",
				WhiteSpace:     "nowrap",
				Lg:             &styles.Style{FontSize: "17px"},
				BorderCollapse: "collapse",
				TextAlign:      "right",
			},
			" th:first-child": {TextAlign: "left"},
			" thead th": {
				Padding:    "0 12px 10px",
				Color:      "var(--mute)",
				FontWeight: "600",
				FontSize:   "15px",
				LineHeight: "22px",
				Lg:         &styles.Style{Padding: "0 20px 10px"},
			},
			" tbody :is(th, td)": {Padding: "8px 12px", Lg: &styles.Style{Padding: "10px 20px"}},
			" tbody th": {
				Color:      "var(--ink)",
				FontWeight: "500",
			},
			" tbody tr":              {BorderBottom: "1px solid var(--rule)"},
			` [data-ours="true"]`:    {Bg: "var(--pick)"},
			` [data-ours="true"] th`: {FontWeight: "700"},
			` [data-ours="true"] td`: {
				Color:         "var(--link)",
				FontFamily:    "var(--display)",
				FontWeight:    "800",
				FontSize:      "18px",
				LetterSpacing: "-0.02em",
				Lg:            &styles.Style{FontSize: "24px", LineHeight: "36px"},
			},
		},
	}

	BenchFoot = styles.Style{
		Display:       "flex",
		FlexDirection: "column",
		Gap:           "16px",
		Margin:        "20px 0 0",
		Lg:            &styles.Style{FlexDirection: "row", AlignItems: "flex-start", JustifyContent: "space-between"},
		Rules: map[string]*styles.Style{
			" p":     {Margin: "0", MaxWidth: "760px", FontSize: "16px", LineHeight: "25px", Color: "var(--mute)"},
			" p + p": {MarginTop: "8px"},
		},
	}

	BenchCmd = styles.Style{
		Display:    "inline-flex",
		AlignItems: "center",
		AlignSelf:  "flex-start",
		FlexShrink: "0",
		Gap:        "12px",
		Padding:    "6px 8px 6px 16px",
		Radius:     "10px",
		Bg:         "var(--code)",
		Color:      "#fff",
		Dark:       &styles.Style{Shadow: "inset 0 0 0 1px var(--code-rule)"},
		Rules: map[string]*styles.Style{
			" code":  {FontSize: "15px"},
			" .copy": {Color: "#8fb8ff"},
		},
	}
)
