package runtime

import (
	"fmt"
	"html"
	"io"
	"reflect"
	"strconv"
	"strings"
)

// HTML is markup that is already safe to send to the browser. `{value}` writes it without escaping,
// so only convert content you produced or sanitized yourself, never raw user input.
type HTML string

// WriteEscaped writes a Go value to w with automatic HTML escaping (anti-XSS).
// Values of type HTML are the one explicit exception and are written as they are.
func WriteEscaped(w io.Writer, val any) error {
	switch v := val.(type) {
	case HTML:
		_, err := io.WriteString(w, string(v))
		return err
	case string:
		_, err := io.WriteString(w, html.EscapeString(v))
		return err
	case int:
		_, err := io.WriteString(w, strconv.Itoa(v))
		return err
	case int64:
		_, err := io.WriteString(w, strconv.FormatInt(v, 10))
		return err
	case bool:
		_, err := io.WriteString(w, strconv.FormatBool(v))
		return err
	case nil:
		return nil
	default:
		_, err := io.WriteString(w, html.EscapeString(fmt.Sprint(v)))
		return err
	}
}

// WriteAttr writes an escaped HTML attribute ` name="val"`. A boolean attribute
// such as disabled is written bare when val is true and left out when it is false.
// URL-bearing attributes (`href`, `src`, `action`, `formaction`) are sanitized to block `javascript:` / `vbscript:` / unsafe `data:` schemes.
func WriteAttr(w io.Writer, name string, val any) error {
	if on, ok := val.(bool); ok && isBooleanAttr(name) {
		if !on {
			return nil
		}
		val = ""
	}
	if isURLAttr(name) {
		val = sanitizeURL(valueToString(val))
	}
	if markup, ok := val.(HTML); ok {
		// Trusted markup is only trusted as an element's content.
		val = string(markup)
	}
	if _, err := io.WriteString(w, " "); err != nil {
		return err
	}
	if _, err := io.WriteString(w, name); err != nil {
		return err
	}
	if _, err := io.WriteString(w, `="`); err != nil {
		return err
	}
	if err := WriteEscaped(w, val); err != nil {
		return err
	}
	_, err := io.WriteString(w, `"`)
	return err
}

// isBooleanAttr reports whether the mere presence of an HTML attribute turns it
// on, so that false has to be written by leaving the attribute out.
func isBooleanAttr(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "allowfullscreen", "async", "autofocus", "autoplay", "checked", "controls",
		"default", "defer", "disabled", "formnovalidate", "hidden", "inert", "ismap",
		"itemscope", "loop", "multiple", "muted", "nomodule", "novalidate", "open",
		"playsinline", "readonly", "required", "reversed", "selected":
		return true
	default:
		return false
	}
}

func isURLAttr(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "href", "src", "action", "formaction":
		return true
	default:
		return false
	}
}

func sanitizeURL(raw string) string {
	var clean strings.Builder
	clean.Grow(len(raw))
	for i := 0; i < len(raw); i++ {
		b := raw[i]
		if b <= 0x20 || b == 0x7f {
			continue
		}
		if b >= 'A' && b <= 'Z' {
			b += 'a' - 'A'
		}
		clean.WriteByte(b)
	}
	inspect := clean.String()
	if inspect == "" {
		return raw
	}

	colonIdx := strings.IndexByte(inspect, ':')
	if colonIdx == -1 {
		return raw
	}
	if slashIdx := strings.IndexAny(inspect, "/?#"); slashIdx != -1 && slashIdx < colonIdx {
		return raw
	}

	switch {
	case strings.HasPrefix(inspect, "http:"),
		strings.HasPrefix(inspect, "https:"),
		strings.HasPrefix(inspect, "mailto:"),
		strings.HasPrefix(inspect, "tel:"):
		return raw
	case strings.HasPrefix(inspect, "data:"):
		for _, prefix := range []string{
			"data:image/png",
			"data:image/jpeg",
			"data:image/jpg",
			"data:image/gif",
			"data:image/webp",
			"data:image/avif",
		} {
			if strings.HasPrefix(inspect, prefix) && len(inspect) > len(prefix) {
				next := inspect[len(prefix)]
				if next == ';' || next == ',' {
					return raw
				}
			}
		}
		return ""
	default:
		return ""
	}
}

func isNilPtr(v any) bool {
	rv := reflect.ValueOf(v)
	return rv.Kind() == reflect.Ptr && rv.IsNil()
}

func valueToString(val any) string {
	if val == nil || isNilPtr(val) {
		return ""
	}
	switch v := val.(type) {
	case string:
		return v
	case fmt.Stringer:
		return v.String()
	default:
		return fmt.Sprint(v)
	}
}
