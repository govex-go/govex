package runtime

import (
	"html"
	"strings"
)

// HeadTag is one managed element emitted into the document <head>. Key is the
// metadata identity used to let a page override a tag from `_app.gox` (for
// example `meta:property:og:title` or `link:rel:canonical`). An empty Key means
// the tag is always appended without overriding any shared tag.
type HeadTag struct {
	Key  string
	HTML string
}

// SetMeta sets (or replaces) a <meta name="..."> tag for the current render.
func (c *Context) SetMeta(name, content string) {
	name = strings.TrimSpace(name)
	if c == nil || name == "" {
		return
	}
	c.upsertHead(HeadTag{
		Key:  "meta:name:" + strings.ToLower(name),
		HTML: `<meta name="` + html.EscapeString(name) + `" content="` + html.EscapeString(content) + `" />`,
	})
}

// SetProperty sets (or replaces) a <meta property="..."> tag, typically an
// OpenGraph property such as "og:title", "og:description", or "og:image".
func (c *Context) SetProperty(property, content string) {
	property = strings.TrimSpace(property)
	if c == nil || property == "" {
		return
	}
	c.upsertHead(HeadTag{
		Key:  "meta:property:" + strings.ToLower(property),
		HTML: `<meta property="` + html.EscapeString(property) + `" content="` + html.EscapeString(content) + `" />`,
	})
}

// SetCanonical sets (or replaces) the <link rel="canonical"> tag for the route.
// Unsafe URL schemes are rejected via sanitizeURL; an empty or unsafe href is ignored.
func (c *Context) SetCanonical(href string) {
	if c == nil {
		return
	}
	safe := strings.TrimSpace(sanitizeURL(href))
	if safe == "" {
		return
	}
	c.upsertHead(HeadTag{
		Key:  "link:rel:canonical",
		HTML: `<link rel="canonical" href="` + html.EscapeString(safe) + `" />`,
	})
}

// SetHeadHTML appends raw <head> elements for the current render. Each element
// is parsed and keyed so it can override a matching tag from `_app.gox` (for
// example a raw <meta property="og:title"> replaces the shared one).
//
// Security: fragment is injected as raw HTML into <head> without sanitization.
// Never pass untrusted user input to SetHeadHTML or SetHead; use SetMeta,
// SetProperty, or SetCanonical for dynamic values instead.
func (c *Context) SetHeadHTML(fragment string) {
	if c == nil || strings.TrimSpace(fragment) == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pageHead = append(c.pageHead, ParseHeadTags(fragment)...)
}

// SetHead is an alias for SetHeadHTML.
func (c *Context) SetHead(fragment string) { c.SetHeadHTML(fragment) }

// CurrentHeadTags returns the page-level head tags recorded during the latest render pass.
func (c *Context) CurrentHeadTags() []HeadTag {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]HeadTag, len(c.pageHead))
	copy(out, c.pageHead)
	return out
}

// CurrentHeadHTML joins the page-level head tags recorded during the latest render pass.
func (c *Context) CurrentHeadHTML() string {
	tags := c.CurrentHeadTags()
	if len(tags) == 0 {
		return ""
	}
	parts := make([]string, 0, len(tags))
	for _, t := range tags {
		parts = append(parts, t.HTML)
	}
	return strings.Join(parts, "\n")
}

func (c *Context) upsertHead(tag HeadTag) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range c.pageHead {
		if tag.Key != "" && c.pageHead[i].Key == tag.Key {
			c.pageHead[i].HTML = tag.HTML
			return
		}
	}
	c.pageHead = append(c.pageHead, tag)
}

// ParseHeadTags splits a raw <head> fragment into top-level elements and keys
// them by metadata identity. It is intentionally small and tolerant: unknown
// or malformed markup is preserved as an unkeyed tag instead of failing.
func ParseHeadTags(fragment string) []HeadTag {
	var tags []HeadTag
	s := fragment
	for i := 0; i < len(s); {
		for i < len(s) && isHeadSpace(s[i]) {
			i++
		}
		if i >= len(s) {
			break
		}
		if strings.HasPrefix(s[i:], "<!--") {
			end := strings.Index(s[i+4:], "-->")
			if end < 0 {
				break
			}
			i += 4 + end + 3
			continue
		}
		if s[i] != '<' {
			next := strings.IndexByte(s[i:], '<')
			if next < 0 {
				break
			}
			i += next
			continue
		}

		start := i
		openEnd := i + 1
		quote := byte(0)
		for openEnd < len(s) {
			ch := s[openEnd]
			if quote != 0 {
				if ch == quote {
					quote = 0
				}
			} else if ch == '"' || ch == '\'' {
				quote = ch
			} else if ch == '>' {
				break
			}
			openEnd++
		}
		if openEnd >= len(s) {
			if raw := strings.TrimSpace(s[start:]); raw != "" {
				tags = append(tags, HeadTag{HTML: raw})
			}
			break
		}

		open := s[start : openEnd+1]
		name, attrs, selfClosing := parseHeadOpenTag(open)
		end := openEnd + 1
		if name != "" && !selfClosing && !isHeadVoidTag(name) {
			if n := headClosingTagEnd(s[end:], name); n >= 0 {
				end += n
			}
		}
		if raw := strings.TrimSpace(s[start:end]); raw != "" {
			tags = append(tags, HeadTag{Key: headTagKey(name, open, attrs), HTML: raw})
		}
		i = end
	}
	return tags
}

// Search the original bytes. Lowercasing the entire fragment can change
// the byte length of text before the closing tag (for example, İstanbul).
func headClosingTagEnd(s, name string) int {
	for offset := 0; offset < len(s); {
		i := strings.Index(s[offset:], "</")
		if i < 0 {
			break
		}
		offset += i + 2
		end := offset + len(name)
		if end >= len(s) {
			break
		}
		if !strings.EqualFold(s[offset:end], name) {
			continue
		}
		// The end tag can have whitespace between its name and '>'.
		for end < len(s) && isHeadSpace(s[end]) {
			end++
		}
		if end < len(s) && s[end] == '>' {
			return end + 1
		}
	}
	return -1
}

func isHeadSpace(ch byte) bool {
	return ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' || ch == '\f'
}

func isHeadVoidTag(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "meta", "link", "base", "basefont", "bgsound":
		return true
	}
	return false
}

func parseHeadOpenTag(open string) (name string, attrs map[string]string, selfClosing bool) {
	body := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(open, "<"), ">"))
	if strings.HasSuffix(body, "/") {
		selfClosing = true
		body = strings.TrimSpace(strings.TrimSuffix(body, "/"))
	}
	i := 0
	for i < len(body) && !isHeadSpace(body[i]) {
		i++
	}
	name = strings.ToLower(body[:i])
	attrs = make(map[string]string)
	for i < len(body) {
		for i < len(body) && isHeadSpace(body[i]) {
			i++
		}
		if i >= len(body) {
			break
		}
		keyStart := i
		for i < len(body) && body[i] != '=' && !isHeadSpace(body[i]) {
			i++
		}
		key := strings.ToLower(body[keyStart:i])
		for i < len(body) && isHeadSpace(body[i]) {
			i++
		}
		if i >= len(body) || body[i] != '=' {
			if key != "" {
				attrs[key] = ""
			}
			continue
		}
		i++
		for i < len(body) && isHeadSpace(body[i]) {
			i++
		}
		var val strings.Builder
		if i < len(body) && (body[i] == '"' || body[i] == '\'') {
			quote := body[i]
			i++
			for i < len(body) && body[i] != quote {
				val.WriteByte(body[i])
				i++
			}
			if i < len(body) {
				i++
			}
		} else {
			for i < len(body) && !isHeadSpace(body[i]) {
				val.WriteByte(body[i])
				i++
			}
		}
		if key != "" {
			attrs[key] = html.UnescapeString(val.String())
		}
	}
	return name, attrs, selfClosing
}

func headTagKey(name, open string, attrs map[string]string) string {
	if name == "" {
		return ""
	}
	switch name {
	case "meta":
		if v := strings.TrimSpace(attrs["property"]); v != "" {
			return "meta:property:" + strings.ToLower(v)
		}
		if v := strings.TrimSpace(attrs["name"]); v != "" {
			return "meta:name:" + strings.ToLower(v)
		}
		if v := strings.TrimSpace(attrs["http-equiv"]); v != "" {
			return "meta:http-equiv:" + strings.ToLower(v)
		}
		if _, ok := attrs["charset"]; ok {
			return "meta:charset"
		}
		return "meta:" + strings.ToLower(open)
	case "link":
		if v := strings.TrimSpace(attrs["rel"]); v != "" {
			return "link:rel:" + strings.Join(strings.Fields(strings.ToLower(v)), " ")
		}
		if v := strings.TrimSpace(attrs["href"]); v != "" {
			return "link:href:" + strings.ToLower(v)
		}
		return "link:" + strings.ToLower(open)
	case "title", "base":
		return name
	case "script", "style":
		return name + ":" + strings.ToLower(open)
	default:
		if v := strings.TrimSpace(attrs["id"]); v != "" {
			return name + ":id:" + strings.ToLower(v)
		}
		return name
	}
}
