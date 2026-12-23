package theme

import "github.com/govex-go/govex/pkg/styles"

// Shared demo primitives and example app styles (migrated from demos.css).
var (
	DemoStack = styles.Style{
		Display:  "grid",
		GridCols: "minmax(0, 1fr)",
		Gap:      "16px",
	}

	DemoToolbar = styles.Style{
		Display:    "flex",
		FlexWrap:   "wrap",
		AlignItems: "center",
		Gap:        "8px",
		Rules: map[string]*styles.Style{
			" .ic": {Width: "18px", Height: "18px"},
		},
	}

	DemoBtnQuiet = BtnQuiet.Merge(styles.Style{
		MinHeight:  "40px",
		Padding:    "7px 14px",
		FontSize:   "15px",
		LineHeight: "22px",
	})

	DemoFieldRow = styles.Style{
		Display:    "flex",
		AlignItems: "flex-end",
		Gap:        "12px",
	}

	DemoRows = styles.Style{
		Margin:    "0",
		Padding:   "0",
		ListStyle: "none",
		Rules: map[string]*styles.Style{
			" li": {
				Display:    "flex",
				AlignItems: "center",
				Gap:        "12px",
				Padding:    "10px 0",
				BorderTop:  "1px solid var(--rule)",
				Color:      "var(--ink)",
				FontSize:   "16px",
				LineHeight: "24px",
			},
			" li > span": {
				Flex:         "1",
				MinWidth:     "0",
				OverflowWrap: "anywhere",
			},
			" .link": {
				Display: "grid",
				Width:   "32px",
				Height:  "32px",
				Radius:  "6px",
				Color:   "var(--mute)",
				Extra:   map[string]string{"place-items": "center"},
				Hover:   &styles.Style{Color: "var(--bad)"},
			},
			" .link .ic": {
				Width:  "18px",
				Height: "18px",
			},
		},
	}

	DemoRowsScroll = styles.Style{
		Margin:    "0",
		Padding:   "0",
		MaxHeight: "384px",
		OverflowY: "auto",
		ListStyle: "none",
		Rules: map[string]*styles.Style{
			" li": {
				Display:       "flex",
				FlexDirection: "column",
				AlignItems:    "flex-start",
				Gap:           "0",
				Padding:       "10px 0",
				BorderTop:     "1px solid var(--rule)",
				Color:         "var(--ink)",
				FontSize:      "16px",
				LineHeight:    "24px",
			},
			" code": {FontWeight: "600", FontSize: "15px"},
			" span": {Color: "var(--body)"},
		},
	}

	DemoTick = styles.Style{
		Display:    "grid",
		FlexShrink: "0",
		Width:      "24px",
		Height:     "24px",
		Padding:    "0",
		Border:     "1.5px solid var(--control)",
		Radius:     "6px",
		Bg:         "var(--bg)",
		Color:      "#fff",
		Extra:      map[string]string{"place-items": "center"},
		Rules: map[string]*styles.Style{
			" .ic": {
				Width:      "16px",
				Height:     "16px",
				Visibility: "hidden",
			},
			`[aria-pressed="true"]`: {
				BorderColor: "var(--blue)",
				Bg:          "var(--blue)",
			},
			`[aria-pressed="true"] .ic`: {
				Visibility: "visible",
			},
			`[aria-pressed="true"] + span`: {
				Color:          "var(--mute)",
				TextDecoration: "line-through",
			},
		},
	}

	DemoEmpty = styles.Style{
		Display:    "grid",
		Gap:        "2px",
		Padding:    "20px",
		Border:     "1px solid var(--rule)",
		Radius:     "10px",
		Color:      "var(--mute)",
		FontSize:   "16px",
		LineHeight: "25px",
		Extra:      map[string]string{"justify-items": "start"},
		Rules: map[string]*styles.Style{
			" strong": {
				Color:         "var(--ink)",
				FontFamily:    "var(--display)",
				FontWeight:    "800",
				FontSize:      "20px",
				LineHeight:    "28px",
				LetterSpacing: "-0.02em",
				OverflowWrap:  "anywhere",
			},
		},
	}

	// SplitBill
	DemoSplit = styles.Style{
		Display: "grid",
		Gap:     "20px",
	}

	DemoSplitInputs = styles.Style{
		Display: "grid",
		Gap:     "20px",
		Outline: "none",
	}

	DemoSplitInputsTwo = DemoSplitInputs.Merge(styles.Style{
		Sm: &styles.Style{GridCols: "1fr 1fr"},
	})

	DemoSplitEach = styles.Style{
		Display:    "flex",
		AlignItems: "baseline",
		Gap:        "12px",
		Color:      "var(--mute)",
		FontSize:   "20px",
		Rules: map[string]*styles.Style{
			" strong": {
				Color:              "var(--ink)",
				FontFamily:         "var(--display)",
				FontWeight:         "900",
				FontSize:           "clamp(64px, 8vw, 84px)",
				LineHeight:         "1.05",
				LetterSpacing:      "-0.04em",
				FontVariantNumeric: "tabular-nums",
			},
		},
	}

	// PixelWall
	DemoWall = styles.Style{
		Display:  "grid",
		GridCols: "minmax(0, 1fr)",
		Gap:      "18px",
		Padding:  "16px",
		Radius:   "8px",
		Bg:       "var(--cobalt)",
		Color:    "#fff",
		Md:       &styles.Style{Padding: "24px"},
		Rules: map[string]*styles.Style{
			" p": {
				Margin:     "0",
				Color:      "#dce8ff",
				FontSize:   "15px",
				LineHeight: "24px",
			},
			" :focus-visible": {
				OutlineColor: "#fff",
			},
			" .link": {
				Display:        "flex",
				AlignItems:     "center",
				Gap:            "6px",
				Color:          "#fff",
				FontSize:       "15px",
				LineHeight:     "24px",
				TextDecoration: "none",
				Hover: &styles.Style{
					TextDecoration:      "underline",
					TextUnderlineOffset: "4px",
				},
			},
			" .link .ic": {Width: "18px", Height: "18px"},
			" .ink-0":    {Bg: "#2b74ff"},
			" .ink-1":    {Bg: "#fff"},
			" .ink-2":    {Bg: "var(--navy)"},
			" .ink-3":    {Bg: "var(--cyan)"},
			" .ink-4":    {Bg: "var(--sun)"},
			" .ink-5":    {Bg: "var(--coral)"},
		},
	}

	DemoWallTools = styles.Style{
		Display:        "flex",
		AlignItems:     "center",
		JustifyContent: "space-between",
		Gap:            "12px",
	}

	DemoSwatches = styles.Style{
		Display: "flex",
		Gap:     "5px",
		Sm:      &styles.Style{Gap: "clamp(5px, 1.6vw, 8px)"},
	}

	DemoSwatch = styles.Style{
		Width:       "26px",
		AspectRatio: "1",
		Padding:     "0",
		Border:      "1px solid #8fb4ff",
		Radius:      "6px",
		Sm: &styles.Style{
			Width:  "clamp(28px, 8.4vw, 36px)",
			Radius: "8px",
		},
		Rules: map[string]*styles.Style{
			`[aria-pressed="true"]`: {
				Border: "3px solid #fff",
				Shadow: "inset 0 0 0 2px var(--navy)",
			},
		},
	}

	DemoWallGrid = styles.Style{
		Display:  "grid",
		GridCols: "repeat(20, 1fr)",
		Gap:      "clamp(1px, 0.3vw, 3px)",
		Extra:    map[string]string{"touch-action": "manipulation"},
		Rules: map[string]*styles.Style{
			" .pixel": {
				Position:    "relative",
				AspectRatio: "1",
				MinWidth:    "0",
				Padding:     "0",
				Border:      "0",
				Radius:      "1px",
				Hover: &styles.Style{
					Shadow: "0 0 0 2px #fff",
					ZIndex: "1",
				},
			},
			`:focus-visible .pixel[data-cursor="true"]`: {
				Outline:       "3px solid #fff",
				OutlineOffset: "-1px",
				ZIndex:        "2",
			},
		},
	}

	// UndoBoard
	DemoBoard = styles.Style{
		Display: "grid",
		Gap:     "12px",
		Sm: &styles.Style{
			GridCols:  "repeat(3, minmax(0, 1fr))",
			MinHeight: "250px",
		},
		Rules: map[string]*styles.Style{
			" section": {
				Display:  "grid",
				Gap:      "10px",
				MinWidth: "0",
				Padding:  "12px",
				Radius:   "10px",
				Bg:       "var(--soft)",
				Extra:    map[string]string{"align-content": "start"},
			},
			" h3": {
				Display:        "flex",
				JustifyContent: "space-between",
				Margin:         "0",
				Color:          "var(--ink)",
				FontWeight:     "700",
				FontSize:       "15px",
				LineHeight:     "22px",
			},
			" h3 span": {
				Color:      "var(--mute)",
				FontWeight: "400",
			},
			" article": {
				Display: "grid",
				Gap:     "6px",
				Padding: "12px 12px 8px",
				Border:  "1px solid var(--rule)",
				Radius:  "8px",
				Bg:      "var(--bg)",
			},
			" article p": {
				Margin:     "0",
				Color:      "var(--ink)",
				FontWeight: "600",
				FontSize:   "16px",
				LineHeight: "22px",
			},
			" article div": {
				Display:        "flex",
				JustifyContent: "space-between",
				Margin:         "0 -6px",
			},
			" article .link": {
				Display: "grid",
				Width:   "32px",
				Height:  "32px",
				Radius:  "6px",
				Extra:   map[string]string{"place-items": "center"},
				Hover:   &styles.Style{Bg: "var(--pick)"},
				Disabled: &styles.Style{
					Color:   "var(--control)",
					Opacity: "0.45",
					Bg:      "none",
					Cursor:  "not-allowed",
				},
			},
		},
	}

	// Minesweeper
	DemoMines = styles.Style{
		Display:  "grid",
		GridCols: "repeat(var(--cols, 12), minmax(0, 1fr))",
		Gap:      "2px",
		Sm:       &styles.Style{Gap: "4px"},
		Extra:    map[string]string{"touch-action": "manipulation"},
		Rules: map[string]*styles.Style{
			" .mine": {
				Display:     "grid",
				AspectRatio: "1",
				MinWidth:    "0",
				Padding:     "0",
				Border:      "0",
				Radius:      "4px",
				Bg:          "var(--blue)",
				Color:       "var(--ink)",
				FontWeight:  "700",
				FontSize:    "clamp(13px, 1.6vw, 17px)",
				LineHeight:  "1",
				Extra:       map[string]string{"place-items": "center"},
			},
			" .mine.closed:hover": {Bg: "var(--blue-hover)"},
			" .mine.flag:hover":   {Bg: "var(--blue-hover)"},
			" .mine.open":         {Bg: "var(--soft)", Cursor: "default"},
			" .near-1":            {Color: "var(--link)"},
			" .near-2":            {Color: "var(--good)"},
			" .near-3":            {Color: "var(--bad)"},
			" .near-4":            {Color: "var(--bad)"},
			" .near-5":            {Color: "var(--bad)"},
			" .mine.flag::before": {
				Content: `""`,
				Width:   "56%",
				Height:  "56%",
				Bg:      "var(--sun)",
				Extra: map[string]string{
					"-webkit-mask": "url(/icons/line/flag.svg) center / contain no-repeat",
					"mask":         "url(/icons/line/flag.svg) center / contain no-repeat",
				},
			},
			" .mine.bomb": {
				Bg: "var(--coral) url(/icons/mine.svg) center / 72% no-repeat",
			},
		},
	}

	// WorkerPool
	DemoPoolBtn = Btn.Merge(styles.Style{
		MinWidth:    "158px",
		MarginRight: "auto",
	})

	DemoPoolSize = styles.Style{
		Color:      "var(--mute)",
		FontSize:   "15px",
		LineHeight: "24px",
	}

	DemoPoolChip = Chip.Merge(styles.Style{
		Disabled: &styles.Style{Cursor: "not-allowed"},
		Rules: map[string]*styles.Style{
			`:disabled:not([aria-pressed="true"])`: {
				BorderColor: "var(--rule)",
				Color:       "var(--mute)",
			},
		},
	})

	DemoJobs = styles.Style{
		Display:  "grid",
		GridCols: "repeat(12, minmax(0, 1fr))",
		Gap:      "4px",
		Rules: map[string]*styles.Style{
			" .job":         {AspectRatio: "1", Radius: "4px", Bg: "var(--rule)"},
			" .job.running": {Bg: "var(--sun)"},
			" .job.done":    {Bg: "var(--blue)"},
		},
	}

	DemoRuns = styles.Style{
		Display:    "grid",
		Gap:        "6px",
		Margin:     "0",
		FontSize:   "15px",
		LineHeight: "24px",
		Rules: map[string]*styles.Style{
			" div": {
				Display:  "grid",
				GridCols: "78px minmax(0, 1fr)",
				Gap:      "12px",
			},
			" dd": {
				Display:      "flex",
				AlignItems:   "center",
				Gap:          "10px",
				Margin:       "0",
				PaddingRight: "48px",
			},
			" dd i": {
				FlexShrink: "0",
				MinWidth:   "4px",
				Height:     "14px",
				Radius:     "3px",
				Bg:         "var(--blue)",
			},
			" dd b": {
				FlexShrink:         "0",
				Color:              "var(--ink)",
				FontVariantNumeric: "tabular-nums",
			},
		},
	}

	// TinySheet
	DemoFormula = styles.Style{
		Display:    "flex",
		AlignItems: "center",
		Border:     "1px solid var(--control)",
		Radius:     "8px",
		Bg:         "var(--bg)",
		Color:      "var(--ink)",
		Rules: map[string]*styles.Style{
			":focus-within": {
				Outline:       "3px solid var(--blue)",
				OutlineOffset: "-1px",
			},
			" b": {
				FlexShrink:  "0",
				Width:       "46px",
				TextAlign:   "center",
				BorderRight: "1px solid var(--rule)",
			},
			" input": {
				Flex:       "1",
				MinWidth:   "0",
				Padding:    "11px 14px",
				Border:     "0",
				Bg:         "none",
				FontSize:   "16px",
				LineHeight: "24px",
				Outline:    "none",
			},
		},
	}

	DemoSheet = styles.Style{
		Display:  "grid",
		GridCols: "1.15fr repeat(3, minmax(0, 1fr))",
		Gap:      "1px",
		Overflow: "hidden",
		Border:   "1px solid var(--rule)",
		Radius:   "8px",
		Bg:       "var(--rule)",
		Rules: map[string]*styles.Style{
			" .cell": {
				Overflow:           "hidden",
				Height:             "42px",
				Padding:            "0 12px",
				Border:             "0",
				Bg:                 "var(--card)",
				Color:              "var(--ink)",
				FontSize:           "16px",
				TextAlign:          "right",
				TextOverflow:       "ellipsis",
				WhiteSpace:         "nowrap",
				FontVariantNumeric: "tabular-nums",
				Hover:              &styles.Style{Bg: "var(--pick)"},
				FocusVisible: &styles.Style{
					Radius:        "0",
					Outline:       "3px solid var(--blue)",
					OutlineOffset: "-3px",
				},
			},
			" .cell.col-A": {
				TextAlign:  "left",
				FontWeight: "600",
			},
			" .cell.row-1": {
				Bg:         "var(--soft)",
				FontWeight: "600",
			},
			" .cell.row-6": {
				FontWeight: "700",
			},
			` .cell[data-bad="true"]`: {
				Color:    "var(--bad)",
				FontSize: "14px",
			},
			` .cell[aria-pressed="true"]`: {
				Radius:        "0",
				Outline:       "3px solid var(--blue)",
				OutlineOffset: "-3px",
			},
		},
	}

	// Fractal
	DemoFractal = styles.Style{
		Position:    "relative",
		Overflow:    "hidden",
		AspectRatio: "512 / 320",
		Radius:      "8px",
		Bg:          "var(--navy)",
		Rules: map[string]*styles.Style{
			" img": {
				Display:     "block",
				Width:       "100%",
				Height:      "auto",
				AspectRatio: "512 / 320",
			},
		},
	}

	DemoFractalAreas = styles.Style{
		Position:         "absolute",
		Inset:            "0",
		Display:          "grid",
		GridTemplateRows: "repeat(5, 1fr)",
		GridCols:         "repeat(8, 1fr)",
		Rules: map[string]*styles.Style{
			" button": {
				Padding: "0",
				Border:  "0",
				Bg:      "none",
				Cursor:  "zoom-in",
				Hover: &styles.Style{
					Shadow:  "inset 0 0 0 2px #fff",
					Outline: "none",
				},
				FocusVisible: &styles.Style{
					Shadow:  "inset 0 0 0 2px #fff",
					Outline: "none",
				},
			},
		},
	}

	DemoFractalBar = styles.Style{
		Display:        "flex",
		FlexWrap:       "wrap",
		AlignItems:     "center",
		JustifyContent: "space-between",
		Gap:            "12px",
		Rules: map[string]*styles.Style{
			" b": {
				MarginRight: "8px",
				Color:       "var(--ink)",
			},
		},
	}

	// RegexLab
	DemoMatches = styles.Style{
		MinHeight:    "62px",
		Padding:      "12px 14px",
		Border:       "1px solid var(--control)",
		Radius:       "8px",
		Color:        "var(--body)",
		WhiteSpace:   "pre-wrap",
		OverflowWrap: "anywhere",
		Rules: map[string]*styles.Style{
			" mark": {
				Padding:    "0 3px",
				Radius:     "3px",
				Bg:         "var(--sun)",
				Color:      "var(--navy)",
				FontWeight: "600",
			},
		},
	}

	// AutoGrid
	DemoAutoGridStack = DemoStack.Merge(styles.Style{
		Rules: map[string]*styles.Style{
			" .tile": {
				Display:    "flex",
				AlignItems: "flex-end",
				Height:     "84px",
				Padding:    "10px 12px",
				Radius:     "8px",
				Color:      "var(--navy)",
				FontWeight: "700",
				FontSize:   "18px",
				LineHeight: "22px",
			},
			" .tile-0": {Bg: "var(--cobalt)", Color: "#fff"},
			" .tile-1": {Bg: "var(--cyan)"},
			" .tile-2": {Bg: "var(--sun)"},
			" .tile-3": {Bg: "var(--coral)"},
		},
	})

	// BrowserBridge
	DemoLead = styles.Style{
		Margin: "0",
	}

	DemoFacts = styles.Style{
		Margin: "0",
		Rules: map[string]*styles.Style{
			" div": {
				Padding:   "14px 0",
				BorderTop: "1px solid var(--rule)",
			},
			" dt": {
				Color:      "var(--mute)",
				FontSize:   "15px",
				LineHeight: "22px",
			},
			" dd": {
				Margin:     "2px 0 0",
				Color:      "var(--ink)",
				FontFamily: "var(--display)",
				FontWeight: "700",
				FontSize:   "22px",
				LineHeight: "30px",
			},
		},
	}
)
