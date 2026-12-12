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
