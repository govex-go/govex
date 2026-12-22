package runtime

import (
	"bytes"
	"fmt"
	"math"
	"strconv"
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

type countingWriter struct {
	buf    bytes.Buffer
	writes int
}

func (c *countingWriter) Write(p []byte) (int, error) {
	c.writes++
	return c.buf.Write(p)
}

func TestWriteAttrEdgeCasesAndWriterConsistency(t *testing.T) {
	var nilPtrStr *ptrStringer
	var nilStr *string
	s := "https://example.com/a?x=1&y=2"

	cases := []struct {
		name     string
		attrName string
		val      any
		want     string
	}{
		{"plain-string", "class", "btn primary", ` class="btn primary"`},
		{"escaped-chars", "title", `a & 'b' < c > "d"`, ` title="a &amp; &#39;b&#39; &lt; c &gt; &#34;d&#34;"`},
		{"int", "tabindex", 42, ` tabindex="42"`},
		{"int64", "data-id", int64(-999), ` data-id="-999"`},
		{"bool-non-boolean-attr", "aria-expanded", true, ` aria-expanded="true"`},
		{"bool-upper-ws", " DISABLED ", true, `  DISABLED =""`},
		{"bool-false-upper-ws", " DISABLED ", false, ""},
		{"nil-val", "data-empty", nil, ` data-empty=""`},
		{"val-stringer", "data-s", valStringer{s: `<tag>`}, ` data-s="&lt;tag&gt;"`},
		{"nil-ptr-stringer-non-url", "data-p", nilPtrStr, ` data-p="&lt;nil&gt;"`},
		{"nil-ptr-stringer-url", "href", nilPtrStr, ` href=""`},
		{"nil-str-ptr-url", "href", nilStr, ` href=""`},
		{"str-ptr-url", " HREF ", &s, `  HREF ="https://example.com/a?x=1&amp;y=2"`},
		{"unsafe-url", "href", "javascript:alert(1)", ` href=""`},
		{"srcset-mixed", " SrcSet ", "https://a.com/1.png 1x, javascript:evil 2x", `  SrcSet ="https://a.com/1.png 1x"`},
		{"html-attr", "data-raw", HTML(`"x"`), ` data-raw="&#34;x&#34;"`},
		{"plain-struct", "data-obj", plainStruct{X: 3}, ` data-obj="{3}"`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var bb bytes.Buffer
			if err := WriteAttr(&bb, tc.attrName, tc.val); err != nil {
				t.Fatal(err)
			}
			if got := bb.String(); got != tc.want {
				t.Errorf("bytes.Buffer: got %q, want %q", got, tc.want)
			}

			var sb strings.Builder
			if err := WriteAttr(&sb, tc.attrName, tc.val); err != nil {
				t.Fatal(err)
			}
			if got := sb.String(); got != tc.want {
				t.Errorf("strings.Builder: got %q, want %q", got, tc.want)
			}

			var cw countingWriter
			if err := WriteAttr(&cw, tc.attrName, tc.val); err != nil {
				t.Fatal(err)
			}
			if got := cw.buf.String(); got != tc.want {
				t.Errorf("countingWriter: got %q, want %q", got, tc.want)
			}
			wantWrites := 1
			if tc.want == "" {
				wantWrites = 0
			}
			if cw.writes != wantWrites {
				t.Errorf("countingWriter writes: got %d, want %d", cw.writes, wantWrites)
			}
		})
	}
}

func TestPropsSigMatchesFmtSprintReference(t *testing.T) {
	refPropsSig := func(vals ...any) string {
		if len(vals) == 0 {
			return ""
		}
		var b strings.Builder
		for _, v := range vals {
			s := fmt.Sprint(v)
			b.WriteString(strconv.Itoa(len(s)))
			b.WriteByte(':')
			b.WriteString(s)
		}
		return b.String()
	}

	var nilPtr *ptrStringer
	negZero := math.Copysign(0, -1)
	inputs := [][]any{
		{},
		{"a", "bc"},
		{"ab", "c"},
		{"user", true, false, nil},
		{int(-1), int8(-8), int16(-16), int32(-32), int64(-64)},
		{uint(1), uint8(8), uint16(16), uint32(32), uint64(64)},
		{float32(3.5), float64(3.14159), float64(1e20), float64(1e-10), negZero, math.Inf(1), math.Inf(-1), math.NaN()},
		{HTML("<b>hi</b>"), valStringer{s: "vs"}, &ptrStringer{s: "ps"}, nilPtr, plainStruct{X: 9}, []int{1, 2}},
	}

	for i, vals := range inputs {
		got := PropsSig(vals...)
		want := refPropsSig(vals...)
		if got != want {
			t.Errorf("case %d (%v): got %q, want %q", i, vals, got, want)
		}
	}
}
