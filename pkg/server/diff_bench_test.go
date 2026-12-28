package server

import (
	"strings"
	"testing"
)

func twoEndPage(n int, mark string) string {
	var b strings.Builder
	b.WriteString("<button>")
	b.WriteString(mark)
	b.WriteString("</button><ul>")
	for i := 0; i < n; i++ {
		b.WriteString(`<li class="row"><span>Item</span></li>`)
	}
	b.WriteString("</ul><footer>")
	b.WriteString(mark)
	b.WriteString("</footer>")
	return b.String()
}

func BenchmarkDiffPageTwoEnds(b *testing.B) {
	prev, next := twoEndPage(1000, "0"), twoEndPage(1000, "1")
	if got := applyParts(prev, diffPage(prev, next)); got != next {
		b.Fatalf("setup rebuild mismatch")
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = diffPage(prev, next)
	}
}
