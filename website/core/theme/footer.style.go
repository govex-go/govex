package theme

import "github.com/govex-go/govex/pkg/styles"

// Footer styles migrated from site.css using typed Rules and TextDecoration.
var (
	Footer = styles.Style{
		Bg:    "var(--footer)",
		Color: "#b7c2d6",
		Rules: map[string]*styles.Style{
			" p":              {Margin: "0"},
			" small":          {Color: "#8c9ab5"},
			" h2":             {Margin: "0 0 8px", Color: "#8c9ab5", FontFamily: "var(--text)", FontWeight: "600", FontSize: "15px", LineHeight: "24px"},
			" nav a":          {Display: "flex", AlignItems: "center", Gap: "8px", Padding: "5px 0", Color: "#dce4f2", FontSize: "16px", LineHeight: "24px", TextDecoration: "none"},
			" nav a:hover":    {Color: white, TextDecoration: "underline", Extra: map[string]string{"text-underline-offset": "4px"}},
			" nav .ic":        {Width: "18px", Height: "18px", Color: "#8fb8ff"},
			" :focus-visible": {Extra: map[string]string{"outline-color": "var(--sun)"}},
		},
	}

	FooterName = styles.Style{
		Color:         white,
		FontFamily:    "var(--display)",
		FontWeight:    "900",
		FontSize:      "28px",
		LineHeight:    "32px",
		LetterSpacing: "-.02em",
	}
)
