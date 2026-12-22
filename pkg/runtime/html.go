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
// URL-bearing attributes (`href`, `src`, `xlink:href`, `action`, `formaction`, `poster`, `data`, `cite`, `srcset`) are sanitized to block `javascript:` / `vbscript:` / unsafe `data:` schemes.
func WriteAttr(w io.Writer, name string, val any) error {
	if on, ok := val.(bool); ok && isBooleanAttr(name) {
		if !on {
			return nil
		}
		val = ""
	}
	if strings.EqualFold(strings.TrimSpace(name), "srcset") {
		val = sanitizeSrcset(valueToString(val))
	} else if isURLAttr(name) {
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
	case "href", "src", "xlink:href", "action", "formaction", "poster", "data", "cite":
		return true
	default:
		return false
	}
}

func sanitizeSrcset(raw string) string {
	if raw == "" {
		return raw
	}
	parts := strings.Split(raw, ",")
	kept := make([]string, 0, len(parts))
	for _, part := range parts {
		candidate := strings.TrimSpace(part)
		if candidate == "" {
			continue
		}
		urlPart := candidate
		desc := ""
		if idx := strings.IndexAny(candidate, " \t\n\r"); idx != -1 {
			urlPart = candidate[:idx]
			desc = strings.TrimSpace(candidate[idx:])
		}
		safe := sanitizeURL(urlPart)
		if safe == "" {
			continue
		}
		if desc != "" {
			kept = append(kept, safe+" "+desc)
		} else {
			kept = append(kept, safe)
		}
	}
	return strings.Join(kept, ", ")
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

// isNilPtr reports whether v is nil or a typed nil pointer without calling
// reflect.ValueOf for common types or non-pointer values (such as value-receiver
// fmt.Stringer structs).
func isNilPtr(v any) bool {
	if v == nil {
		return true
	}
	switch p := v.(type) {
	case string, HTML, bool,
		int, int8, int16, int32, int64,
		uint, uint8, uint16, uint32, uint64, uintptr,
		float32, float64:
		return false
	case *string:
		return p == nil
	case *bool:
		return p == nil
	case *int:
		return p == nil
	case *int64:
		return p == nil
	case *float64:
		return p == nil
	case *Context:
		return p == nil
	}
	if reflect.TypeOf(v).Kind() != reflect.Ptr {
		return false
	}
	return reflect.ValueOf(v).IsNil()
}

// valueToString converts common values directly without reflect.ValueOf boxing,
// falling back to reflect only for arbitrary pointer types when needed.
func valueToString(val any) string {
	if val == nil {
		return ""
	}
	switch v := val.(type) {
	case string:
		return v
	case HTML:
		return string(v)
	case bool:
		return strconv.FormatBool(v)
	case int:
		return strconv.Itoa(v)
	case int8:
		return strconv.FormatInt(int64(v), 10)
	case int16:
		return strconv.FormatInt(int64(v), 10)
	case int32:
		return strconv.FormatInt(int64(v), 10)
	case int64:
		return strconv.FormatInt(v, 10)
	case uint:
		return strconv.FormatUint(uint64(v), 10)
	case uint8:
		return strconv.FormatUint(uint64(v), 10)
	case uint16:
		return strconv.FormatUint(uint64(v), 10)
	case uint32:
		return strconv.FormatUint(uint64(v), 10)
	case uint64:
		return strconv.FormatUint(v, 10)
	case float32:
		return strconv.FormatFloat(float64(v), 'f', -1, 32)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case *string:
		if v == nil {
			return ""
		}
		return *v
	}
	if isNilPtr(val) {
		return ""
	}
	if s, ok := val.(fmt.Stringer); ok {
		return s.String()
	}
	return fmt.Sprint(val)
}

// valueToStringNonNil converts a value that the caller has already verified is
// non-nil and not a typed nil pointer, avoiding a redundant isNilPtr check.
func valueToStringNonNil(val any) string {
	switch v := val.(type) {
	case string:
		return v
	case HTML:
		return string(v)
	case bool:
		return strconv.FormatBool(v)
	case int:
		return strconv.Itoa(v)
	case int8:
		return strconv.FormatInt(int64(v), 10)
	case int16:
		return strconv.FormatInt(int64(v), 10)
	case int32:
		return strconv.FormatInt(int64(v), 10)
	case int64:
		return strconv.FormatInt(v, 10)
	case uint:
		return strconv.FormatUint(uint64(v), 10)
	case uint8:
		return strconv.FormatUint(uint64(v), 10)
	case uint16:
		return strconv.FormatUint(uint64(v), 10)
	case uint32:
		return strconv.FormatUint(uint64(v), 10)
	case uint64:
		return strconv.FormatUint(v, 10)
	case float32:
		return strconv.FormatFloat(float64(v), 'f', -1, 32)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case *string:
		return *v
	case fmt.Stringer:
		return v.String()
	default:
		return fmt.Sprint(val)
	}
}
