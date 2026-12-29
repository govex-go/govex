package theme

import "github.com/govex-go/govex/pkg/styles"

// Example card styles and ground/board variants.
var (
	Card = styles.Style{
		Display:        "flex",
		FlexDirection:  "column",
		MinWidth:       "0",
		Color:          "var(--mute)",
		TextDecoration: "none",
		Rules: map[string]*styles.Style{
			":hover .card-art .px": {Transform: "translateY(-6px)"},
			":hover .card-title": {
				TextDecoration:      "underline",
				TextUnderlineOffset: "4px",
			},
		},
	}

	cardArtBase = styles.Style{
		Display:          "grid",
		GridTemplateRows: "minmax(0, 1fr)",
		Height:           "200px",
		MarginBottom:     "14px",
		Radius:           "12px",
		Overflow:         "hidden",
		Extra:            map[string]string{"place-items": "center"},
		Lg:               &styles.Style{Height: "264px"},
		Rules: map[string]*styles.Style{
			" .px": {Transition: "transform 0.18s cubic-bezier(0.2, 0.8, 0.3, 1)"},
		},
	}

	cardGrounds = map[string]string{
		"cobalt": "var(--cobalt)",
		"sun":    "var(--sun)",
		"cyan":   "var(--cyan)",
		"ice":    "#dde8ff",
		"blush":  "#ffe3dc",
	}

	// Display stays out of this style: it renders inline, where it would beat the
	// grid rules that swap the icon for the board on wide screens.
	cardBoardBase = styles.Style{
		MaxWidth: "88%",
		Height:   "82%",
	}

	cardBoardAspects = map[string]string{
		"wall": "1000 / 600",
		"mine": "464 / 212",
	}

	CardTitle = styles.Style{
		Display:        "flex",
		AlignItems:     "center",
		JustifyContent: "space-between",
		Gap:            "12px",
		MinHeight:      "28px",
		Color:          "var(--ink)",
		FontFamily:     "var(--display)",
		FontWeight:     "800",
		FontSize:       "22px",
		LineHeight:     "28px",
		LetterSpacing:  "-0.02em",
		Rules: map[string]*styles.Style{
			" .ic": {Color: "var(--link)"},
		},
	}

	// Two lines are reserved so a font swap rewrapping a summary cannot grow the
	// card and push the row below it.
	CardText = styles.Style{
		MarginTop:  "2px",
		MinHeight:  "50px",
		FontSize:   "16px",
		LineHeight: "25px",
	}
)

// CardArt returns the card illustration container style for a named ground color.
func CardArt(ground string) styles.Style {
	if bg, ok := cardGrounds[ground]; ok {
		return cardArtBase.Merge(styles.Style{Bg: bg})
	}
	return cardArtBase
}

// CardBoard returns the card board image style for a named example icon.
func CardBoard(icon string) styles.Style {
	if ar, ok := cardBoardAspects[icon]; ok {
		return cardBoardBase.Merge(styles.Style{AspectRatio: ar})
	}
	return cardBoardBase
}
