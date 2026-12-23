package theme

import "github.com/govex-go/govex/pkg/styles"

// CommunityBand and contributor/CTA cards on the home page.
var (
	CommunityBand = styles.Style{
		Display:             "grid",
		Gap:                 "20px",
		Margin:              "32px 0 0",
		GridTemplateColumns: "minmax(0, 1fr)",
		Lg: &styles.Style{
			GridTemplateColumns: "minmax(0, 1.35fr) minmax(0, 1fr)",
			Gap:                 "24px",
		},
	}

	ContribCard = styles.Style{
		Radius:         "16px",
		Padding:        "24px 28px",
		Display:        "flex",
		FlexDirection:  "column",
		JustifyContent: "space-between",
		Gap:            "18px",
		Bg:             "var(--card)",
		Border:         "1px solid var(--rule)",
		Shadow:         "0 10px 30px rgba(11, 17, 32, .05)",
	}

	ContribTitle = styles.Style{
		Margin:        "0",
		Color:         "var(--ink)",
		FontFamily:    "var(--display)",
		FontWeight:    "800",
		FontSize:      "22px",
		LineHeight:    "28px",
		LetterSpacing: "-.02em",
	}

	ContribSubtitle = styles.Style{
		Margin:     "4px 0 0",
		Color:      "var(--mute)",
		FontSize:   "15px",
		LineHeight: "22px",
	}

	ContribList = styles.Style{
		Display:    "flex",
		FlexWrap:   "wrap",
		AlignItems: "center",
		Gap:        "8px",
	}

	ContribAvatar = styles.Style{
		Display:        "inline-flex",
		AlignItems:     "center",
		JustifyContent: "center",
		Width:          "42px",
		Height:         "42px",
		Radius:         "999px",
		Border:         "2px solid var(--bg)",
		Shadow:         "0 2px 8px rgba(11, 17, 32, .12)",
		Overflow:       "hidden",
		Transition:     "transform .14s ease, border-color .14s ease",
		Hover: &styles.Style{
			Transform: "translateY(-2px)",
			Border:    "2px solid var(--blue)",
		},
	}

	ContribAvatarImg = styles.Style{
		Display:   "block",
		Width:     "100%",
		Height:    "100%",
		ObjectFit: "cover",
	}

	ContribMore = ContribAvatar.Merge(styles.Style{
		Bg:             "var(--pick)",
		Color:          "var(--link)",
		FontFamily:     "var(--display)",
		FontWeight:     "800",
		FontSize:       "20px",
		LineHeight:     "1",
		TextDecoration: "none",
	})

	ContribCTA = styles.Style{
		Radius:         "16px",
		Padding:        "24px 28px",
		Display:        "flex",
		FlexDirection:  "column",
		JustifyContent: "space-between",
		Gap:            "18px",
		Bg:             "linear-gradient(135deg, #0057ff 0%, #0095ff 100%)",
		Color:          white,
		Shadow:         "0 12px 32px rgba(0, 87, 255, .22)",
	}

	ContribCTATitle = ContribTitle.Merge(styles.Style{Color: white})

	ContribCTAText = styles.Style{
		Margin:     "0",
		Color:      "rgba(255, 255, 255, .9)",
		FontSize:   "15px",
		LineHeight: "22px",
	}

	ContribCTABtn = styles.Style{
		Width:  "fit-content",
		Bg:     white,
		Border: "1.5px solid #ffffff",
		Color:  "#0047d1",
		Hover:  &styles.Style{Bg: "#eef4ff", Border: "1.5px solid #eef4ff"},
	}

	ContribCTAButton = Btn.Merge(ContribCTABtn)

	// macOS-style translucent contribution overlay.
	MacOverlay = styles.Style{
		Position:       "fixed",
		Inset:          "0",
		ZIndex:         "200",
		Display:        "flex",
		AlignItems:     "center",
		JustifyContent: "center",
		Padding:        "20px",
	}

	MacBackdrop = styles.Style{
		Position:       "absolute",
		Inset:          "0",
		Width:          "100%",
		Height:         "100%",
		Padding:        "0",
		Border:         "0",
		Bg:             "rgba(10, 15, 28, .42)",
		BackdropFilter: "blur(14px) saturate(140%)",
	}

	MacWindow = styles.Style{
		Position:       "relative",
		ZIndex:         "1",
		Width:          "100%",
		MaxWidth:       "560px",
		Radius:         "18px",
		Overflow:       "hidden",
		Bg:             "rgba(255, 255, 255, .82)",
		Border:         "1px solid rgba(255, 255, 255, .65)",
		Color:          "var(--ink)",
		Shadow:         "0 24px 64px rgba(10, 15, 28, .28), 0 2px 8px rgba(10, 15, 28, .08)",
		BackdropFilter: "blur(24px) saturate(180%)",
		Dark: &styles.Style{
			Bg:     "rgba(15, 23, 42, .80)",
			Border: "1px solid rgba(255, 255, 255, .14)",
			Shadow: "0 28px 72px rgba(0, 0, 0, .55)",
		},
	}

	MacTitleBar = styles.Style{
		Display:        "flex",
		AlignItems:     "center",
		JustifyContent: "space-between",
		Padding:        "14px 18px",
		Extra:          map[string]string{"border-bottom": "1px solid rgba(15, 23, 42, .08)"},
		Dark:           &styles.Style{Extra: map[string]string{"border-bottom": "1px solid rgba(255, 255, 255, .10)"}},
		Rules: map[string]*styles.Style{
			" span": {FontSize: "13px", FontWeight: "600", Color: "var(--mute)"},
		},
	}

	MacLights = styles.Style{
		Display:    "flex",
		AlignItems: "center",
		Gap:        "8px",
	}

	macDot = styles.Style{
		Display: "inline-block",
		Width:   "12px",
		Height:  "12px",
		Padding: "0",
		Border:  "0",
		Radius:  "999px",
	}

	MacDotClose  = macDot.Merge(styles.Style{Bg: "#ff5f57", Cursor: "pointer"})
	MacDotAmber  = macDot.Merge(styles.Style{Bg: "#febc2e"})
	MacDotGreen  = macDot.Merge(styles.Style{Bg: "#28c840"})
	MacCloseText = styles.Style{
		Padding:    "4px 10px",
		Border:     "0",
		Radius:     "8px",
		Bg:         "rgba(15, 23, 42, .06)",
		Color:      "var(--mute)",
		FontSize:   "13px",
		FontWeight: "600",
		Cursor:     "pointer",
		Hover:      &styles.Style{Color: "var(--ink)", Bg: "rgba(15, 23, 42, .12)"},
		Dark:       &styles.Style{Bg: "rgba(255, 255, 255, .08)", Hover: &styles.Style{Bg: "rgba(255, 255, 255, .15)"}},
	}

	MacBody = styles.Style{
		Display: "grid",
		Gap:     "16px",
		Padding: "22px 24px 24px",
		Rules: map[string]*styles.Style{
			" h3":  {Margin: "0", FontFamily: "var(--display)", FontWeight: "800", FontSize: "22px", LineHeight: "28px", LetterSpacing: "-0.02em"},
			" > p": {Margin: "0", FontSize: "15px", LineHeight: "22px", Color: "var(--mute)"},
		},
	}

	MacSteps = styles.Style{
		Display:   "grid",
		Gap:       "10px",
		Margin:    "0",
		Padding:   "0",
		ListStyle: "none",
		Rules: map[string]*styles.Style{
			" li": {
				Display:    "grid",
				GridCols:   "28px minmax(0, 1fr)",
				Gap:        "12px",
				AlignItems: "start",
				Padding:    "12px 14px",
				Radius:     "12px",
				Bg:         "rgba(255, 255, 255, .58)",
				Border:     "1px solid rgba(15, 23, 42, .07)",
			},
			" b": {
				Display:        "grid",
				Width:          "28px",
				Height:         "28px",
				Radius:         "999px",
				Bg:             "var(--blue)",
				Color:          white,
				FontSize:       "13px",
				FontWeight:     "700",
				AlignItems:     "center",
				JustifyContent: "center",
			},
			" strong": {Display: "block", FontSize: "15px", LineHeight: "20px", Color: "var(--ink)"},
			" small":  {Display: "block", MarginTop: "2px", FontSize: "14px", LineHeight: "20px", Color: "var(--mute)"},
			" code":   {FontSize: "13px", Padding: "1px 5px", Radius: "5px", Bg: "rgba(15, 23, 42, .06)"},
		},
		Dark: &styles.Style{
			Rules: map[string]*styles.Style{
				" li":   {Bg: "rgba(30, 41, 59, .62)", Border: "1px solid rgba(255, 255, 255, .08)"},
				" code": {Bg: "rgba(255, 255, 255, .10)"},
			},
		},
	}

	MacActions = styles.Style{
		Display:  "flex",
		FlexWrap: "wrap",
		Gap:      "10px",
		Margin:   "4px 0 0",
	}
)
