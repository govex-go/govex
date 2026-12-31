package runtime

import "testing"

func TestParseHeadTagsKeepsUnicodeTextAndClosingTags(t *testing.T) {
	for _, first := range []string{
		"<title>İstanbul</TITLE>",
		"<script>const unit = 'K';</script>",
		"<style>/* Ⱥ */</STYLE>",
	} {
		const next = `<meta name="description" content="next">`
		got := ParseHeadTags(first + next)
		if len(got) != 2 || got[0].HTML != first || got[1].HTML != next || got[1].Key != "meta:name:description" {
			t.Errorf("ParseHeadTags(%q) = %#v", first+next, got)
		}
	}
}

func TestParseHeadTagsKeepsWhitespaceInEndTags(t *testing.T) {
	for _, first := range []string{
		"<title>News</TITLE >",
		"<style>body { color: red }</style\t\n\f>",
		"<script>const s = '</scripted>';</script  >",
	} {
		const next = "<title>Next</title>"
		got := ParseHeadTags(first + next)
		if len(got) != 2 || got[0].HTML != first || got[1].HTML != next {
			t.Errorf("ParseHeadTags(%q) = %#v", first+next, got)
		}
	}
}
