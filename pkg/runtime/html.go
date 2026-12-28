package runtime

import (
	"bytes"
	"fmt"
	"html"
	"io"
	"reflect"
	"strconv"
	"strings"
	"sync"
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

var attrBufPool = sync.Pool{
	New: func() any {
		b := make([]byte, 0, 128)
		return &b
	},
}

// WriteAttr writes an escaped HTML attribute ` name="val"`. A boolean attribute
// such as disabled is written bare when val is true and left out when it is false.
// An empty string omits an aria-* attribute; false still renders as "false".
// URL-bearing attributes (`href`, `src`, `xlink:href`, `action`, `formaction`, `poster`, `data`, `cite`, `srcset`) are sanitized to block `javascript:` / `vbscript:` / unsafe `data:` schemes.
func WriteAttr(w io.Writer, name string, val any) error {
	norm := normalizeAttrName(name)
	if on, ok := val.(bool); ok && isBooleanAttrLower(norm) {
		if !on {
			return nil
		}
		val = ""
	}
	if norm == "srcset" {
		val = sanitizeSrcset(valueToString(val))
	} else if isURLAttrLower(norm) {
		val = sanitizeURL(valueToString(val))
	}
	if markup, ok := val.(HTML); ok {
		// Trusted markup is only trusted as an element's content.
		val = string(markup)
	}
	if s, ok := val.(string); ok {
		if s == "" && strings.HasPrefix(norm, "aria-") {
			return nil
		}
		return writeAttrString(w, name, s)
	}
	switch dst := w.(type) {
	case *bytes.Buffer:
		dst.WriteByte(' ')
		dst.WriteString(name)
		dst.WriteString(`="`)
		writeAttrValToBuffer(dst, val)
		dst.WriteByte('"')
		return nil
	case *strings.Builder:
		dst.WriteByte(' ')
		dst.WriteString(name)
		dst.WriteString(`="`)
		writeAttrValToBuilder(dst, val)
		dst.WriteByte('"')
		return nil
	}
	bp := attrBufPool.Get().(*[]byte)
	buf := (*bp)[:0]
	buf = append(buf, ' ')
	buf = append(buf, name...)
	buf = append(buf, '=', '"')
	buf = appendAttrVal(buf, val)
	buf = append(buf, '"')
	_, err := w.Write(buf)
	if cap(buf) <= 4096 {
		*bp = buf[:0]
		attrBufPool.Put(bp)
	}
	return err
}

func writeAttrString(w io.Writer, name, val string) error {
	switch dst := w.(type) {
	case *bytes.Buffer:
		dst.WriteByte(' ')
		dst.WriteString(name)
		dst.WriteString(`="`)
		writeHTMLEscapedToBuffer(dst, val)
		dst.WriteByte('"')
		return nil
	case *strings.Builder:
		dst.WriteByte(' ')
		dst.WriteString(name)
		dst.WriteString(`="`)
		writeHTMLEscapedToBuilder(dst, val)
		dst.WriteByte('"')
		return nil
	}
	bp := attrBufPool.Get().(*[]byte)
	buf := (*bp)[:0]
	buf = append(buf, ' ')
	buf = append(buf, name...)
	buf = append(buf, '=', '"')
	buf = appendHTMLEscaped(buf, val)
	buf = append(buf, '"')
	_, err := w.Write(buf)
	if cap(buf) <= 4096 {
		*bp = buf[:0]
		attrBufPool.Put(bp)
	}
	return err
}

func writeMergedClassAttr(w io.Writer, classStr, cls string) error {
	switch dst := w.(type) {
	case *bytes.Buffer:
		dst.WriteString(` class="`)
		writeHTMLEscapedToBuffer(dst, classStr)
		dst.WriteByte(' ')
		writeHTMLEscapedToBuffer(dst, cls)
		dst.WriteByte('"')
		return nil
	case *strings.Builder:
		dst.WriteString(` class="`)
		writeHTMLEscapedToBuilder(dst, classStr)
		dst.WriteByte(' ')
		writeHTMLEscapedToBuilder(dst, cls)
		dst.WriteByte('"')
		return nil
	}
	bp := attrBufPool.Get().(*[]byte)
	buf := (*bp)[:0]
	buf = append(buf, ` class="`...)
	buf = appendHTMLEscaped(buf, classStr)
	buf = append(buf, ' ')
	buf = appendHTMLEscaped(buf, cls)
	buf = append(buf, '"')
	_, err := w.Write(buf)
	if cap(buf) <= 4096 {
		*bp = buf[:0]
		attrBufPool.Put(bp)
	}
	return err
}

func appendAttrVal(buf []byte, val any) []byte {
	switch v := val.(type) {
	case string:
		return appendHTMLEscaped(buf, v)
	case int:
		return strconv.AppendInt(buf, int64(v), 10)
	case int64:
		return strconv.AppendInt(buf, v, 10)
	case bool:
		return strconv.AppendBool(buf, v)
	case nil:
		return buf
	default:
		return appendHTMLEscaped(buf, fmt.Sprint(v))
	}
}

func writeAttrValToBuffer(dst *bytes.Buffer, val any) {
	var numBuf [24]byte
	switch v := val.(type) {
	case string:
		writeHTMLEscapedToBuffer(dst, v)
	case int:
		dst.Write(strconv.AppendInt(numBuf[:0], int64(v), 10))
	case int64:
		dst.Write(strconv.AppendInt(numBuf[:0], v, 10))
	case bool:
		dst.Write(strconv.AppendBool(numBuf[:0], v))
	case nil:
	default:
		writeHTMLEscapedToBuffer(dst, fmt.Sprint(v))
	}
}

func writeAttrValToBuilder(dst *strings.Builder, val any) {
	var numBuf [24]byte
	switch v := val.(type) {
	case string:
		writeHTMLEscapedToBuilder(dst, v)
	case int:
		dst.Write(strconv.AppendInt(numBuf[:0], int64(v), 10))
	case int64:
		dst.Write(strconv.AppendInt(numBuf[:0], v, 10))
	case bool:
		dst.Write(strconv.AppendBool(numBuf[:0], v))
	case nil:
	default:
		writeHTMLEscapedToBuilder(dst, fmt.Sprint(v))
	}
}

func appendHTMLEscaped(dst []byte, s string) []byte {
	last := 0
	for i := 0; i < len(s); i++ {
		var esc string
		switch s[i] {
		case '&':
			esc = "&amp;"
		case '\'':
			esc = "&#39;"
		case '<':
			esc = "&lt;"
		case '>':
			esc = "&gt;"
		case '"':
			esc = "&#34;"
		default:
			continue
		}
		dst = append(dst, s[last:i]...)
		dst = append(dst, esc...)
		last = i + 1
	}
	return append(dst, s[last:]...)
}

func writeHTMLEscapedToBuffer(dst *bytes.Buffer, s string) {
	last := 0
	for i := 0; i < len(s); i++ {
		var esc string
		switch s[i] {
		case '&':
			esc = "&amp;"
		case '\'':
			esc = "&#39;"
		case '<':
			esc = "&lt;"
		case '>':
			esc = "&gt;"
		case '"':
			esc = "&#34;"
		default:
			continue
		}
		dst.WriteString(s[last:i])
		dst.WriteString(esc)
		last = i + 1
	}
	dst.WriteString(s[last:])
}

func writeHTMLEscapedToBuilder(dst *strings.Builder, s string) {
	last := 0
	for i := 0; i < len(s); i++ {
		var esc string
		switch s[i] {
		case '&':
			esc = "&amp;"
		case '\'':
			esc = "&#39;"
		case '<':
			esc = "&lt;"
		case '>':
			esc = "&gt;"
		case '"':
			esc = "&#34;"
		default:
			continue
		}
		dst.WriteString(s[last:i])
		dst.WriteString(esc)
		last = i + 1
	}
	dst.WriteString(s[last:])
}

// normalizeAttrName trims whitespace and lowercases ASCII attribute names,
// avoiding allocations when name is already trimmed and lowercase.
func normalizeAttrName(name string) string {
	trimmed := strings.TrimSpace(name)
	for i := 0; i < len(trimmed); i++ {
		if b := trimmed[i]; (b >= 'A' && b <= 'Z') || b >= 0x80 {
			return strings.ToLower(trimmed)
		}
	}
	return trimmed
}

// isBooleanAttr reports whether the mere presence of an HTML attribute turns it
// on, so that false has to be written by leaving the attribute out.
func isBooleanAttr(name string) bool {
	return isBooleanAttrLower(normalizeAttrName(name))
}

func isBooleanAttrLower(norm string) bool {
	switch norm {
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
	return isURLAttrLower(normalizeAttrName(name))
}

func isURLAttrLower(norm string) bool {
	switch norm {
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
