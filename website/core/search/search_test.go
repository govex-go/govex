package search

import (
	"strings"
	"testing"
)

func text(h Hit) (all, marked string) {
	for _, p := range h.Text {
		all += p.Text
		if p.Match {
			marked += p.Text + "|"
		}
	}
	return all, marked
}

func TestFind(t *testing.T) {
	for _, tc := range []struct{ query, href string }{
		{"deployment", "/docs/deployment"},
		{"Getting", "/docs/getting-started"},
		{"mines", "/examples/minesweeper"},
		{"nginx", "/docs/deployment#nginx"},
	} {
		hits := Find(tc.query)
		if len(hits) == 0 || hits[0].Href != tc.href {
			t.Errorf("Find(%q) starts with %+v, want %s", tc.query, hits, tc.href)
		}
		if len(hits) > maxHits {
			t.Errorf("Find(%q) returned %d hits", tc.query, len(hits))
		}
	}
	for _, q := range []string{"", "  ", "zzzqqq", "deployment zzzqqq"} {
		if hits := Find(q); len(hits) != 0 {
			t.Errorf("Find(%q) = %d hits, want none", q, len(hits))
		}
	}
	Find(strings.Repeat("é", 200)) // The limit must not cut a letter in half.
}

func TestExcerpt(t *testing.T) {
	long := strings.Repeat("word ", 60) + "Proxy headers " + strings.Repeat("tail ", 60)
	all, marked := text(Hit{Text: excerpt(long, []string{"proxy", "head"})})
	if marked != "Proxy|head|" {
		t.Errorf("marked %q", marked)
	}
	if len(all) > snippet || !strings.Contains(all, "Proxy headers") {
		t.Errorf("excerpt %q", all)
	}
	if all, _ := text(Hit{Text: excerpt("İstanbul Proxy", []string{"proxy"})}); all != "İstanbul Proxy" {
		t.Errorf("letters that change length: %q", all)
	}
}

func TestEveryHitHasText(t *testing.T) {
	for _, e := range index() {
		if e.title == "" {
			t.Errorf("%s: title %q", e.href, e.title)
		}
		if strings.Contains(e.text, "data-copy") {
			t.Errorf("%s: markup in %q", e.href, e.text)
		}
	}
}

func BenchmarkFind(b *testing.B) {
	for i := 0; i < b.N; i++ {
		Find("websocket proxy")
	}
}
