package theme

import "github.com/govex-go/govex/pkg/styles"

// Home page hero, demo panel, chores table, and command list styles.
var (
	Hero = styles.Style{
		Position: "relative",
		Bg:       "url(/art/hero-bg.jpg) right center / cover no-repeat #eef6ff",
		Color:    "var(--ink)",
		Overflow: "hidden",
		Dark: &styles.Style{
			Bg: "url(/art/hero-bg-dark.jpg) right center / cover no-repeat #0b1120",
		},
	}

	HeroRow  = Wrap.Merge(between("8px", "flex-end"))
	HeroText = column("22px").Merge(styles.Style{
		Padding: "28px 0 36px",
		Lg:      &styles.Style{Padding: "64px 0 124px", Gap: "26px"},
	})
	HeroTitle = heading("clamp(50px, 6.4vw, 92px)", ".96").Merge(styles.Style{MaxWidth: "650px"})
	HeroLead  = Lead.Merge(styles.Style{MaxWidth: "560px"})

	HeroAccent = styles.Style{
		Color:    "var(--blue)",
		Position: "relative",
		Display:  "inline-block",
		Rules: map[string]*styles.Style{
			"::after": {
				Content:  `""`,
				Position: "absolute",
				Left:     "0",
				Right:    "0",
				Bottom:   "-6px",
				Height:   "5px",
				Radius:   "999px",
				Bg:       "linear-gradient(90deg, var(--blue) 0%, #00b4ff 100%)",
				Opacity:  "0.85",
			},
		},
	}

	HeroQuiet = styles.Style{
		Bg:          "rgba(255, 255, 255, 0.72)",
		BorderColor: "rgba(11, 17, 32, 0.22)",
		Dark: &styles.Style{
			Bg:          "rgba(15, 23, 41, 0.7)",
			BorderColor: "var(--control)",
		},
	}

	Mascot = styles.Style{
		Display: "none",
		Width:   "min(330px, 100%)",
		Height:  "auto",
		Margin:  "0 0 0 auto",
		Lg:      &styles.Style{Width: "min(590px, 44vw)", FlexShrink: "0", Margin: "0"},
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
		Border:   "1px solid var(--rule)",
		Radius:   "14px",
		Bg:       "var(--bg)",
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

	Section   = wrap("64px", "88px", "112px")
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

	BenchGrid = styles.Style{
		Display:  "grid",
		GridCols: "minmax(0, 1fr)",
		Gap:      "16px",
		Margin:   "28px 0 22px",
		Sm:       &styles.Style{GridCols: "repeat(2, minmax(0, 1fr))"},
		Lg:       &styles.Style{GridCols: "repeat(4, minmax(0, 1fr))"},
	}

	BenchCard = styles.Style{
		Display: "grid",
		Gap:     "6px",
		Padding: "20px",
		Radius:  "14px",
		Bg:      "var(--card)",
		Border:  "1px solid var(--rule)",
		Shadow:  "0 6px 20px rgba(10, 15, 28, .04)",
		Rules: map[string]*styles.Style{
			" strong": {
				FontFamily:    "var(--display)",
				FontWeight:    "900",
				FontSize:      "34px",
				LineHeight:    "38px",
				LetterSpacing: "-0.03em",
				Color:         "var(--blue)",
			},
			" b": {
				FontSize:   "15px",
				LineHeight: "22px",
				Color:      "var(--ink)",
			},
			" span": {
				FontSize:   "14px",
				LineHeight: "20px",
				Color:      "var(--mute)",
			},
		},
	}

	BenchFoot = styles.Style{
		Display:        "flex",
		FlexWrap:       "wrap",
		AlignItems:     "center",
		JustifyContent: "space-between",
		Gap:            "12px",
		Margin:         "18px 0 0",
		Rules: map[string]*styles.Style{
			" > p": {Margin: "0", FontSize: "15px", LineHeight: "22px", Color: "var(--mute)"},
		},
	}

	BenchCmd = styles.Style{
		Display:    "inline-flex",
		AlignItems: "center",
		Gap:        "12px",
		Padding:    "6px 8px 6px 14px",
		Radius:     "10px",
		Bg:         "var(--navy)",
		Color:      "#fff",
		Rules: map[string]*styles.Style{
			" code":  {FontSize: "14px"},
			" .copy": {Color: "#8fb8ff"},
		},
	}
)
