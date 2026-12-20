package runtime

import (
	"strings"
	"testing"
)

func TestWriteEscapedTrustedHTML(t *testing.T) {
	var b strings.Builder
	_ = WriteEscaped(&b, HTML("<em>ok</em>"))
	_ = WriteEscaped(&b, "<script>")
	if got := b.String(); got != "<em>ok</em>&lt;script&gt;" {
		t.Fatalf("got %q", got)
	}
}

func TestWriteAttrEscapesTrustedHTML(t *testing.T) {
	var b strings.Builder
	_ = WriteAttr(&b, "title", HTML(`"><script>`))
	if got := b.String(); got != ` title="&#34;&gt;&lt;script&gt;"` {
		t.Fatalf("got %q", got)
	}
}

func TestWriteAttrBooleans(t *testing.T) {
	for _, tc := range []struct {
		name string
		val  any
		want string
	}{
		{"disabled", true, ` disabled=""`},
		{"disabled", false, ""},
		{"aria-pressed", false, ` aria-pressed="false"`},
		{"hidden", "until-found", ` hidden="until-found"`},
	} {
		var b strings.Builder
		_ = WriteAttr(&b, tc.name, tc.val)
		if got := b.String(); got != tc.want {
			t.Errorf("%s=%v: got %q, want %q", tc.name, tc.val, got, tc.want)
		}
	}
}

func TestSetCanonicalSanitizesURL(t *testing.T) {
	for _, tc := range []struct {
		name string
		href string
		want string
	}{
		{"https", "https://example.com/docs?a=1&b=2", `<link rel="canonical" href="https://example.com/docs?a=1&amp;b=2" />`},
		{"relative", "/guides/intro", `<link rel="canonical" href="/guides/intro" />`},
		{"javascript", "javascript:alert(1)", ""},
		{"mixed-case-ws", " \tJaVaScRiPt:alert(1)", ""},
		{"vbscript", "vbscript:msgbox(1)", ""},
		{"unsafe-data", "data:text/html,<script>alert(1)</script>", ""},
		{"empty", "   ", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := NewContext()
			ctx.SetCanonical(tc.href)
			if got := ctx.CurrentHeadHTML(); got != tc.want {
				t.Errorf("SetCanonical(%q): got %q, want %q", tc.href, got, tc.want)
			}
		})
	}
}
