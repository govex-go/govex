package styles

import (
	"slices"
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
	AlignSelf      string
	JustifySelf    string
	Order          string
	GridCols       string

	GridTemplateColumns string
	GridTemplateRows    string
	GridColumn          string
	GridRow             string
	GridAutoFlow        string
	Order               string

	Width     string
	Height    string
	MinWidth  string
	MaxWidth  string
	MinHeight string
	MaxHeight string

	// Positioning, stacking and box model.
	Position           string
	Inset              string
	Top                string
	Right              string
	Bottom             string
	Left               string
	ZIndex             string
	Overflow           string
	OverflowX          string
	OverflowY          string
	ScrollbarWidth     string
	ScrollbarColor     string
	ScrollbarGutter    string
	OverscrollBehavior string
	ScrollBehavior     string
	BoxSizing          string
	ObjectFit          string
	AspectRatio        string

	Margin          string
	MarginTop       string
	ScrollMarginTop string
	MarginRight     string
	MarginBottom    string
	MarginLeft      string
	Padding         string
	PaddingTop      string
	PaddingRight    string
	PaddingBottom   string
	PaddingLeft     string

	Bg                   string
	BackgroundImage      string
	BackgroundRepeat     string
	BackgroundSize       string
	BackgroundPosition   string
	Color                string
	Border               string
	BorderTop            string
	BorderRight          string
	BorderBottom         string
	BorderLeft           string
	BorderColor          string
	BorderCollapse       string
	Radius               string
	Shadow               string
	BackdropFilter       string
	Filter               string
	MixBlendMode         string
	Isolation            string
	Opacity              string
	Content              string
	Cursor               string
	PointerEvents        string
	Visibility           string
	UserSelect           string
	Outline              string
	OutlineColor         string
	OutlineOffset        string
	Resize               string
	Appearance           string
	AccentColor          string
	ListStyle            string
	Transform            string
	TransformOrigin      string
	TransformStyle       string
	Perspective          string
	BackfaceVisibility   string
	Transition           string
	TransitionBehavior   string
	Animation            string
	AnimationTimeline    string
	AnimationRange       string
	WillChange           string
	Bg                   string
	BackgroundImage      string
	BackgroundRepeat     string
	BackgroundSize       string
	BackgroundPosition   string
	BackgroundClip       string
	WebkitBackgroundClip string
	WebkitTextFillColor  string
	Color                string
	Border               string
	BorderTop            string
	BorderRight          string
	BorderBottom         string
	BorderLeft           string
	BorderColor          string
	BorderCollapse       string
	Radius               string
	Shadow               string
	BackdropFilter       string
	Filter               string
	MixBlendMode         string
	Isolation            string
	Opacity              string
	Content              string
	Cursor               string
	PointerEvents        string
	Visibility           string
	UserSelect           string
	Outline              string
	OutlineColor         string
	OutlineOffset        string
	Resize               string
	Appearance           string
	AccentColor          string
	ListStyle            string
	Transform            string
	TransformOrigin      string
	TransformStyle       string
	Perspective          string
	BackfaceVisibility   string
	Transition           string
	TransitionBehavior   string
	InterpolateSize      string
	Animation            string
	AnimationTimeline    string
	AnimationRange       string
	WillChange           string
	FontFamily           string
	FontSize             string
	FontWeight           string
	FontStyle            string
	FontVariantNumeric   string
	TextAlign            string
	TextDecoration       string
	TextDecorationColor  string
	TextUnderlineOffset  string
	TextTransform        string
	TextShadow           string
	WhiteSpace           string
	TextOverflow         string
	OverflowWrap         string
	WordBreak            string
	LineHeight           string
	LetterSpacing        string
	VerticalAlign        string
	ClipPath             string
	MaskImage            string
	WebkitMaskImage      string
	StrokeDasharray      string
	StrokeDashoffset     string

	ScrollbarWidth     string
	ScrollbarColor     string
	ScrollbarGutter    string
	OverscrollBehavior string // novo
	ScrollBehavior     string // novo
	InterpolateSize    string

	ContainerType string
	ContainerName string

	// Responsive mobile-first breakpoints (@media min-width: 640px, 768px, 1024px, 1280px).
	Sm *Style
	Md *Style
	Lg *Style
	Xl *Style

	// Desktop-first overrides (@media max-width: 639px, 767px, 1023px, 1279px).
	BelowSm *Style
	BelowMd *Style
	BelowLg *Style
	BelowXl *Style

	// Interactive pseudo-states, accessibility, and dark mode.
	Hover         *Style
	Focus         *Style
	FocusVisible  *Style
	Active        *Style
	Disabled      *Style
	Dark          *Style
	ReducedMotion *Style
	MotionSafe    *Style
	ForcedColors  *Style
	Starting      *Style
	Exit          *Style

	// Rules attaches scoped sub-selectors (e.g. "::after", " h2", " > li", "[aria-current]")
	// emitted as `.gx-xxxx<key>{...}` in CompileClass. Keys containing a single `&`
	// place the compiled class at `&`, enabling external ancestor selectors such as
	// `"#gox-root[data-gox-state=\"reconnecting\"] &"` or `".group:hover & > span"`.
	Rules map[string]*Style

	// Themes attaches per-theme selector overrides keyed by theme name
	// (e.g. "ocean" -> `[data-theme="ocean"] .gx-xxxx{...}`).
	Themes map[string]*Style

	// ThemeDefs attaches global `:root` / `[data-theme="..."]` CSS custom-property palettes.
	ThemeDefs []Theme

	// Property attaches a single CSS @property rule. It takes precedence over the same name in Properties.
	Property *CSSProperty
	// Properties attaches named CSS @property rules required by this style.
	Properties []CSSProperty

	// Keyframe attaches a single rule. It takes precedence over the same name in Keyframes.
	Keyframe *Keyframes
	// Keyframes attaches named CSS @keyframes rules required by this style.
	Keyframes []Keyframes

	// Container holds native CSS container queries keyed by min-width (e.g. "480px" or "card 480px").
	Container map[string]*Style

	// Supports holds native CSS @supports feature queries keyed by condition (e.g. "animation-timeline: view()").
	Supports map[string]*Style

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
	// Property names passed to writeProp below are hardcoded ASCII
	// literals, already known safe — only the value needs validating.
	// Dynamic names coming from s.Extra keep full validation in
	// appendCSSProp.
	writeProp := func(k, v string) {
		if v == "" || !isSafeCSSValue(v) {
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
	writeProp("align-self", s.AlignSelf)
	writeProp("justify-self", s.JustifySelf)
	writeProp("order", s.Order)
	gridCols := s.GridCols
	if s.GridTemplateColumns != "" {
		gridCols = s.GridTemplateColumns
	}
	writeProp("grid-template-columns", gridCols)
	writeProp("grid-template-rows", s.GridTemplateRows)
	writeProp("grid-column", s.GridColumn)
	writeProp("grid-row", s.GridRow)
	writeProp("grid-auto-flow", s.GridAutoFlow)
	writeProp("order", s.Order)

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
	writeProp("overflow-x", s.OverflowX)
	writeProp("overflow-y", s.OverflowY)
	writeProp("scrollbar-width", s.ScrollbarWidth)
	writeProp("scrollbar-color", s.ScrollbarColor)
	writeProp("scrollbar-gutter", s.ScrollbarGutter)
	writeProp("overscroll-behavior", s.OverscrollBehavior)
	writeProp("scroll-behavior", s.ScrollBehavior)
	writeProp("box-sizing", s.BoxSizing)
	writeProp("object-fit", s.ObjectFit)
	writeProp("aspect-ratio", s.AspectRatio)

	writeProp("margin", s.Margin)
	writeProp("margin-top", s.MarginTop)
	writeProp("scroll-margin-top", s.ScrollMarginTop)
	writeProp("margin-right", s.MarginRight)
	writeProp("margin-bottom", s.MarginBottom)
	writeProp("margin-left", s.MarginLeft)
	writeProp("padding", s.Padding)
	writeProp("padding-top", s.PaddingTop)
	writeProp("padding-right", s.PaddingRight)
	writeProp("padding-bottom", s.PaddingBottom)
	writeProp("padding-left", s.PaddingLeft)

	writeProp("background", s.Bg)
	writeProp("background-image", s.BackgroundImage)
	writeProp("background-repeat", s.BackgroundRepeat)
	writeProp("background-size", s.BackgroundSize)
	writeProp("background-position", s.BackgroundPosition)
	writeProp("background-clip", s.BackgroundClip)
	writeProp("-webkit-background-clip", s.WebkitBackgroundClip)
	writeProp("-webkit-text-fill-color", s.WebkitTextFillColor)
	writeProp("color", s.Color)
	writeProp("border", s.Border)
	writeProp("border-top", s.BorderTop)
	writeProp("border-right", s.BorderRight)
	writeProp("border-bottom", s.BorderBottom)
	writeProp("border-left", s.BorderLeft)
	writeProp("border-color", s.BorderColor)
	writeProp("border-collapse", s.BorderCollapse)
	writeProp("border-radius", s.Radius)
	writeProp("box-shadow", s.Shadow)
	writeProp("backdrop-filter", s.BackdropFilter)
	writeProp("filter", s.Filter)
	writeProp("mix-blend-mode", s.MixBlendMode)
	writeProp("isolation", s.Isolation)
	writeProp("opacity", s.Opacity)
	writeProp("content", s.Content)
	writeProp("cursor", s.Cursor)
	writeProp("pointer-events", s.PointerEvents)
	writeProp("visibility", s.Visibility)
	writeProp("user-select", s.UserSelect)
	writeProp("outline", s.Outline)
	writeProp("outline-color", s.OutlineColor)
	writeProp("outline-offset", s.OutlineOffset)
	writeProp("resize", s.Resize)
	writeProp("appearance", s.Appearance)
	writeProp("accent-color", s.AccentColor)
	writeProp("list-style", s.ListStyle)
	writeProp("transform", s.Transform)
	writeProp("transform-origin", s.TransformOrigin)
	writeProp("transform-style", s.TransformStyle)
	writeProp("perspective", s.Perspective)
	writeProp("backface-visibility", s.BackfaceVisibility)
	writeProp("transition", s.Transition)
	writeProp("transition-behavior", s.TransitionBehavior)
	writeProp("interpolate-size", s.InterpolateSize)
	writeProp("animation", s.Animation)
	writeProp("animation-timeline", s.AnimationTimeline)
	writeProp("animation-range", s.AnimationRange)
	writeProp("will-change", s.WillChange)

	writeProp("font-family", s.FontFamily)
	writeProp("font-size", s.FontSize)
	writeProp("font-weight", s.FontWeight)
	writeProp("font-style", s.FontStyle)
	writeProp("font-variant-numeric", s.FontVariantNumeric)
	writeProp("text-align", s.TextAlign)
	writeProp("text-decoration", s.TextDecoration)
	writeProp("text-decoration-color", s.TextDecorationColor)
	writeProp("text-underline-offset", s.TextUnderlineOffset)
	writeProp("text-transform", s.TextTransform)
	writeProp("text-shadow", s.TextShadow)
	writeProp("white-space", s.WhiteSpace)
	writeProp("text-overflow", s.TextOverflow)
	writeProp("overflow-wrap", s.OverflowWrap)
	writeProp("word-break", s.WordBreak)
	writeProp("line-height", s.LineHeight)
	writeProp("letter-spacing", s.LetterSpacing)
	writeProp("vertical-align", s.VerticalAlign)
	writeProp("clip-path", s.ClipPath)
	writeProp("mask-image", s.MaskImage)
	writeProp("-webkit-mask-image", s.WebkitMaskImage)
	writeProp("stroke-dasharray", s.StrokeDasharray)
	writeProp("stroke-dashoffset", s.StrokeDashoffset)

	writeProp("scrollbar-width", s.ScrollbarWidth)
	writeProp("scrollbar-color", s.ScrollbarColor)
	writeProp("scrollbar-gutter", s.ScrollbarGutter)
	writeProp("overscroll-behavior", s.OverscrollBehavior) // novo
	writeProp("scroll-behavior", s.ScrollBehavior)         // novo

	writeProp("container-type", s.ContainerType)

	if len(s.Extra) > 0 {
		dst = s.appendExtraCSS(dst)
	}
	return dst
}

func appendCSSProp(dst []byte, k, v string) []byte {
	if v == "" || !isSafeCSSPropName(k) || !isSafeCSSValue(v) {
		return dst
	}
	dst = append(dst, k...)
	dst = append(dst, ':')
	dst = append(dst, v...)
	dst = append(dst, ';')
	return dst
}

func (s *Style) appendExtraCSS(dst []byte) []byte {
	if len(s.Extra) == 1 {
		for k, v := range s.Extra {
			dst = appendCSSProp(dst, k, v)
		}
		return dst
	}
	var keyScratch [8]string
	keys := keyScratch[:0]
	if len(s.Extra) > len(keyScratch) {
		keys = make([]string, 0, len(s.Extra))
	}
	for k := range s.Extra {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		dst = appendCSSProp(dst, k, s.Extra[k])
	}
	return dst
}

// HasRules reports whether the style defines responsive breakpoints, pseudo-states,
// dark-mode overrides, reduced-motion rules, starting/exit styles, themes, container/supports
// queries, @property rules, or keyframes requiring stylesheet injection.
func (s Style) HasRules() bool {
	return s.hasNestedSubStyles() || len(s.ThemeDefs) > 0 ||
		s.Property != nil || len(s.Properties) > 0 ||
		s.Keyframe != nil || len(s.Keyframes) > 0
}
