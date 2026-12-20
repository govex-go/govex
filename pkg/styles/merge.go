package styles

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
		GridCols:       pick(s.GridCols, override.GridCols),

		GridTemplateColumns: pick(s.GridTemplateColumns, override.GridTemplateColumns),
		GridTemplateRows:    pick(s.GridTemplateRows, override.GridTemplateRows),
		GridColumn:          pick(s.GridColumn, override.GridColumn),
		GridRow:             pick(s.GridRow, override.GridRow),
		GridAutoFlow:        pick(s.GridAutoFlow, override.GridAutoFlow),
		Width:               pick(s.Width, override.Width),
		Height:              pick(s.Height, override.Height),
		MinWidth:            pick(s.MinWidth, override.MinWidth),
		MaxWidth:            pick(s.MaxWidth, override.MaxWidth),
		MinHeight:           pick(s.MinHeight, override.MinHeight),
		MaxHeight:           pick(s.MaxHeight, override.MaxHeight),
		Position:            pick(s.Position, override.Position),
		Inset:               pick(s.Inset, override.Inset),
		Top:                 pick(s.Top, override.Top),
		Right:               pick(s.Right, override.Right),
		Bottom:              pick(s.Bottom, override.Bottom),
		Left:                pick(s.Left, override.Left),
		ZIndex:              pick(s.ZIndex, override.ZIndex),
		Overflow:            pick(s.Overflow, override.Overflow),
		OverflowX:           pick(s.OverflowX, override.OverflowX),
		OverflowY:           pick(s.OverflowY, override.OverflowY),
		BoxSizing:           pick(s.BoxSizing, override.BoxSizing),
		ObjectFit:           pick(s.ObjectFit, override.ObjectFit),
		AspectRatio:         pick(s.AspectRatio, override.AspectRatio),
		Margin:              pick(s.Margin, override.Margin),
		MarginTop:           pick(s.MarginTop, override.MarginTop),
		MarginRight:         pick(s.MarginRight, override.MarginRight),
		MarginBottom:        pick(s.MarginBottom, override.MarginBottom),
		MarginLeft:          pick(s.MarginLeft, override.MarginLeft),
		Padding:             pick(s.Padding, override.Padding),
		PaddingTop:          pick(s.PaddingTop, override.PaddingTop),
		PaddingRight:        pick(s.PaddingRight, override.PaddingRight),
		PaddingBottom:       pick(s.PaddingBottom, override.PaddingBottom),
		PaddingLeft:         pick(s.PaddingLeft, override.PaddingLeft),
		Bg:                  pick(s.Bg, override.Bg),
		Color:               pick(s.Color, override.Color),
		Border:              pick(s.Border, override.Border),
		BorderTop:           pick(s.BorderTop, override.BorderTop),
		BorderRight:         pick(s.BorderRight, override.BorderRight),
		BorderBottom:        pick(s.BorderBottom, override.BorderBottom),
		BorderLeft:          pick(s.BorderLeft, override.BorderLeft),
		BorderColor:         pick(s.BorderColor, override.BorderColor),
		BorderCollapse:      pick(s.BorderCollapse, override.BorderCollapse),
		Radius:              pick(s.Radius, override.Radius),
		Shadow:              pick(s.Shadow, override.Shadow),
		BackdropFilter:      pick(s.BackdropFilter, override.BackdropFilter),
		MixBlendMode:        pick(s.MixBlendMode, override.MixBlendMode),
		Opacity:             pick(s.Opacity, override.Opacity),
		Content:             pick(s.Content, override.Content),
		Cursor:              pick(s.Cursor, override.Cursor),
		PointerEvents:       pick(s.PointerEvents, override.PointerEvents),
		Visibility:          pick(s.Visibility, override.Visibility),
		UserSelect:          pick(s.UserSelect, override.UserSelect),
		Outline:             pick(s.Outline, override.Outline),
		OutlineColor:        pick(s.OutlineColor, override.OutlineColor),
		OutlineOffset:       pick(s.OutlineOffset, override.OutlineOffset),
		Resize:              pick(s.Resize, override.Resize),
		Appearance:          pick(s.Appearance, override.Appearance),
		AccentColor:         pick(s.AccentColor, override.AccentColor),
		ListStyle:           pick(s.ListStyle, override.ListStyle),
		Transform:           pick(s.Transform, override.Transform),
		Transition:          pick(s.Transition, override.Transition),
		Animation:           pick(s.Animation, override.Animation),
		FontFamily:          pick(s.FontFamily, override.FontFamily),
		FontSize:            pick(s.FontSize, override.FontSize),
		FontWeight:          pick(s.FontWeight, override.FontWeight),
		FontStyle:           pick(s.FontStyle, override.FontStyle),
		FontVariantNumeric:  pick(s.FontVariantNumeric, override.FontVariantNumeric),
		TextAlign:           pick(s.TextAlign, override.TextAlign),
		TextDecoration:      pick(s.TextDecoration, override.TextDecoration),
		TextUnderlineOffset: pick(s.TextUnderlineOffset, override.TextUnderlineOffset),
		TextTransform:       pick(s.TextTransform, override.TextTransform),
		TextShadow:          pick(s.TextShadow, override.TextShadow),
		WhiteSpace:          pick(s.WhiteSpace, override.WhiteSpace),
		TextOverflow:        pick(s.TextOverflow, override.TextOverflow),
		OverflowWrap:        pick(s.OverflowWrap, override.OverflowWrap),
		WordBreak:           pick(s.WordBreak, override.WordBreak),
		LineHeight:          pick(s.LineHeight, override.LineHeight),
		LetterSpacing:       pick(s.LetterSpacing, override.LetterSpacing),
		VerticalAlign:       pick(s.VerticalAlign, override.VerticalAlign),
		ClipPath:            pick(s.ClipPath, override.ClipPath),
		ContainerType:       pick(s.ContainerType, override.ContainerType),
		ContainerName:       pick(s.ContainerName, override.ContainerName),
		Sm:                  mergeStylePtr(s.Sm, override.Sm),
		Md:                  mergeStylePtr(s.Md, override.Md),
		Lg:                  mergeStylePtr(s.Lg, override.Lg),
		Xl:                  mergeStylePtr(s.Xl, override.Xl),
		Hover:               mergeStylePtr(s.Hover, override.Hover),
		Focus:               mergeStylePtr(s.Focus, override.Focus),
		FocusVisible:        mergeStylePtr(s.FocusVisible, override.FocusVisible),
		Active:              mergeStylePtr(s.Active, override.Active),
		Disabled:            mergeStylePtr(s.Disabled, override.Disabled),
		Dark:                mergeStylePtr(s.Dark, override.Dark),
		ReducedMotion:       mergeStylePtr(s.ReducedMotion, override.ReducedMotion),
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
	if len(s.Rules) > 0 || len(override.Rules) > 0 {
		out.Rules = make(map[string]*Style, len(s.Rules)+len(override.Rules))
		for k, v := range s.Rules {
			out.Rules[k] = mergeStylePtr(v, nil)
		}
		for k, v := range override.Rules {
			out.Rules[k] = mergeStylePtr(out.Rules[k], v)
		}
	}
	if len(s.Container) > 0 || len(override.Container) > 0 {
		out.Container = make(map[string]*Style, len(s.Container)+len(override.Container))
		for k, v := range s.Container {
			out.Container[k] = mergeStylePtr(v, nil)
		}
		for k, v := range override.Container {
			out.Container[k] = mergeStylePtr(out.Container[k], v)
		}
	}
	if len(s.Extra) > 0 || len(override.Extra) > 0 {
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

func mergeStylePtr(a, b *Style) *Style {
	if a == nil && b == nil {
		return nil
	}
	if a == nil {
		cp := b.Merge(Style{})
		return &cp
	}
	if b == nil {
		cp := a.Merge(Style{})
		return &cp
	}
	cp := a.Merge(*b)
	return &cp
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
