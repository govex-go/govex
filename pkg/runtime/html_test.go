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

type valStringer struct{ s string }

func (v valStringer) String() string { return v.s }

type ptrStringer struct{ s string }

func (p *ptrStringer) String() string { return p.s }

type plainStruct struct{ X int }

func TestIsNilPtrAndValueToStringEdgeCases(t *testing.T) {
	str := "hello"
	var nilStr *string
	var nilPtrStr *ptrStringer
	var nilValStr *valStringer
	nonNilPtrStr := &ptrStringer{s: "ptr-val"}

	for _, tc := range []struct {
		name    string
		val     any
		wantNil bool
		wantStr string
	}{
		{"untyped-nil", nil, true, ""},
		{"nil-string-ptr", nilStr, true, ""},
		{"non-nil-string-ptr", &str, false, "hello"},
		{"html", HTML("<b>x</b>"), false, "<b>x</b>"},
		{"val-stringer", valStringer{s: "color:red"}, false, "color:red"},
		{"nil-val-stringer-ptr", nilValStr, true, ""},
		{"nil-ptr-stringer", nilPtrStr, true, ""},
		{"non-nil-ptr-stringer", nonNilPtrStr, false, "ptr-val"},
		{"plain-struct", plainStruct{X: 7}, false, "{7}"},
		{"nil-slice", []int(nil), false, "[]"},
		{"nil-map", map[string]int(nil), false, "map[]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := isNilPtr(tc.val); got != tc.wantNil {
				t.Errorf("isNilPtr(%T): got %v, want %v", tc.val, got, tc.wantNil)
			}
			if got := valueToString(tc.val); got != tc.wantStr {
				t.Errorf("valueToString(%T): got %q, want %q", tc.val, got, tc.wantStr)
			}
		})
	}
}

func TestWriteClassAndStyleEdgeCases(t *testing.T) {
	var nilPtrStr *ptrStringer
	for _, tc := range []struct {
		name     string
		classVal any
		styleVal any
		want     string
	}{
		{"inline-val-stringer", "card", valStringer{s: "color:red"}, ` class="card" style="color:red"`},
		{"nil-ptr-stringer", "card", nilPtrStr, ` class="card"`},
		{"non-nil-ptr-stringer", "card", &ptrStringer{s: "margin:0"}, ` class="card" style="margin:0"`},
		{"empty-both", nil, nilPtrStr, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var b strings.Builder
			if err := WriteClassAndStyle(&b, NewContext(), tc.classVal, tc.styleVal); err != nil {
				t.Fatal(err)
			}
			if got := b.String(); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}
