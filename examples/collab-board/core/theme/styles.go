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
	Wrap = styles.Style{BoxSizing: "border-box", Width: "100%", MaxWidth: "1200px", Margin: "0 auto", Padding: "0 20px", Md: &styles.Style{Padding: "0 48px"}}

	Header = styles.Style{Bg: sun, Color: navy}
	Top    = Wrap.Merge(styles.Style{Display: "flex", FlexWrap: "wrap", AlignItems: "center", JustifyContent: "space-between", Gap: "16px",
		Padding: "24px 20px", Md: &styles.Style{Padding: "28px 48px"}})
	Title = styles.Style{Margin: "0", FontFamily: display, FontSize: "34px", FontWeight: "900", LineHeight: "40px", LetterSpacing: "-.03em"}
	Lead  = styles.Style{Margin: "4px 0 0", FontWeight: "500"}
	Body  = Wrap.Merge(styles.Style{Display: "flex", FlexDirection: "column", Gap: "28px", Padding: "28px 20px 40px", Md: &styles.Style{Padding: "32px 48px 40px"}})
	Foot  = styles.Style{Display: "flex", FlexWrap: "wrap", AlignItems: "center", JustifyContent: "space-between", Gap: "8px 24px", Padding: "16px 0 0",
		Extra: map[string]string{"border-top": "1px solid var(--line)"}}
	Event = styles.Style{Color: "var(--ink)", FontWeight: "600"}
	Muted = styles.Style{Margin: "0", Color: "var(--mute)", FontSize: "15px", LineHeight: "22px"}
)

// The board.
var (
	Board  = styles.Style{Display: "grid", Gap: "20px", GridCols: "minmax(0, 1fr)", Md: &styles.Style{GridCols: "repeat(3, minmax(0, 1fr))"}}
	Column = styles.Style{Display: "flex", FlexDirection: "column", Gap: "10px", BoxSizing: "border-box", Padding: "12px", Radius: "14px", Bg: "var(--soft)",
		Md: &styles.Style{MinHeight: "300px"}}
	ColumnHead = styles.Style{Display: "flex", JustifyContent: "space-between", Margin: "0", Padding: "9px 16px", Radius: "10px", Color: navy,
		FontSize: "17px", FontWeight: "700", LineHeight: "26px"}
	Card      = styles.Style{Display: "flex", FlexDirection: "column", Gap: "6px", Padding: "14px 16px", Border: "1px solid var(--line)", Radius: "10px", Bg: "var(--bg)"}
	CardTitle = styles.Style{Color: "var(--ink)", FontWeight: "700", LineHeight: "24px", Extra: map[string]string{"overflow-wrap": "anywhere"}}
	Actions   = styles.Style{Display: "flex", FlexWrap: "wrap", AlignItems: "center", Gap: "6px 18px"}
)

// Forms.
var (
	Form  = styles.Style{Display: "flex", FlexWrap: "wrap", Gap: "10px", Margin: "0"}
	Input = styles.Style{BoxSizing: "border-box", Flex: "1 1 280px", MinWidth: "0", MinHeight: "48px", Padding: "10px 14px", Border: "1px solid var(--control)",
		Radius: "8px", Bg: "var(--bg)", Color: "var(--ink)", FontFamily: text, FontSize: "17px"}
	NameInput = Input.Merge(styles.Style{Flex: "0 1 180px"})
	EditForm  = Form.Merge(styles.Style{Gap: "8px 18px"})
	EditInput = Input.Merge(styles.Style{Flex: "1 1 100%", MinHeight: "40px", Padding: "6px 10px", FontWeight: "600"})
)

// ColumnBar colours a column heading.
func ColumnBar(status string) styles.Style {
	ground := map[string]string{"todo": "#ffe3dc", "doing": sun, "done": "#00d4ff"}[status]
	return ColumnHead.Merge(styles.Style{Bg: ground})
}

// Buttons and links.
var (
	Btn = styles.Style{Display: "inline-flex", AlignItems: "center", JustifyContent: "center", BoxSizing: "border-box", MinHeight: "48px",
		Padding: "10px 20px", Border: "0", Radius: "8px", Bg: cobalt, Color: white, FontFamily: text, FontSize: "17px",
		FontWeight: "700", LineHeight: "24px", Cursor: "pointer", Extra: plain, Hover: &styles.Style{Bg: "#0047d1"}}
	InkBtn  = Btn.Merge(styles.Style{Bg: "transparent", Color: navy, Border: "1.5px solid " + navy, Hover: &styles.Style{Bg: "rgba(11,17,32,.08)"}})
	OffBtn  = InkBtn.Merge(styles.Style{Opacity: ".4", Cursor: "not-allowed", Hover: &styles.Style{Bg: "transparent"}})
	TextBtn = styles.Style{Padding: "0", Border: "0", Bg: "transparent", Color: "var(--link)", FontFamily: text,
		FontSize: "16px", FontWeight: "700", LineHeight: "24px", Cursor: "pointer", Extra: plain,
		Hover: &styles.Style{Extra: map[string]string{"text-decoration": "underline", "text-underline-offset": "4px"}}}
	DangerBtn = TextBtn.Merge(styles.Style{Color: "var(--bad)"})
)
