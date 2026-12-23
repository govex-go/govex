package theme

import "github.com/govex-go/govex/pkg/styles"

// Connection banner and static-mode notice styles (migrated from connection.css).
var (
	OfflineBanner = styles.Style{
		Position:   "fixed",
		Left:       "20px",
		Right:      "20px",
		Bottom:     "20px",
		ZIndex:     "40",
		Display:    "none",
		Gap:        "14px",
		MaxWidth:   "520px",
		Margin:     "0 auto",
		Padding:    "14px 20px",
		Radius:     "10px",
		Bg:         "var(--navy)",
		Color:      "#c9d4e8",
		FontSize:   "16px",
		LineHeight: "25px",
		Shadow:     "0 12px 32px rgba(11, 17, 32, 0.28)",
		Dark:       &styles.Style{Bg: "#1a2540"},
		Rules: map[string]*styles.Style{
			" .ic":    {Margin: "3px 0 0", Color: "var(--sun)"},
			" p":      {Margin: "0"},
			" strong": {Display: "block", Color: white},
		},
	}

	StaticNote = styles.Style{
		Display:    "none",
		Margin:     "16px 0 0",
		Padding:    "14px 20px",
		Radius:     "10px",
		Bg:         "var(--pick)",
		FontSize:   "16px",
		LineHeight: "25px",
	}
)
