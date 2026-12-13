package styles

import (
	"sort"
)

// Style provides a Flutter-inspired typed styling struct in pure Go.
// It implements fmt.Stringer so it can be passed directly to JSX `style={myStyle}`.
type Style struct {
	Display        string
	FlexDirection  string
	JustifyContent string
	AlignItems     string
	FlexWrap       string
	Gap            string
	Flex           string
	FlexGrow       string
	FlexShrink     string
	GridCols       string

	GridTemplateColumns string
	GridTemplateRows    string
	GridColumn          string
	GridRow             string
	GridAutoFlow        string

	Width     string
	Height    string
	MinWidth  string
	MaxWidth  string
	MinHeight string
	MaxHeight string

	// Positioning, stacking and box model.
	Position  string
	Inset     string
	Top       string
	Right     string
	Bottom    string
	Left      string
	ZIndex    string
	Overflow  string
	BoxSizing string

	Margin  string
	Padding string

	Bg             string
	Color          string
	Border         string
	Radius         string
	Shadow         string
	BackdropFilter string
	Opacity        string
	Cursor         string
	UserSelect     string
	Transform      string
	Transition     string
	Animation      string

	FontFamily    string
	FontSize      string
	FontWeight    string
	TextAlign     string
	LineHeight    string
	LetterSpacing string

	ContainerType string
	ContainerName string

	// Responsive mobile-first breakpoints (@media min-width: 640px, 768px, 1024px, 1280px).
	Sm *Style
	Md *Style
	Lg *Style
	Xl *Style

	// Interactive pseudo-states, accessibility, and dark mode.
	Hover         *Style
	Focus         *Style
	Active        *Style
	Dark          *Style
	ReducedMotion *Style

	// Keyframes attaches named CSS @keyframes rules required by this style.
	Keyframes []Keyframes

	// Container holds native CSS container queries keyed by min-width (e.g. "480px" or "card 480px").
	Container map[string]*Style

	// Extra allows any raw CSS property not yet covered by a typed field.
	Extra map[string]string
}

// String serializes Style into an inline CSS string (implements fmt.Stringer).
func (s Style) String() string {
	return s.CSS()
}

// CSS builds the inline CSS declaration string (e.g. "background:#fff;padding:16px;").
func (s Style) CSS() string {
	// Typical declarations fit in the stack scratch buffer, leaving one allocation for the result.
	var scratch [256]byte
	return string(s.appendCSS(scratch[:0]))
}

// appendCSS appends the declarations returned by CSS to dst and returns the extended slice.
func (s *Style) appendCSS(dst []byte) []byte {
	writeProp := func(k, v string) {
		if v == "" || !isSafeCSSPropName(k) || !isSafeCSSValue(v) {
			return
		}
		dst = append(dst, k...)
		dst = append(dst, ':')
		dst = append(dst, v...)
		dst = append(dst, ';')
	}

	writeProp("display", s.Display)
	writeProp("flex-direction", s.FlexDirection)
	writeProp("justify-content", s.JustifyContent)
	writeProp("align-items", s.AlignItems)
	writeProp("flex-wrap", s.FlexWrap)
	writeProp("gap", s.Gap)
	writeProp("flex", s.Flex)
	writeProp("flex-grow", s.FlexGrow)
	writeProp("flex-shrink", s.FlexShrink)
	gridCols := s.GridCols
	if s.GridTemplateColumns != "" {
		gridCols = s.GridTemplateColumns
	}
	writeProp("grid-template-columns", gridCols)
	writeProp("grid-template-rows", s.GridTemplateRows)
	writeProp("grid-column", s.GridColumn)
	writeProp("grid-row", s.GridRow)
	writeProp("grid-auto-flow", s.GridAutoFlow)

	writeProp("width", s.Width)
	writeProp("height", s.Height)
	writeProp("min-width", s.MinWidth)
	writeProp("max-width", s.MaxWidth)
	writeProp("min-height", s.MinHeight)
	writeProp("max-height", s.MaxHeight)

	writeProp("position", s.Position)
	writeProp("inset", s.Inset)
	writeProp("top", s.Top)
	writeProp("right", s.Right)
	writeProp("bottom", s.Bottom)
	writeProp("left", s.Left)
	writeProp("z-index", s.ZIndex)
	writeProp("overflow", s.Overflow)
	writeProp("box-sizing", s.BoxSizing)

	writeProp("margin", s.Margin)
	writeProp("padding", s.Padding)

	writeProp("background", s.Bg)
	writeProp("color", s.Color)
	writeProp("border", s.Border)
	writeProp("border-radius", s.Radius)
	writeProp("box-shadow", s.Shadow)
	writeProp("backdrop-filter", s.BackdropFilter)
	writeProp("opacity", s.Opacity)
	writeProp("cursor", s.Cursor)
	writeProp("user-select", s.UserSelect)
	writeProp("transform", s.Transform)
	writeProp("transition", s.Transition)
	writeProp("animation", s.Animation)

	writeProp("font-family", s.FontFamily)
	writeProp("font-size", s.FontSize)
	writeProp("font-weight", s.FontWeight)
	writeProp("text-align", s.TextAlign)
	writeProp("line-height", s.LineHeight)
	writeProp("letter-spacing", s.LetterSpacing)
	writeProp("container-type", s.ContainerType)
	writeProp("container-name", s.ContainerName)

	if len(s.Extra) > 0 {
		keys := make([]string, 0, len(s.Extra))
		for k := range s.Extra {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			writeProp(k, s.Extra[k])
		}
	}
	return dst
}

// HasRules reports whether the style defines responsive breakpoints, pseudo-states,
// dark-mode overrides, reduced-motion rules, container queries, or keyframes requiring stylesheet injection.
func (s Style) HasRules() bool {
	return s.Sm != nil || s.Md != nil || s.Lg != nil || s.Xl != nil ||
		s.Hover != nil || s.Focus != nil || s.Active != nil || s.Dark != nil ||
		s.ReducedMotion != nil || len(s.Container) > 0 || len(s.Keyframes) > 0
}
