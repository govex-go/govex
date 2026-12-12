package theme

import goxstyles "github.com/newoxanamerym/GoVex/pkg/styles"

// The board uses the GoVex cyan -> royal blue palette with a light/dark shell.
var (
	Shell = goxstyles.Style{
		MinHeight:  "100vh",
		Margin:     "0",
		Padding:    "18px 0 48px",
		Bg:         "#eef4fb",
		Color:      "#0f172a",
		FontFamily: "system-ui, -apple-system, sans-serif",
		Extra: map[string]string{
			"box-sizing":       "border-box",
			"background-image": "radial-gradient(circle 320px at 8% 8%, rgba(0,212,255,.26) 0%, rgba(0,212,255,.10) 52%, transparent 76%), radial-gradient(circle 360px at 92% 72%, rgba(0,87,255,.18) 0%, rgba(0,87,255,.08) 52%, transparent 76%)",
		},
		Dark: &goxstyles.Style{
			Bg:    "#0b1120",
			Color: "#ecf4ff",
			Extra: map[string]string{
				"box-sizing":       "border-box",
				"background-image": "radial-gradient(circle 320px at 8% 8%, rgba(0,212,255,.18) 0%, rgba(0,212,255,.07) 52%, transparent 76%), radial-gradient(circle 360px at 92% 72%, rgba(0,87,255,.26) 0%, rgba(0,87,255,.10) 52%, transparent 76%)",
			},
		},
	}

	ShellInner = goxstyles.Style{
		Width:    "calc(100% - 32px)",
		MaxWidth: "1180px",
		Margin:   "0 auto",
		Extra:    map[string]string{"box-sizing": "border-box"},
	}

	Header = goxstyles.Style{
		Display:        "flex",
		FlexWrap:       "wrap",
		AlignItems:     "center",
		JustifyContent: "space-between",
		Gap:            "16px",
		Padding:        "18px 20px",
		Border:         "1px solid rgba(0,87,255,.12)",
		Radius:         "16px",
		Bg:             "rgba(255,255,255,.9)",
		Shadow:         "0 14px 34px rgba(11,17,32,.08)",
		Extra:          map[string]string{"backdrop-filter": "blur(16px)", "box-sizing": "border-box"},
		Dark:           &goxstyles.Style{Border: "1px solid rgba(56,189,248,.16)", Bg: "rgba(17,27,46,.92)"},
	}

	Eyebrow = goxstyles.Style{
		Margin:        "0 0 6px",
		Color:         "#0369a1",
		FontSize:      "11px",
		FontWeight:    "800",
		LetterSpacing: "1.4px",
		Extra:         map[string]string{"text-transform": "uppercase"},
		Dark:          &goxstyles.Style{Color: "#7dd3fc"},
	}

	Title = goxstyles.Style{
		Margin:     "0",
		FontSize:   "32px",
		FontWeight: "800",
		LineHeight: "1.1",
	}

	Subtitle = goxstyles.Style{
		Margin:     "8px 0 0",
		MaxWidth:   "560px",
		Color:      "#475569",
		FontSize:   "14px",
		LineHeight: "1.6",
		Dark:       &goxstyles.Style{Color: "#94a3b8"},
	}

	Toolbar = goxstyles.Style{
		Display:        "flex",
		FlexWrap:       "wrap",
		AlignItems:     "center",
		JustifyContent: "space-between",
		Gap:            "10px",
		Margin:         "18px 0",
	}

	AddForm = goxstyles.Style{
		Display:    "flex",
		FlexWrap:   "wrap",
		AlignItems: "center",
		Gap:        "10px",
		Flex:       "1 1 420px",
		Padding:    "12px",
		Border:     "1px solid rgba(0,87,255,.12)",
		Radius:     "14px",
		Bg:         "rgba(255,255,255,.78)",
		Extra:      map[string]string{"box-sizing": "border-box"},
		Dark:       &goxstyles.Style{Border: "1px solid rgba(56,189,248,.16)", Bg: "rgba(17,27,46,.82)"},
	}

	Input = goxstyles.Style{
		Padding:  "9px 12px",
		Radius:   "9px",
		Border:   "1px solid rgba(0,87,255,.24)",
		Bg:       "#ffffff",
		Color:    "#0f172a",
		FontSize: "14px",
		Extra:    map[string]string{"box-sizing": "border-box"},
		Dark:     &goxstyles.Style{Bg: "#0b1120", Color: "#ecf4ff", Border: "1px solid rgba(125,211,252,.26)"},
	}

	TitleInput = Input.Merge(goxstyles.Style{Flex: "1 1 240px", MinWidth: "180px"})
	NameInput  = Input.Merge(goxstyles.Style{Flex: "0 1 150px", MinWidth: "120px"})

	Btn = goxstyles.Style{
		Padding:    "9px 15px",
		Radius:     "9px",
		Border:     "0",
		Bg:         "#0057ff",
		Color:      "#ffffff",
		FontWeight: "700",
		Cursor:     "pointer",
		FontSize:   "14px",
		Hover:      &goxstyles.Style{Bg: "#0044cc"},
		Dark:       &goxstyles.Style{Bg: "#0284c7", Hover: &goxstyles.Style{Bg: "#0ea5e9"}},
	}

	GhostBtn = goxstyles.Style{
		Padding:    "8px 13px",
		Radius:     "9px",
		Border:     "1px solid rgba(0,87,255,.26)",
		Bg:         "transparent",
		Color:      "#0057ff",
		FontWeight: "700",
		Cursor:     "pointer",
		FontSize:   "13px",
		Hover:      &goxstyles.Style{Bg: "rgba(0,180,240,.08)"},
		Dark:       &goxstyles.Style{Border: "1px solid rgba(125,211,252,.28)", Color: "#7dd3fc", Hover: &goxstyles.Style{Bg: "rgba(56,189,248,.12)"}},
	}

	DangerBtn = GhostBtn.Merge(goxstyles.Style{
		Border: "1px solid rgba(220,38,38,.28)",
		Color:  "#b91c1c",
		Hover:  &goxstyles.Style{Bg: "rgba(220,38,38,.08)"},
		Dark:   &goxstyles.Style{Border: "1px solid rgba(248,113,113,.32)", Color: "#fca5a5", Hover: &goxstyles.Style{Bg: "rgba(248,113,113,.12)"}},
	})

	DisabledBtn = GhostBtn.Merge(goxstyles.Style{
		Opacity: "0.45",
		Cursor:  "not-allowed",
	})

	ActionsRow = goxstyles.Style{
		Display:    "flex",
		FlexWrap:   "wrap",
		AlignItems: "center",
		Gap:        "8px",
	}

	RevisionPill = goxstyles.Style{
		Padding:    "6px 11px",
		Radius:     "999px",
		Bg:         "rgba(0,180,240,.12)",
		Color:      "#0369a1",
		FontSize:   "12px",
		FontWeight: "800",
		Dark:       &goxstyles.Style{Bg: "rgba(0,212,255,.16)", Color: "#7dd3fc"},
	}

	BoardGrid = goxstyles.AutoGrid("290px", "16px")

	Column = goxstyles.Style{
		Display:       "flex",
		FlexDirection: "column",
		Gap:           "12px",
		Padding:       "16px",
		Border:        "1px solid rgba(0,87,255,.1)",
		Radius:        "16px",
		Bg:            "rgba(255,255,255,.72)",
		Shadow:        "0 10px 26px rgba(11,17,32,.05)",
		Extra:         map[string]string{"box-sizing": "border-box", "align-self": "start"},
		Dark:          &goxstyles.Style{Border: "1px solid rgba(56,189,248,.16)", Bg: "rgba(17,27,46,.82)"},
	}

	ColumnHead = goxstyles.Style{
		Display:        "flex",
		AlignItems:     "center",
		JustifyContent: "space-between",
		Gap:            "10px",
		Padding:        "0 2px 4px",
	}

	ColumnTitle = goxstyles.Style{
		Margin:     "0",
		FontSize:   "16px",
		FontWeight: "800",
	}

	CountPill = goxstyles.Style{
		MinWidth:   "26px",
		Padding:    "4px 8px",
		Radius:     "999px",
		Bg:         "rgba(0,87,255,.1)",
		Color:      "#0057ff",
		FontSize:   "12px",
		FontWeight: "800",
		TextAlign:  "center",
		Dark:       &goxstyles.Style{Bg: "rgba(125,211,252,.12)", Color: "#7dd3fc"},
	}

	TaskCard = goxstyles.Style{
		Display:       "flex",
		FlexDirection: "column",
		Gap:           "10px",
		Padding:       "14px",
		Border:        "1px solid rgba(0,180,240,.18)",
		Radius:        "12px",
		Bg:            "rgba(255,255,255,.94)",
		Shadow:        "0 8px 20px rgba(11,17,32,.05)",
		Transition:    "transform .18s, box-shadow .18s",
		Hover:         &goxstyles.Style{Transform: "translateY(-2px)", Shadow: "0 12px 26px rgba(11,17,32,.09)"},
		Dark:          &goxstyles.Style{Border: "1px solid rgba(56,189,248,.18)", Bg: "rgba(15,23,42,.92)"},
	}

	TaskTop = goxstyles.Style{
		Display:        "flex",
		AlignItems:     "flex-start",
		JustifyContent: "space-between",
		Gap:            "10px",
	}

	TaskTitle = goxstyles.Style{
		FontSize:   "14px",
		FontWeight: "700",
		LineHeight: "1.45",
	}

	Meta = goxstyles.Style{
		Margin:   "0",
		Color:    "#64748b",
		FontSize: "12px",
		Dark:     &goxstyles.Style{Color: "#94a3b8"},
	}

	Empty = goxstyles.Style{
		Margin:    "4px 2px",
		Padding:   "18px 12px",
		Border:    "1px dashed rgba(0,87,255,.18)",
		Radius:    "10px",
		Color:     "#64748b",
		FontSize:  "13px",
		TextAlign: "center",
		Dark:      &goxstyles.Style{Border: "1px dashed rgba(125,211,252,.22)", Color: "#94a3b8"},
	}

	Footer = goxstyles.Style{
		Display:        "flex",
		FlexWrap:       "wrap",
		AlignItems:     "center",
		JustifyContent: "space-between",
		Gap:            "10px",
		Margin:         "18px 0 0",
		Padding:        "12px 16px",
		Border:         "1px solid rgba(0,87,255,.1)",
		Radius:         "12px",
		Bg:             "rgba(255,255,255,.76)",
		Color:          "#475569",
		FontSize:       "13px",
		Extra:          map[string]string{"box-sizing": "border-box"},
		Dark:           &goxstyles.Style{Border: "1px solid rgba(56,189,248,.16)", Bg: "rgba(17,27,46,.82)", Color: "#94a3b8"},
	}

	LiveDot = goxstyles.Style{
		Display: "inline-block",
		Width:   "8px",
		Height:  "8px",
		Margin:  "0 6px 0 0",
		Radius:  "50%",
		Bg:      "#22c55e",
		Extra:   map[string]string{"box-shadow": "0 0 0 4px rgba(34,197,94,.14)"},
	}
)

// StatusBadge returns the colored pill for a task status.
func StatusBadge(status string) goxstyles.Style {
	base := goxstyles.Style{
		Padding:    "4px 9px",
		Radius:     "999px",
		FontSize:   "11px",
		FontWeight: "800",
		Extra:      map[string]string{"white-space": "nowrap"},
	}
	switch status {
	case "doing":
		return base.Merge(goxstyles.Style{Bg: "rgba(245,158,11,.14)", Color: "#b45309", Dark: &goxstyles.Style{Bg: "rgba(251,191,36,.16)", Color: "#fcd34d"}})
	case "done":
		return base.Merge(goxstyles.Style{Bg: "rgba(34,197,94,.14)", Color: "#15803d", Dark: &goxstyles.Style{Bg: "rgba(74,222,128,.16)", Color: "#86efac"}})
	default:
		return base.Merge(goxstyles.Style{Bg: "rgba(0,87,255,.12)", Color: "#0057ff", Dark: &goxstyles.Style{Bg: "rgba(125,211,252,.16)", Color: "#7dd3fc"}})
	}
}
