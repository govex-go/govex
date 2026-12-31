package styles

import (
	"maps"
	"slices"
)

// Merge returns a new Style combining s with non-empty fields from override (Flutter copyWith-style).
func (s Style) Merge(override Style) Style {
	pick := func(a, b string) string {
		if b != "" {
			return b
		}
		return a
	}
	out := Style{
		Display:        pick(s.Display, override.Display),
		FlexDirection:  pick(s.FlexDirection, override.FlexDirection),
		JustifyContent: pick(s.JustifyContent, override.JustifyContent),
		AlignItems:     pick(s.AlignItems, override.AlignItems),
		FlexWrap:       pick(s.FlexWrap, override.FlexWrap),
		Gap:            pick(s.Gap, override.Gap),
		Flex:           pick(s.Flex, override.Flex),
		FlexGrow:       pick(s.FlexGrow, override.FlexGrow),
		FlexShrink:     pick(s.FlexShrink, override.FlexShrink),
		AlignSelf:      pick(s.AlignSelf, override.AlignSelf),
		JustifySelf:    pick(s.JustifySelf, override.JustifySelf),
		Order:          pick(s.Order, override.Order),
		GridCols:       pick(s.GridCols, override.GridCols),

		GridTemplateColumns:  pick(s.GridTemplateColumns, override.GridTemplateColumns),
		GridTemplateRows:     pick(s.GridTemplateRows, override.GridTemplateRows),
		GridColumn:           pick(s.GridColumn, override.GridColumn),
		GridRow:              pick(s.GridRow, override.GridRow),
		GridAutoFlow:         pick(s.GridAutoFlow, override.GridAutoFlow),
		Width:                pick(s.Width, override.Width),
		Height:               pick(s.Height, override.Height),
		MinWidth:             pick(s.MinWidth, override.MinWidth),
		MaxWidth:             pick(s.MaxWidth, override.MaxWidth),
		MinHeight:            pick(s.MinHeight, override.MinHeight),
		MaxHeight:            pick(s.MaxHeight, override.MaxHeight),
		Position:             pick(s.Position, override.Position),
		Inset:                pick(s.Inset, override.Inset),
		Top:                  pick(s.Top, override.Top),
		Right:                pick(s.Right, override.Right),
		Bottom:               pick(s.Bottom, override.Bottom),
		Left:                 pick(s.Left, override.Left),
		ZIndex:               pick(s.ZIndex, override.ZIndex),
		Overflow:             pick(s.Overflow, override.Overflow),
		OverflowX:            pick(s.OverflowX, override.OverflowX),
		OverflowY:            pick(s.OverflowY, override.OverflowY),
		ScrollbarWidth:       pick(s.ScrollbarWidth, override.ScrollbarWidth),
		ScrollbarColor:       pick(s.ScrollbarColor, override.ScrollbarColor),
		ScrollbarGutter:      pick(s.ScrollbarGutter, override.ScrollbarGutter),
		OverscrollBehavior:   pick(s.OverscrollBehavior, override.OverscrollBehavior),
		ScrollBehavior:       pick(s.ScrollBehavior, override.ScrollBehavior),
		BoxSizing:            pick(s.BoxSizing, override.BoxSizing),
		ObjectFit:            pick(s.ObjectFit, override.ObjectFit),
		AspectRatio:          pick(s.AspectRatio, override.AspectRatio),
		Margin:               pick(s.Margin, override.Margin),
		MarginTop:            pick(s.MarginTop, override.MarginTop),
		ScrollMarginTop:      pick(s.ScrollMarginTop, override.ScrollMarginTop),
		MarginRight:          pick(s.MarginRight, override.MarginRight),
		MarginBottom:         pick(s.MarginBottom, override.MarginBottom),
		MarginLeft:           pick(s.MarginLeft, override.MarginLeft),
		Padding:              pick(s.Padding, override.Padding),
		PaddingTop:           pick(s.PaddingTop, override.PaddingTop),
		PaddingRight:         pick(s.PaddingRight, override.PaddingRight),
		PaddingBottom:        pick(s.PaddingBottom, override.PaddingBottom),
		PaddingLeft:          pick(s.PaddingLeft, override.PaddingLeft),
		Bg:                   pick(s.Bg, override.Bg),
		BackgroundImage:      pick(s.BackgroundImage, override.BackgroundImage),
		BackgroundRepeat:     pick(s.BackgroundRepeat, override.BackgroundRepeat),
		BackgroundSize:       pick(s.BackgroundSize, override.BackgroundSize),
		BackgroundPosition:   pick(s.BackgroundPosition, override.BackgroundPosition),
		BackgroundClip:       pick(s.BackgroundClip, override.BackgroundClip),
		WebkitBackgroundClip: pick(s.WebkitBackgroundClip, override.WebkitBackgroundClip),
		WebkitTextFillColor:  pick(s.WebkitTextFillColor, override.WebkitTextFillColor),
		Color:                pick(s.Color, override.Color),
		Border:               pick(s.Border, override.Border),
		BorderTop:            pick(s.BorderTop, override.BorderTop),
		BorderRight:          pick(s.BorderRight, override.BorderRight),
		BorderBottom:         pick(s.BorderBottom, override.BorderBottom),
		BorderLeft:           pick(s.BorderLeft, override.BorderLeft),
		BorderColor:          pick(s.BorderColor, override.BorderColor),
		BorderCollapse:       pick(s.BorderCollapse, override.BorderCollapse),
		Radius:               pick(s.Radius, override.Radius),
		Shadow:               pick(s.Shadow, override.Shadow),
		BackdropFilter:       pick(s.BackdropFilter, override.BackdropFilter),
		Filter:               pick(s.Filter, override.Filter),
		MixBlendMode:         pick(s.MixBlendMode, override.MixBlendMode),
		Isolation:            pick(s.Isolation, override.Isolation),
		Opacity:              pick(s.Opacity, override.Opacity),
		Content:              pick(s.Content, override.Content),
		Cursor:               pick(s.Cursor, override.Cursor),
		PointerEvents:        pick(s.PointerEvents, override.PointerEvents),
		Visibility:           pick(s.Visibility, override.Visibility),
		UserSelect:           pick(s.UserSelect, override.UserSelect),
		Outline:              pick(s.Outline, override.Outline),
		OutlineColor:         pick(s.OutlineColor, override.OutlineColor),
		OutlineOffset:        pick(s.OutlineOffset, override.OutlineOffset),
		Resize:               pick(s.Resize, override.Resize),
		Appearance:           pick(s.Appearance, override.Appearance),
		AccentColor:          pick(s.AccentColor, override.AccentColor),
		ListStyle:            pick(s.ListStyle, override.ListStyle),
		Transform:            pick(s.Transform, override.Transform),
		TransformOrigin:      pick(s.TransformOrigin, override.TransformOrigin),
		TransformStyle:       pick(s.TransformStyle, override.TransformStyle),
		Perspective:          pick(s.Perspective, override.Perspective),
		BackfaceVisibility:   pick(s.BackfaceVisibility, override.BackfaceVisibility),
		Transition:           pick(s.Transition, override.Transition),
		TransitionBehavior:   pick(s.TransitionBehavior, override.TransitionBehavior),
		ViewTransitionName:   pick(s.ViewTransitionName, override.ViewTransitionName),
		ViewTransitionClass:  pick(s.ViewTransitionClass, override.ViewTransitionClass),
		InterpolateSize:      pick(s.InterpolateSize, override.InterpolateSize),
		Animation:            pick(s.Animation, override.Animation),
		AnimationTimeline:    pick(s.AnimationTimeline, override.AnimationTimeline),
		AnimationRange:       pick(s.AnimationRange, override.AnimationRange),
		ScrollTimeline:       pick(s.ScrollTimeline, override.ScrollTimeline),
		ScrollTimelineName:   pick(s.ScrollTimelineName, override.ScrollTimelineName),
		ScrollTimelineAxis:   pick(s.ScrollTimelineAxis, override.ScrollTimelineAxis),
		ViewTimeline:         pick(s.ViewTimeline, override.ViewTimeline),
		ViewTimelineName:     pick(s.ViewTimelineName, override.ViewTimelineName),
		ViewTimelineAxis:     pick(s.ViewTimelineAxis, override.ViewTimelineAxis),
		ViewTimelineInset:    pick(s.ViewTimelineInset, override.ViewTimelineInset),
		TimelineScope:        pick(s.TimelineScope, override.TimelineScope),
		OffsetPath:           pick(s.OffsetPath, override.OffsetPath),
		OffsetDistance:       pick(s.OffsetDistance, override.OffsetDistance),
		OffsetRotate:         pick(s.OffsetRotate, override.OffsetRotate),
		OffsetAnchor:         pick(s.OffsetAnchor, override.OffsetAnchor),
		WillChange:           pick(s.WillChange, override.WillChange),
		FontFamily:           pick(s.FontFamily, override.FontFamily),
		FontSize:             pick(s.FontSize, override.FontSize),
		FontWeight:           pick(s.FontWeight, override.FontWeight),
		FontStyle:            pick(s.FontStyle, override.FontStyle),
		FontVariantNumeric:   pick(s.FontVariantNumeric, override.FontVariantNumeric),
		TextAlign:            pick(s.TextAlign, override.TextAlign),
		TextDecoration:       pick(s.TextDecoration, override.TextDecoration),
		TextDecorationColor:  pick(s.TextDecorationColor, override.TextDecorationColor),
		TextUnderlineOffset:  pick(s.TextUnderlineOffset, override.TextUnderlineOffset),
		TextTransform:        pick(s.TextTransform, override.TextTransform),
		TextShadow:           pick(s.TextShadow, override.TextShadow),
		WhiteSpace:           pick(s.WhiteSpace, override.WhiteSpace),
		TextOverflow:         pick(s.TextOverflow, override.TextOverflow),
		OverflowWrap:         pick(s.OverflowWrap, override.OverflowWrap),
		WordBreak:            pick(s.WordBreak, override.WordBreak),
		LineHeight:           pick(s.LineHeight, override.LineHeight),
		LetterSpacing:        pick(s.LetterSpacing, override.LetterSpacing),
		VerticalAlign:        pick(s.VerticalAlign, override.VerticalAlign),
		ClipPath:             pick(s.ClipPath, override.ClipPath),
		MaskImage:            pick(s.MaskImage, override.MaskImage),
		WebkitMaskImage:      pick(s.WebkitMaskImage, override.WebkitMaskImage),
		StrokeDasharray:      pick(s.StrokeDasharray, override.StrokeDasharray),
		StrokeDashoffset:     pick(s.StrokeDashoffset, override.StrokeDashoffset),
		ContainerType:        pick(s.ContainerType, override.ContainerType),
		ContainerName:        pick(s.ContainerName, override.ContainerName),
		Sm:                   mergeStylePtr(s.Sm, override.Sm),
		Md:                   mergeStylePtr(s.Md, override.Md),
		Lg:                   mergeStylePtr(s.Lg, override.Lg),
		Xl:                   mergeStylePtr(s.Xl, override.Xl),
		BelowSm:              mergeStylePtr(s.BelowSm, override.BelowSm),
		BelowMd:              mergeStylePtr(s.BelowMd, override.BelowMd),
		BelowLg:              mergeStylePtr(s.BelowLg, override.BelowLg),
		BelowXl:              mergeStylePtr(s.BelowXl, override.BelowXl),
		Hover:                mergeStylePtr(s.Hover, override.Hover),
		Focus:                mergeStylePtr(s.Focus, override.Focus),
		FocusVisible:         mergeStylePtr(s.FocusVisible, override.FocusVisible),
		Active:               mergeStylePtr(s.Active, override.Active),
		Disabled:             mergeStylePtr(s.Disabled, override.Disabled),
		Dark:                 mergeStylePtr(s.Dark, override.Dark),
		ReducedMotion:        mergeStylePtr(s.ReducedMotion, override.ReducedMotion),
		MotionSafe:           mergeStylePtr(s.MotionSafe, override.MotionSafe),
		ForcedColors:         mergeStylePtr(s.ForcedColors, override.ForcedColors),
		Starting:             mergeStylePtr(s.Starting, override.Starting),
		Exit:                 mergeStylePtr(s.Exit, override.Exit),
	}
	// GridTemplateColumns takes precedence over GridCols in appendCSS, so an
	// override of one must drop the base's conflicting value of the other.
	if override.GridCols != "" && override.GridTemplateColumns == "" {
		out.GridTemplateColumns = ""
	}
	if override.GridTemplateColumns != "" && override.GridCols == "" {
		out.GridCols = ""
	}
	baseFrames, overrideFrames := s.keyframeRules(), override.keyframeRules()
	if len(baseFrames) > 0 || len(overrideFrames) > 0 {
		out.Keyframes = mergeKeyframes(baseFrames, overrideFrames)
	}
	baseProps, overrideProps := s.propertyRules(), override.propertyRules()
	if len(baseProps) > 0 || len(overrideProps) > 0 {
		out.Properties = mergeProperties(baseProps, overrideProps)
	}
	if len(s.ThemeDefs) > 0 || len(override.ThemeDefs) > 0 {
		out.ThemeDefs = mergeThemes(s.ThemeDefs, override.ThemeDefs)
	}
	out.Rules = mergeStyleMap(s.Rules, override.Rules)
	out.Themes = mergeStyleMap(s.Themes, override.Themes)
	out.Container = mergeStyleMap(s.Container, override.Container)
	out.Supports = mergeStyleMap(s.Supports, override.Supports)
	if len(override.Extra) == 0 {
		if len(s.Extra) > 0 {
			out.Extra = maps.Clone(s.Extra)
		}
	} else if len(s.Extra) == 0 {
		out.Extra = maps.Clone(override.Extra)
	} else {
		out.Extra = make(map[string]string, len(s.Extra)+len(override.Extra))
		for k, v := range s.Extra {
			out.Extra[k] = v
		}
		for k, v := range override.Extra {
			out.Extra[k] = v
		}
	}
	return out
}

// mergeStyleMap gives each selector a distinct Style without allocating
// one object per selector. Bound the size of each batch so keeping one
// pointer from a large map does not retain the entire map's styles.
func mergeStyleMap(base, override map[string]*Style) map[string]*Style {
	size := len(base)
	for k := range override {
		if _, exists := base[k]; !exists {
			size++
		}
	}
	if size == 0 && base == nil && override == nil {
		return nil
	}
	// Count entries that will actually consume a batch slot (a != nil || b != nil).
	// Entries that resolve to nil are written to the map without a slot.
	live := 0
	for k, a := range base {
		if a != nil || override[k] != nil {
			live++
		}
	}
	for k, b := range override {
		if _, exists := base[k]; !exists && b != nil {
			live++
		}
	}
	result := make(map[string]*Style, size)
	var batch []Style
	add := func(k string, a, b *Style) {
		if a == nil && b == nil {
			result[k] = nil
			return
		}
		if len(batch) == 0 {
			batch = make([]Style, min(9, live))
		}
		live--
		dst := &batch[0]
		batch = batch[1:]
		switch {
		case a == nil:
			cloneStyleInto(dst, b)
		case b == nil:
			cloneStyleInto(dst, a)
		default:
			*dst = a.Merge(*b)
		}
		result[k] = dst
	}
	for k, a := range base {
		add(k, a, override[k])
	}
	for k, b := range override {
		if _, exists := base[k]; !exists {
			add(k, nil, b)
		}
	}
	return result
}

func mergeStylePtr(a, b *Style) *Style {
	if a == nil && b == nil {
		return nil
	}
	if a == nil {
		return cloneStyle(b)
	}
	if b == nil {
		return cloneStyle(a)
	}
	cp := a.Merge(*b)
	return &cp
}

// cloneStyle deep-copies s so that the clone shares no mutable reference
// (pointer sub-style, map, or slice) with the original. Strings are immutable
// and copied by value in the struct header copy. Unlike calling Merge(Style{}),
// this does not run the full merge machinery (per-field pick, keyframe/property
// /theme resolution) just to duplicate a style.
func cloneStyle(s *Style) *Style {
	if s == nil {
		return nil
	}
	cp := new(Style)
	cloneStyleInto(cp, s)
	return cp
}

func cloneStyleInto(cp, s *Style) {
	*cp = *s
	// Pointer sub-styles: responsive breakpoints, pseudo-states, dark mode, etc.
	if cp.Sm != nil {
		cp.Sm = cloneStyle(cp.Sm)
	}
	if cp.Md != nil {
		cp.Md = cloneStyle(cp.Md)
	}
	if cp.Lg != nil {
		cp.Lg = cloneStyle(cp.Lg)
	}
	if cp.Xl != nil {
		cp.Xl = cloneStyle(cp.Xl)
	}
	if cp.BelowSm != nil {
		cp.BelowSm = cloneStyle(cp.BelowSm)
	}
	if cp.BelowMd != nil {
		cp.BelowMd = cloneStyle(cp.BelowMd)
	}
	if cp.BelowLg != nil {
		cp.BelowLg = cloneStyle(cp.BelowLg)
	}
	if cp.BelowXl != nil {
		cp.BelowXl = cloneStyle(cp.BelowXl)
	}
	if cp.Hover != nil {
		cp.Hover = cloneStyle(cp.Hover)
	}
	if cp.Focus != nil {
		cp.Focus = cloneStyle(cp.Focus)
	}
	if cp.FocusVisible != nil {
		cp.FocusVisible = cloneStyle(cp.FocusVisible)
	}
	if cp.Active != nil {
		cp.Active = cloneStyle(cp.Active)
	}
	if cp.Disabled != nil {
		cp.Disabled = cloneStyle(cp.Disabled)
	}
	if cp.Dark != nil {
		cp.Dark = cloneStyle(cp.Dark)
	}
	if cp.ReducedMotion != nil {
		cp.ReducedMotion = cloneStyle(cp.ReducedMotion)
	}
	if cp.MotionSafe != nil {
		cp.MotionSafe = cloneStyle(cp.MotionSafe)
	}
	if cp.ForcedColors != nil {
		cp.ForcedColors = cloneStyle(cp.ForcedColors)
	}
	if cp.Starting != nil {
		cp.Starting = cloneStyle(cp.Starting)
	}
	if cp.Exit != nil {
		cp.Exit = cloneStyle(cp.Exit)
	}
	if cp.Property != nil {
		p := *cp.Property
		cp.Property = &p
	}
	if cp.Keyframe != nil {
		kf := cloneKeyframes(*cp.Keyframe)
		cp.Keyframe = &kf
	}
	cp.Rules = mergeStyleMap(cp.Rules, nil)
	cp.Themes = mergeStyleMap(cp.Themes, nil)
	cp.Container = mergeStyleMap(cp.Container, nil)
	cp.Supports = mergeStyleMap(cp.Supports, nil)
	if cp.Extra != nil {
		m := make(map[string]string, len(cp.Extra))
		for k, v := range cp.Extra {
			m[k] = v
		}
		cp.Extra = m
	}
	// Slices of rules with interior references.
	if cp.ThemeDefs != nil {
		dst := make([]Theme, len(cp.ThemeDefs))
		for i, th := range cp.ThemeDefs {
			dst[i] = cloneTheme(th)
		}
		cp.ThemeDefs = dst
	}
	if cp.Properties != nil {
		dst := make([]CSSProperty, len(cp.Properties))
		copy(dst, cp.Properties)
		cp.Properties = dst
	}
	if cp.Keyframes != nil {
		dst := make([]Keyframes, len(cp.Keyframes))
		for i, kf := range cp.Keyframes {
			dst[i] = cloneKeyframes(kf)
		}
		cp.Keyframes = dst
	}
}

// cloneKeyframes duplicates a Keyframes value, deep-copying its Steps map and
// each step style so the clone shares nothing mutable with the original.
func cloneKeyframes(kf Keyframes) Keyframes {
	cp := Keyframes{Name: kf.Name}
	if len(kf.Steps) > 0 {
		steps := make(map[string]Style, len(kf.Steps))
		for k, v := range kf.Steps {
			steps[k] = *cloneStyle(&v)
		}
		cp.Steps = steps
	}
	return cp
}

func mergeKeyframes(base, override []Keyframes) []Keyframes {
	merged := make([]Keyframes, 0, len(base)+len(override))
	idxByName := make(map[string]int, len(base)+len(override))
	add := func(kf Keyframes) {
		var stepsCopy map[string]Style
		if len(kf.Steps) > 0 {
			stepsCopy = make(map[string]Style, len(kf.Steps))
			for k, v := range kf.Steps {
				stepsCopy[k] = v.Merge(Style{})
			}
		}
		cp := Keyframes{Name: kf.Name, Steps: stepsCopy}
		if idx, exists := idxByName[kf.Name]; exists {
			merged[idx] = cp
			return
		}
		idxByName[kf.Name] = len(merged)
		merged = append(merged, cp)
	}
	for _, kf := range base {
		add(kf)
	}
	for _, kf := range override {
		add(kf)
	}
	return merged
}

func mergeProperties(base, override []CSSProperty) []CSSProperty {
	merged := make([]CSSProperty, 0, len(base)+len(override))
	idxByName := make(map[string]int, len(base)+len(override))
	add := func(p CSSProperty) {
		if idx, exists := idxByName[p.Name]; exists {
			merged[idx] = p
			return
		}
		idxByName[p.Name] = len(merged)
		merged = append(merged, p)
	}
	for _, p := range base {
		add(p)
	}
	for _, p := range override {
		add(p)
	}
	return merged
}

func cloneTheme(th Theme) Theme {
	th.Vars = maps.Clone(th.Vars)
	th.Keyframes = slices.Clone(th.Keyframes)
	for i, kf := range th.Keyframes {
		th.Keyframes[i] = cloneKeyframes(kf)
	}
	return th
}

func mergeThemes(base, override []Theme) []Theme {
	merged := make([]Theme, 0, len(base)+len(override))
	idxByKey := make(map[string]int, len(base)+len(override))
	add := func(th Theme) {
		key, _, ok := th.selector()
		if !ok {
			key = th.Name
		}
		if idx, exists := idxByKey[key]; exists {
			if len(th.Keyframes) > 0 {
				merged[idx].Keyframes = mergeKeyframes(merged[idx].Keyframes, th.Keyframes)
			}
			if th.InterpolateSize != "" {
				merged[idx].InterpolateSize = th.InterpolateSize
			}
			if len(th.Vars) > 0 {
				if merged[idx].Vars == nil {
					merged[idx].Vars = make(map[string]string, len(th.Vars))
				}
				for k, v := range th.Vars {
					merged[idx].Vars[k] = v
				}
			}
			return
		}
		idxByKey[key] = len(merged)
		merged = append(merged, cloneTheme(th))
	}
	for _, th := range base {
		add(th)
	}
	for _, th := range override {
		add(th)
	}
	return merged
}
