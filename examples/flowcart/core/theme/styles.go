package theme

import "github.com/newoxanamerym/GoVex/pkg/styles"

const (
	sun    = "#ffd23f"
	cobalt = "#0057ff"
	navy   = "#0b1120"
	white  = "#ffffff"

	display = "'Red Hat Display', 'Segoe UI', system-ui, sans-serif"
	text    = "'Red Hat Text', 'Segoe UI', system-ui, sans-serif"
)

// Colours that change with the theme are custom properties, set once on Shell.
var light = map[string]string{"--bg": "#ffffff", "--ink": navy, "--body": "#2b3446", "--mute": "#51596b",
	"--line": "#dde2ea", "--control": "#8a94a6", "--soft": "#f4f6fa", "--link": "#0047d1", "--bad": "#c42b0e"}

var dark = map[string]string{"--bg": navy, "--ink": "#f1f5fb", "--body": "#cdd6e4", "--mute": "#a9b4c8",
	"--line": "#253047", "--control": "#5d6c88", "--soft": "#131c30", "--link": "#8fb8ff", "--bad": "#ff8b72"}

// plain removes the underline from links that look like buttons.
var plain = map[string]string{"text-decoration": "none"}

// Page frame.
var (
	Shell = styles.Style{Display: "flex", FlexDirection: "column", MinHeight: "100vh", Bg: "var(--bg)", Color: "var(--body)",
		FontFamily: text, FontSize: "17px", LineHeight: "26px", Extra: light, Dark: &styles.Style{Extra: dark}}
	Header = styles.Style{Bg: sun, Color: navy}
	Bar    = styles.Style{Display: "flex", FlexWrap: "wrap", AlignItems: "center", JustifyContent: "space-between", Gap: "8px 24px",
		BoxSizing: "border-box", Width: "100%", MaxWidth: "1200px", Margin: "0 auto", Padding: "16px 20px", Md: &styles.Style{Padding: "16px 48px"}}
	Brand = styles.Style{Color: navy, FontFamily: display, FontSize: "24px", FontWeight: "900", LineHeight: "32px",
		LetterSpacing: "-.02em", Extra: plain}
	Nav     = styles.Style{Display: "flex", FlexWrap: "wrap", AlignItems: "center", Gap: "4px 24px"}
	NavLink = styles.Style{Padding: "6px 0", Color: navy, FontWeight: "500",
		Extra: map[string]string{"text-decoration": "none", "border-bottom": "3px solid transparent"},
		Hover: &styles.Style{Extra: map[string]string{"border-bottom-color": navy}}}
	ActiveNavLink = NavLink.Merge(styles.Style{FontWeight: "700", Extra: map[string]string{"border-bottom": "3px solid " + navy}})
	ThemeBtn      = styles.Style{Display: "grid", Width: "36px", Height: "36px", Padding: "8px", Border: "0", Radius: "8px", Bg: "transparent",
		Color: navy, Cursor: "pointer", Hover: &styles.Style{Bg: "rgba(11,17,32,.1)"}}
	Main = styles.Style{BoxSizing: "border-box", Width: "100%", MaxWidth: "1200px", FlexGrow: "1", Margin: "0 auto", Padding: "32px 20px 48px",
		Md: &styles.Style{Padding: "44px 48px 56px"}}
	CartBadge = styles.Style{Padding: "6px 14px", Radius: "8px", Bg: navy, Color: white, FontSize: "16px", FontWeight: "700", LineHeight: "24px", Extra: plain}
	Footer    = styles.Style{Bg: navy, Color: "#b7c2d6", FontSize: "15px"}
)

// Text.
var (
	Title = styles.Style{Margin: "0", Color: "var(--ink)", FontFamily: display, FontSize: "clamp(38px, 5vw, 56px)", FontWeight: "900",
		LineHeight: "1.05", LetterSpacing: "-.04em"}
	Name  = styles.Style{Color: "var(--ink)", FontFamily: display, FontSize: "20px", FontWeight: "800", LineHeight: "28px", LetterSpacing: "-.01em"}
	Muted = styles.Style{Margin: "0", Color: "var(--mute)", FontSize: "16px", LineHeight: "24px"}
)

// Layout.
var (
	Page     = styles.Style{Display: "flex", FlexDirection: "column", Gap: "28px"}
	Row      = styles.Style{Display: "flex", AlignItems: "center", JustifyContent: "space-between", Gap: "12px"}
	TitleRow = Row.Merge(styles.Style{FlexWrap: "wrap"})
	Actions  = styles.Style{Display: "flex", FlexWrap: "wrap", AlignItems: "center", Gap: "12px"}
	Tools    = styles.Style{Display: "flex", FlexWrap: "wrap", AlignItems: "center", Gap: "8px"}
	// ProductGrid fits as many columns as there is room for, with no breakpoints to write.
	ProductGrid = styles.AutoGrid("260px", "28px 24px")
)

// Controls.
var (
	Input = styles.Style{BoxSizing: "border-box", Width: "100%", MaxWidth: "260px", Height: "40px", Padding: "7px 14px", Border: "1px solid var(--control)",
		Radius: "8px", Bg: "var(--bg)", Color: "var(--ink)", FontFamily: text, FontSize: "16px"}
	Chip = styles.Style{Padding: "7px 14px", Border: "1px solid var(--control)", Radius: "8px", Bg: "var(--bg)", Color: "var(--ink)",
		FontFamily: text, FontSize: "16px", FontWeight: "600", LineHeight: "24px", Cursor: "pointer",
		Hover: &styles.Style{Extra: map[string]string{"border-color": "var(--ink)"}}}
	ActiveChip = Chip.Merge(styles.Style{Bg: "var(--ink)", Color: "var(--bg)", Border: "1px solid var(--ink)"})
	StepBtn    = styles.Style{Width: "36px", Height: "36px", Padding: "0", Border: "1px solid var(--control)", Radius: "8px", Bg: "var(--bg)",
		Color: "var(--ink)", FontSize: "18px", FontWeight: "700", Cursor: "pointer", Hover: &styles.Style{Bg: "var(--soft)"}}
	Qty = styles.Style{MinWidth: "24px", TextAlign: "center", Color: "var(--ink)", FontWeight: "700"}
)

// Products.
var (
	Product = styles.Style{Display: "flex", FlexDirection: "column", Gap: "6px"}
	Art     = styles.Style{Display: "grid", Height: "176px", Margin: "0 0 4px", Radius: "12px", Extra: map[string]string{"place-items": "center"}}
	ArtImg  = styles.Style{Display: "block", Width: "120px", Height: "120px", Extra: map[string]string{"image-rendering": "pixelated"}}

	CartCols = styles.Style{Display: "grid", AlignItems: "start", Gap: "32px", GridCols: "minmax(0, 1fr)",
		Lg: &styles.Style{GridCols: "minmax(0, 1fr) 320px", Gap: "48px"}}
	Line = styles.Style{Display: "flex", FlexWrap: "wrap", AlignItems: "center", Gap: "12px 20px", Padding: "14px 0",
		Extra: map[string]string{"border-top": "1px solid var(--line)"}}
	LineArt  = Art.Merge(styles.Style{Width: "84px", Height: "72px", Margin: "0", Radius: "10px"})
	LineImg  = ArtImg.Merge(styles.Style{Width: "48px", Height: "48px"})
	LineName = styles.Style{Flex: "1 1 160px"}
	LineCost = Name.Merge(styles.Style{MinWidth: "64px", TextAlign: "right"})
	Total    = styles.Style{Display: "flex", FlexDirection: "column", Gap: "16px", Padding: "24px", Radius: "14px", Bg: "var(--soft)"}
	Sum      = Title.Merge(styles.Style{FontSize: "48px"})
	Empty    = styles.Style{Display: "flex", FlexDirection: "column", AlignItems: "flex-start", Gap: "16px", Padding: "28px", Border: "1px solid var(--line)", Radius: "14px"}
)

// Tile gives a product's picture its background colour.
func Tile(base styles.Style, ground string) styles.Style {
	return base.Merge(styles.Style{Bg: ground})
}

// Buttons and links.
var (
	Btn = styles.Style{Display: "inline-flex", AlignItems: "center", JustifyContent: "center", BoxSizing: "border-box", MinHeight: "48px",
		Padding: "10px 20px", Border: "0", Radius: "8px", Bg: cobalt, Color: white, FontFamily: text, FontSize: "17px",
		FontWeight: "700", LineHeight: "24px", Cursor: "pointer", Extra: plain, Hover: &styles.Style{Bg: "#0047d1"}}
	QuietBtn = Btn.Merge(styles.Style{Bg: "transparent", Color: "var(--ink)", Border: "1.5px solid var(--control)",
		Hover: &styles.Style{Bg: "var(--soft)"}})
	TextBtn = styles.Style{Padding: "0", Border: "0", Bg: "transparent", Color: "var(--link)", FontFamily: text,
		FontSize: "16px", FontWeight: "700", LineHeight: "24px", Cursor: "pointer", Extra: plain,
		Hover: &styles.Style{Extra: map[string]string{"text-decoration": "underline", "text-underline-offset": "4px"}}}
)
