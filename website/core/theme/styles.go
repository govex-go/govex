// Package theme holds the page layout as typed styles. Colours and fonts are
// custom properties from public/site.css, which also styles controls and prose.
package theme

import "github.com/newoxanamerym/GoVex/pkg/styles"

const (
	sun    = "#ffd23f"
	cobalt = "#0057ff"
	ink    = "#0b1120"
	white  = "#ffffff"
)

func heading(size, lineHeight string) styles.Style {
	return styles.Style{Margin: "0", FontFamily: "var(--display)", FontWeight: "900", FontSize: size,
		LineHeight: lineHeight, LetterSpacing: "-.04em", Color: "var(--ink)"}
}

func column(gap string) styles.Style {
	return styles.Style{Display: "flex", FlexDirection: "column", AlignItems: "flex-start", Gap: gap}
}

// between stacks two blocks and puts them at opposite sides from lg.
func between(gap, align string) styles.Style {
	return styles.Style{Display: "flex", FlexDirection: "column", Gap: gap,
		Lg: &styles.Style{FlexDirection: "row", AlignItems: align, JustifyContent: "space-between"}}
}

// wrap centres content and keeps the page margin. The arguments are the
// vertical paddings on phones, tablets and desktops.
func wrap(sm, md, xl string) styles.Style {
	return styles.Style{Width: "100%", MaxWidth: "1440px", Margin: "0 auto", BoxSizing: "border-box",
		Padding: styles.EdgeXY(sm, "20px"),
		Md:      &styles.Style{Padding: styles.EdgeXY(md, "40px")},
		Xl:      &styles.Style{Padding: styles.EdgeXY(xl, "80px")}}
}

// Page frame.
var (
	Shell = styles.Style{Display: "flex", FlexDirection: "column", MinHeight: "100vh"}
	Main  = styles.Style{FlexGrow: "1", MinWidth: "0"}
	Wrap  = wrap("0", "0", "0")

	HeaderBar = Wrap.Merge(styles.Style{Display: "flex", AlignItems: "center", JustifyContent: "space-between",
		Height: "60px", Md: &styles.Style{Height: "72px"}})

	FooterGrid  = wrap("44px", "56px", "64px").Merge(between("36px", "flex-start"))
	FooterAbout = column("10px").Merge(styles.Style{MaxWidth: "330px"})
	FooterLinks = styles.Style{Display: "grid", GridTemplateColumns: "1fr 1fr", Gap: "32px 24px",
		Md: &styles.Style{GridTemplateColumns: "repeat(3, minmax(0, 200px))"}}
	PeekRow = Wrap.Merge(styles.Style{Display: "flex", JustifyContent: "flex-end"})
	Peek    = styles.Style{Display: "block", Width: "190px", Height: "auto", Md: &styles.Style{Width: "320px", Margin: "0 40px 0 0"}}
)

// Type.
var (
	PageTitle    = heading("clamp(46px, 6vw, 84px)", "1.02")
	ArticleTitle = heading("clamp(42px, 4.6vw, 64px)", "1.04")
	SectionTitle = heading("clamp(34px, 4vw, 56px)", "1.05")
	SmallTitle   = heading("clamp(30px, 3.2vw, 44px)", "1.1")
	Lead         = styles.Style{Margin: "0", FontSize: "18px", LineHeight: "28px", MaxWidth: "640px",
		Md: &styles.Style{FontSize: "21px", LineHeight: "32px"}}
	Body = styles.Style{Margin: "0", MaxWidth: "420px"}
)

// Home.
var (
	Hero      = styles.Style{Bg: sun, Color: ink}
	HeroRow   = Wrap.Merge(between("8px", "flex-end"))
	HeroText  = column("22px").Merge(styles.Style{Padding: "28px 0 36px", Lg: &styles.Style{Padding: "64px 0 88px", Gap: "26px"}})
	HeroTitle = heading("clamp(50px, 6.4vw, 92px)", ".96").Merge(styles.Style{Color: ink, MaxWidth: "650px"})
	HeroLead  = Lead.Merge(styles.Style{MaxWidth: "560px"})
	Mascot    = styles.Style{Display: "block", Width: "min(330px, 100%)", Height: "auto", Margin: "0 0 0 auto",
		Lg: &styles.Style{Width: "min(590px, 44vw)", FlexShrink: "0", Margin: "0"}}

	// The demo panel stands on the edge between the yellow hero and the page.
	DemoBand = styles.Style{Bg: "linear-gradient(" + sun + " 190px, transparent 190px)"}
	DemoCols = styles.Style{Display: "grid", GridTemplateColumns: "minmax(0, 1fr)",
		Lg: &styles.Style{GridTemplateColumns: "412px minmax(0, 1fr)"}}
	DemoApp = styles.Style{Padding: "24px 20px", Md: &styles.Style{Padding: "32px 36px"}}

	Section   = wrap("64px", "88px", "112px")
	Band      = styles.Style{Bg: cobalt, Color: white}
	BandRow   = wrap("56px", "72px", "96px").Merge(between("28px", "center"))
	BandText  = column("22px").Merge(styles.Style{MaxWidth: "570px"})
	BandTitle = SectionTitle.Merge(styles.Style{Color: white})
	BandWall  = styles.Style{Lg: &styles.Style{Width: "52%", MaxWidth: "660px", FlexShrink: "0"}}

	TitleRow = between("12px", "flex-end").Merge(styles.Style{Margin: "0 0 28px", Lg: &styles.Style{Margin: "0 0 40px"}})
	Picks    = styles.Style{Display: "grid", Gap: "32px 24px", GridTemplateColumns: "minmax(0, 1fr)",
		Md: &styles.Style{GridTemplateColumns: "repeat(2, minmax(0, 1fr))"},
		Lg: &styles.Style{GridTemplateColumns: "2fr 1fr 1fr"}}

	StartRow  = wrap("0", "0", "0").Merge(between("28px", "center"))
	StartText = column("16px").Merge(styles.Style{MaxWidth: "440px"})
	Commands  = styles.Style{Lg: &styles.Style{Width: "61%", MaxWidth: "780px"}}
	StartGap  = styles.Style{Height: "48px", Md: &styles.Style{Height: "72px"}}
)

// Docs, gallery and example pages.
var (
	Top      = wrap("36px", "56px", "64px").Merge(column("16px"))
	TopRow   = between("16px", "center").Merge(styles.Style{Width: "100%"})
	Filter   = styles.Style{Width: "100%", Md: &styles.Style{Width: "380px"}}
	DocsBody = Wrap.Merge(styles.Style{Margin: "0 auto 56px"})
	DocsGrid = styles.Style{Display: "grid", GridTemplateColumns: "minmax(0, 1fr)", Gap: "0 48px", Margin: "32px 0 0",
		Lg: &styles.Style{GridTemplateColumns: "repeat(2, minmax(0, 1fr))"}}

	GuideGrid = Wrap.Merge(styles.Style{
		Lg: &styles.Style{Display: "grid", GridTemplateColumns: "256px minmax(0, 720px)", Gap: "48px"},
		Xl: &styles.Style{GridTemplateColumns: "296px minmax(0, 720px) 200px", JustifyContent: "space-between", Gap: "32px"}})
	Article     = styles.Style{MinWidth: "0", Padding: "28px 0 56px", Lg: &styles.Style{Padding: "48px 0 88px"}}
	ArticleHead = column("12px").Merge(styles.Style{Margin: "0 0 26px"})
	Steps       = styles.Style{Display: "grid", GridTemplateColumns: "minmax(0, 1fr)", Gap: "12px", Margin: "56px 0 0",
		Md: &styles.Style{GridTemplateColumns: "1fr 1fr", Gap: "16px"}}

	Gallery = Wrap.Merge(styles.Style{Display: "grid", GridTemplateColumns: "minmax(0, 1fr)", Gap: "36px 24px",
		Md: &styles.Style{GridTemplateColumns: "repeat(2, minmax(0, 1fr))"},
		Lg: &styles.Style{GridTemplateColumns: "repeat(3, minmax(0, 1fr))", Gap: "48px 25px"}})
	Larger = wrap("56px", "72px", "88px").Merge(styles.Style{Display: "grid", GridTemplateColumns: "minmax(0, 1fr)", Gap: "28px"})

	ExampleTop  = wrap("24px", "32px", "36px")
	ExampleBar  = styles.Style{Display: "flex", FlexWrap: "wrap", AlignItems: "center", JustifyContent: "space-between", Gap: "8px 32px"}
	ExampleHead = styles.Style{Display: "flex", FlexDirection: "column", Gap: "12px", Margin: "16px 0 0",
		Md: &styles.Style{FlexDirection: "row", AlignItems: "center", Gap: "32px", Margin: "28px 0 0"}}
	ExampleBody = Wrap.Merge(styles.Style{Display: "grid", GridTemplateColumns: "minmax(0, 1fr)", Gap: "24px",
		AlignItems: "start", Margin: "0 auto 72px",
		Lg: &styles.Style{GridTemplateColumns: "minmax(0, 560fr) minmax(0, 696fr)"}})
	ExampleSide = styles.Style{Display: "grid", GridTemplateColumns: "minmax(0, 1fr)", Gap: "24px"}

	LostRow = wrap("24px", "48px", "56px").Merge(between("32px", "center"))
	LostArt = styles.Style{Display: "flex", AlignItems: "center", JustifyContent: "center", Bg: cobalt, Radius: "14px",
		Padding: "24px", BoxSizing: "border-box",
		Lg: &styles.Style{Width: "50%", MaxWidth: "640px", Padding: "20px 40px", FlexShrink: "0"}}
)
