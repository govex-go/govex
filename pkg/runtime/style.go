package runtime

import (
	"io"
	"strings"
)

// HasStyle reports whether className (or an at-rule key) is already registered on c.
func (c *Context) HasStyle(className string) bool {
	if c == nil || className == "" {
		return false
	}
	c.mu.Lock()
	_, exists := c.styleRules[className]
	c.mu.Unlock()
	return exists
}

// RegisterStyle records a generated CSS rule block for a class name during the active render pass.
func (c *Context) RegisterStyle(className, css string) {
	if c == nil || className == "" || css == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.styleRules == nil {
		c.styleRules = make(map[string]string)
	}
	if _, exists := c.styleRules[className]; !exists {
		c.styleRules[className] = css
		c.styleOrder = append(c.styleOrder, className)
	}
}

// CollectedCSS returns all deduplicated CSS rules registered during the render pass.
func (c *Context) CollectedCSS() string {
	if c == nil {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.styleOrder) == 0 {
		return ""
	}
	var b strings.Builder
	for _, cls := range c.styleOrder {
		b.WriteString(c.styleRules[cls])
	}
	return b.String()
}

// WriteClassAndStyle writes merged HTML class/style attributes for an element.
// When styleVal implements RuleStyle with HasRules(), it registers the compiled CSS class on ctx
// and merges it with any explicit classVal into a single `class="..."` attribute without inline `style`.
//
// Security: when styleVal is a raw string (or non-RuleStyle value), it is HTML-attribute-escaped
// and emitted directly as an inline `style="..."` attribute without CSS property or URL sanitization.
// Never pass untrusted user input as a raw string `style={...}` value; prefer typed `styles.Style`
// values or validate against an allowlist first.
func WriteClassAndStyle(w io.Writer, ctx *Context, classVal, styleVal any) error {
	classStr := strings.TrimSpace(valueToString(classVal))

	styleNonNil := styleVal != nil && !isNilPtr(styleVal)
	if styleNonNil {
		if ctx != nil {
			if cas, ok := styleVal.(ConditionalAtRuleStyle); ok {
				keys, rules := cas.CompileAtRulesIfMissing(ctx.HasStyle)
				for i := 0; i < len(keys) && i < len(rules); i++ {
					ctx.RegisterStyle(keys[i], rules[i])
				}
			} else if ars, ok := styleVal.(AtRuleStyle); ok {
				keys, rules := ars.CompileAtRules()
				for i := 0; i < len(keys) && i < len(rules); i++ {
					ctx.RegisterStyle(keys[i], rules[i])
				}
			}
		}
		if rs, ok := styleVal.(RuleStyle); ok && rs.HasRules() {
			if cls, css := rs.CompileClass(); cls != "" {
				if ctx != nil && css != "" {
					ctx.RegisterStyle(cls, css)
				}
				if classStr == "" {
					return WriteAttr(w, "class", cls)
				}
				if _, err := io.WriteString(w, ` class="`); err != nil {
					return err
				}
				if err := WriteEscaped(w, classStr); err != nil {
					return err
				}
				if _, err := io.WriteString(w, " "); err != nil {
					return err
				}
				if err := WriteEscaped(w, cls); err != nil {
					return err
				}
				_, err := io.WriteString(w, `"`)
				return err
			}
		}
	}

	if classStr != "" {
		if err := WriteAttr(w, "class", classStr); err != nil {
			return err
		}
	}
	if styleNonNil {
		if styleStr := valueToStringNonNil(styleVal); styleStr != "" {
			if err := WriteAttr(w, "style", styleStr); err != nil {
				return err
			}
		}
	}
	return nil
}
