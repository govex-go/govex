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

	// RouteBar sits in the layout, so it stays while pages change above it.
	RouteBar   = styles.Style{Bg: navy, Color: white}
	Route      = styles.Style{FontFamily: "ui-monospace, Consolas, monospace", FontSize: "15px"}
	RoutePath  = styles.Style{Color: sun}
	RouteCount = styles.Style{Display: "flex", AlignItems: "center", Gap: "14px", Color: "#b7c2d6", FontSize: "15px"}
	RouteBtn   = styles.Style{Padding: "0", Border: "0", Bg: "transparent", Color: "#8fb8ff", FontFamily: text, FontWeight: "700", Cursor: "pointer"}
)

// Text.
var (
	Title = styles.Style{Margin: "0", Color: "var(--ink)", FontFamily: display, FontSize: "clamp(38px, 5vw, 56px)", FontWeight: "900",
		LineHeight: "1.05", LetterSpacing: "-.04em"}
	SmallTitle = styles.Style{Margin: "0", Color: "var(--ink)", FontFamily: display, FontSize: "24px", FontWeight: "800",
		LineHeight: "30px", LetterSpacing: "-.02em"}
	Lead  = styles.Style{Margin: "0", MaxWidth: "620px", FontSize: "20px", LineHeight: "30px"}
	Muted = styles.Style{Margin: "0", Color: "var(--mute)", FontSize: "16px", LineHeight: "24px"}
)

// Layout.
var (
	Page     = styles.Style{Display: "flex", FlexDirection: "column", Gap: "28px"}
	TitleRow = styles.Style{Display: "flex", FlexWrap: "wrap", AlignItems: "center", JustifyContent: "space-between", Gap: "16px"}
	Actions  = styles.Style{Display: "flex", FlexWrap: "wrap", AlignItems: "center", Gap: "12px"}
	// Cards fits as many columns as there is room for, with no breakpoints to write.
	Cards = styles.AutoGrid("260px", "24px")
	Split = styles.Style{Display: "grid", AlignItems: "center", Gap: "28px", GridCols: "minmax(0, 1fr)",
		Lg: &styles.Style{GridCols: "minmax(0, 1fr) minmax(0, 1fr)", Gap: "48px"}}
)

// Projects and lists.
var (
	Card  = styles.Style{Display: "flex", FlexDirection: "column", Gap: "12px", Color: "var(--body)", Extra: plain}
	Cover = styles.Style{Display: "block", Width: "100%", Height: "auto", Radius: "12px"}
	List  = styles.Style{Display: "flex", FlexDirection: "column", Extra: map[string]string{"border-top": "1px solid var(--line)"}}
	Row   = styles.Style{Display: "flex", AlignItems: "center", Padding: "14px 0", Color: "var(--ink)", FontWeight: "600",
		Extra: map[string]string{"text-decoration": "none", "border-bottom": "1px solid var(--line)"}, Hover: &styles.Style{Color: "var(--link)"}}
	Notice = styles.Style{Padding: "14px 18px", Radius: "10px", Bg: "#fff3cc", Color: navy}
	Field  = styles.Style{Display: "flex", FlexDirection: "column", Gap: "6px", Color: "var(--ink)", FontWeight: "600"}
	Input  = styles.Style{BoxSizing: "border-box", Width: "100%", MaxWidth: "360px", MinHeight: "48px", Padding: "10px 14px",
		Border: "1px solid var(--control)", Radius: "8px", Bg: "var(--bg)", Color: "var(--ink)", FontFamily: text, FontSize: "17px"}
)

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

// Admin.
var (
	AdminWrap = styles.Style{Display: "grid", AlignItems: "start", Gap: "32px", GridCols: "minmax(0, 1fr)",
		Md: &styles.Style{GridCols: "180px minmax(0, 1fr)", Gap: "48px"}}
	AdminAside      = styles.Style{Display: "flex", FlexDirection: "column", AlignItems: "flex-start", Gap: "4px", Padding: "8px 0 0"}
	AsideLink       = styles.Style{Padding: "6px 0", Color: "var(--ink)", FontWeight: "500", Extra: plain, Hover: &styles.Style{Color: "var(--link)"}}
	ActiveAsideLink = AsideLink.Merge(styles.Style{Color: "var(--link)", FontWeight: "700"})
	LockBtn         = TextBtn.Merge(styles.Style{Margin: "12px 0 0", Color: "var(--bad)"})
)
