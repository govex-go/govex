package theme

import "github.com/govex-go/govex/pkg/styles"

// CommunityBand lists contributors at the end of the home page.
var (
	CommunityBand = between("28px", "center").Merge(styles.Style{
		Padding:   "48px 0 64px",
		BorderTop: "1px solid var(--rule)",
		Md:        &styles.Style{Padding: "64px 0 88px"},
	})

	ContribText = column("12px").Merge(styles.Style{
		Rules: map[string]*styles.Style{
			" > p": {Margin: "0 0 8px"},
		},
	})

	ContribList = styles.Style{
		Display:             "grid",
		GridTemplateColumns: "repeat(auto-fill, 56px)",
		Gap:                 "10px",
		Lg:                  &styles.Style{GridTemplateColumns: "repeat(8, 56px)", FlexShrink: "0"},
	}

	ContribAvatar = styles.Style{
		Display:  "block",
		Width:    "56px",
		Height:   "56px",
		Radius:   "10px",
		Overflow: "hidden",
		Bg:       "var(--soft)",
		Hover:    &styles.Style{Shadow: "0 0 0 3px var(--blue)"},
	}

	ContribAvatarImg = styles.Style{
		Display:   "block",
		Width:     "100%",
		Height:    "100%",
		ObjectFit: "cover",
	}

	ContribMore = styles.Style{
		Display:        "flex",
		AlignItems:     "center",
		JustifyContent: "center",
		Height:         "56px",
		Radius:         "10px",
		Bg:             "var(--pick)",
		Color:          "var(--link)",
		FontWeight:     "700",
		FontSize:       "16px",
		TextDecoration: "none",
		Extra:          map[string]string{"grid-column": "span 2"},
		Hover:          &styles.Style{TextDecoration: "underline"},
	}

	// The contribution dialog.
	GuideWindow = styles.Style{
		Width:     "calc(100% - 40px)",
		MaxWidth:  "560px",
		MaxHeight: "calc(100dvh - 40px)",
		OverflowY: "auto",
		Padding:   "0",
		Border:    "0",
		Color:     "inherit",
		Radius:    "14px",
		Bg:        "var(--bg)",
		Shadow:    "0 24px 60px rgba(11, 17, 32, 0.35)",
		Dark:      &styles.Style{Border: "1px solid var(--rule)"},
		Rules: map[string]*styles.Style{
			"::backdrop": {Bg: "rgba(11, 17, 32, 0.6)"},
			// The padding is inside, so a click on the dialog itself is a click outside.
			" > div": {
				Position: "relative",
				Padding:  "24px 20px",
				Md:       &styles.Style{Padding: "32px"},
			},
			" h2": {
				Margin:        "0 48px 0 0",
				Color:         "var(--ink)",
				FontFamily:    "var(--display)",
				FontWeight:    "900",
				FontSize:      "30px",
				LineHeight:    "34px",
				LetterSpacing: "-0.03em",
			},
			" ol": {Margin: "18px 0 24px", Padding: "0", ListStyle: "none"},
			" li": {
				Padding:   "12px 0",
				BorderTop: "1px solid var(--rule)",
			},
			" strong": {Display: "block", Color: "var(--ink)", FontSize: "17px", LineHeight: "24px"},
			" small":  {Color: "var(--mute)", FontSize: "16px", LineHeight: "24px"},
			" code":   {FontSize: "15px"},
		},
	}

	GuideClose = styles.Style{
		Position: "absolute",
		Top:      "18px",
		Right:    "14px",
		Display:  "grid",
		Width:    "44px",
		Height:   "44px",
		Padding:  "0",
		Border:   "0",
		Radius:   "8px",
		Bg:       "none",
		Color:    "var(--ink)",
		Extra:    map[string]string{"place-items": "center"},
		Hover:    &styles.Style{Bg: "var(--soft)"},
	}
)
