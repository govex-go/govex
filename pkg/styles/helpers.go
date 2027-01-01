package styles

import "strconv"

import (
	"fmt"
	"strings"
)

// Cx joins non-empty CSS class names with a single space.
func Cx(classes ...string) string {
	var out []string
	for _, c := range classes {
		c = strings.TrimSpace(c)
		if c != "" {
			out = append(out, c)
		}
	}
	return strings.Join(out, " ")
}

// If returns cls when cond is true, or "" otherwise (for use with Cx).
func If(cond bool, cls string) string {
	if cond {
		return cls
	}
	return ""
}

// IfElse returns whenTrue when cond is true, or whenFalse otherwise.
func IfElse(cond bool, whenTrue, whenFalse string) string {
	if cond {
		return whenTrue
	}
	return whenFalse
}

// TextGradient clips a CSS gradient background to the glyphs of the text.
func TextGradient(gradient string) Style {
	return Style{
		BackgroundImage:      gradient,
		BackgroundClip:       "text",
		WebkitBackgroundClip: "text",
		WebkitTextFillColor:  "transparent",
		Color:                "transparent",
	}
}

// ReducedMotionNone returns a Style override disabling animations and transitions
// for use in Style.ReducedMotion.
func ReducedMotionNone() *Style {
	return &Style{
		Extra: map[string]string{
			"animation":  "none !important",
			"transition": "none !important",
		},
	}
}

// Responsive layout & typography helpers (100% native CSS, zero JS).

// Fluid builds a native CSS clamp(min, preferred, max) expression for fluid sizing/typography.
func Fluid(min, preferred, max string) string {
	return fmt.Sprintf("clamp(%s, %s, %s)", min, preferred, max)
}

// AutoGrid creates an intrinsic responsive grid using repeat(auto-fit, minmax(minColWidth, 1fr)).
func AutoGrid(minColWidth, gap string) Style {
	return Style{
		Display:  "grid",
		GridCols: fmt.Sprintf("repeat(auto-fit, minmax(%s, 1fr))", minColWidth),
		Gap:      gap,
	}
}

// Row creates a wrapping horizontal flex container.
func Row(gap string) Style {
	return Style{
		Display:       "flex",
		FlexDirection: "row",
		FlexWrap:      "wrap",
		Gap:           gap,
	}
}

// Col creates a vertical flex container.
func Col(gap string) Style {
	return Style{
		Display:       "flex",
		FlexDirection: "column",
		Gap:           gap,
	}
}

// Stack creates a mobile-first flex container that stacks vertically by default
// and switches to a horizontal row at the given breakpoint ("sm", "md", "lg", "xl"; default "md").
func Stack(gap string, fromBreakpoint ...string) Style {
	bp := "md"
	if len(fromBreakpoint) > 0 && fromBreakpoint[0] != "" {
		bp = strings.ToLower(fromBreakpoint[0])
	}
	row := &Style{FlexDirection: "row"}
	st := Style{
		Display:       "flex",
		FlexDirection: "column",
		Gap:           gap,
	}
	switch bp {
	case "sm":
		st.Sm = row
	case "lg":
		st.Lg = row
	case "xl":
		st.Xl = row
	default:
		st.Md = row
	}
	return st
}

// ContainerBox enables CSS inline-size container queries on an element.
func ContainerBox(name ...string) Style {
	var cname string
	if len(name) > 0 {
		cname = strings.TrimSpace(name[0])
	}
	return Style{
		ContainerType: "inline-size",
		ContainerName: cname,
	}
}

// MaxW sets the maximum width of an element.
func MaxW(v string) Style { return Style{MaxWidth: v} }

// BorderTop sets the top border, for example BorderTop(Border(1, "gray")).
func BorderTop(v string) Style { return Style{BorderTop: v} }

// BorderBottom sets the bottom border.
func BorderBottom(v string) Style { return Style{BorderBottom: v} }

// Glass combines a translucent background with a backdrop blur of the given CSS length.
func Glass(background, blur string) Style {
	return Style{Bg: background, BackdropFilter: "blur(" + blur + ")"}
}

// TextGlow centers a text shadow with the given blur radius and color.
func TextGlow(blur, color string) Style {
	return Style{TextShadow: "0 0 " + blur + " " + color}
}

// Var formats a CSS custom property reference (e.g. Var("surface") -> "var(--surface)",
// Var("surface", "#fff") -> "var(--surface, #fff)").
func Var(name string, fallback ...string) string {
	n := strings.TrimSpace(name)
	if n != "" && !strings.HasPrefix(n, "--") {
		n = "--" + n
	}
	if len(fallback) > 0 && strings.TrimSpace(fallback[0]) != "" {
		return "var(" + n + ", " + strings.TrimSpace(fallback[0]) + ")"
	}
	return "var(" + n + ")"
}

// Unit helpers (Flutter EdgeInsets-inspired)
func Px(n int) string         { return fmt.Sprintf("%dpx", n) }
func Rem(n float64) string    { return fmt.Sprintf("%grem", n) }
func Pct(n float64) string    { return fmt.Sprintf("%g%%", n) }
func EdgeAll(v string) string { return v }
func EdgeXY(vertical, horizontal string) string {
	return vertical + " " + horizontal
}
func Border(widthPx int, color string) string {
	return fmt.Sprintf("%dpx solid %s", widthPx, color)
}

// Colors provides a clean default palette for quick prototyping.
var Colors = struct {
	White    string
	Black    string
	Gray50   string
	Gray100  string
	Gray200  string
	Gray700  string
	Gray900  string
	Blue500  string
	Blue600  string
	Green600 string
	Red600   string
}{
	White:    "#ffffff",
	Black:    "#000000",
	Gray50:   "#f9fafb",
	Gray100:  "#f3f4f6",
	Gray200:  "#e5e7eb",
	Gray700:  "#374151",
	Gray900:  "#111827",
	Blue500:  "#3b82f6",
	Blue600:  "#2563eb",
	Green600: "#16a34a",
	Red600:   "#dc2626",
}

// Spotlight returns a Style with a radial gradient following --gx-px / --gx-py
// for zero-network cursor spotlight effects paired with trackPointer.
func Spotlight(radius, color string) Style {
	if radius == "" {
		radius = "320px"
	}
	if color == "" {
		color = "rgba(77, 232, 255, 0.14)"
	}
	return Style{
		BackgroundImage: "radial-gradient(" + radius + " circle at var(--gx-px, 50%) var(--gx-py, 50%), " + color + ", transparent 70%)",
	}
}

// Tilt3D returns a Style applying a subtle 3D tilt driven by --gx-nx / --gx-ny
// for zero-network parallax cards paired with trackPointer.
func Tilt3D(maxDeg float64) Style {
	if maxDeg <= 0 {
		maxDeg = 8
	}
	deg := strconv.FormatFloat(maxDeg, 'f', -1, 64)
	return Style{
		Transform: "perspective(900px) rotateX(calc(var(--gx-ny, 0) * -" + deg + "deg)) rotateY(calc(var(--gx-nx, 0) * " + deg + "deg))",
	}
}
