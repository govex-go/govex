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
