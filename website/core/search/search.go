// Package search finds sections of the guides and examples for the site's search box.
package search

import (
	"html"
	"regexp"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"website/core/catalog"
	"website/core/guides"
)

// Hit is one search result.
type Hit struct {
	Href  string
	Title string
	Where string // the guide the section is in, or "Example"
	Text  []Part // a line of text around the first match
}

// Part is a run of text that either matches the query or does not.
type Part struct {
	Text  string
	Match bool
}

type entry struct {
	href, title, where, text string
	lowTitle, lowWhere, low  string
}

const (
	maxHits  = 7
	snippet  = 110 // bytes of text shown around a match
	maxQuery = 80
)

var (
	headRE  = regexp.MustCompile(`<h[2-4] id="([^"]+)">(?s:(.*?))</h[2-4]>`)
	codeRE  = regexp.MustCompile(`(?s)<div class="code.*?</pre></div>`)
	tagRE   = regexp.MustCompile(`<[^>]*>`)
	spaceRE = regexp.MustCompile(`\s+`)
	numRE   = regexp.MustCompile(`^\d+\. `)
)

func plain(s string) string {
	s = tagRE.ReplaceAllString(codeRE.ReplaceAllString(s, " "), " ")
	s = spaceRE.ReplaceAllString(html.UnescapeString(s), " ")
	// Inline tags leave a space before the punctuation that follows them.
	return strings.TrimSpace(strings.NewReplacer(" .", ".", " ,", ",", " :", ":", " )", ")", "( ", "(").Replace(s))
}

var index = sync.OnceValue(func() []entry {
	var all []entry
	add := func(href, title, where, text string) {
		all = append(all, entry{href, title, where, text, strings.ToLower(title), strings.ToLower(where), strings.ToLower(text)})
	}
	for _, g := range guides.All() {
		page := "/docs/" + g.Slug
		add(page, g.Title, "Guide", g.Summary)
		body := string(g.Doc.Body)
		heads := headRE.FindAllStringSubmatchIndex(body, -1)
		for i, h := range heads {
			end := len(body)
			if i+1 < len(heads) {
				end = heads[i+1][0]
			}
			title := numRE.ReplaceAllString(plain(body[h[4]:h[5]]), "")
			add(page+"#"+body[h[2]:h[3]], title, g.Title, plain(body[h[1]:end]))
		}
	}
	for _, e := range catalog.All() {
		add("/examples/"+e.Slug, e.Title, "Example", e.Summary)
	}
	return all
})

// Find returns the best sections that contain every word of query.
func Find(query string) []Hit {
	if len(query) > maxQuery {
		query = strings.ToValidUTF8(query[:maxQuery], "")
	}
	words := strings.Fields(strings.ToLower(query))
	if len(words) == 0 {
		return nil
	}
	type scored struct {
		entry
		score int
	}
	var found []scored
	for _, e := range index() {
		total := 0
		for _, w := range words {
			s := score(e, w)
			if s == 0 {
				total = 0
				break
			}
			total += s
		}
		if total > 0 {
			found = append(found, scored{e, total})
		}
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].score > found[j].score })
	if len(found) > maxHits {
		found = found[:maxHits]
	}
	hits := make([]Hit, len(found))
	for i, f := range found {
		hits[i] = Hit{Href: f.href, Title: f.title, Where: f.where, Text: excerpt(f.text, words)}
	}
	return hits
}

func score(e entry, word string) int {
	switch at := strings.Index(e.lowTitle, word); {
	case at == 0 && e.where == "Guide":
		return 12
	case at == 0:
		return 9
	case at > 0:
		return 6
	case strings.Contains(e.lowWhere, word):
		return 3
	case strings.Contains(e.low, word):
		return 1
	}
	return 0
}

// excerpt cuts text around the first match and marks every match in it.
func excerpt(text string, words []string) []Part {
	// Lowering a letter can change its length, and then the offsets would not fit.
	low := strings.ToLower(text)
	if len(low) != len(text) {
		low = text
	}
	first := -1
	for _, w := range words {
		if at := strings.Index(low, w); at >= 0 && (first < 0 || at < first) {
			first = at
		}
	}
	from := 0
	if first > snippet/2 {
		from = first - snippet/3
		if sp := strings.IndexByte(text[from:first], ' '); sp >= 0 {
			from += sp + 1
		}
		for !utf8.RuneStart(text[from]) {
			from++
		}
	}
	to := len(text)
	if from+snippet < to {
		to = from + snippet
		if sp := strings.LastIndexByte(text[from:to], ' '); sp > 0 {
			to = from + sp
		}
		for !utf8.RuneStart(text[to]) {
			to--
		}
	}
	var parts []Part
	put := func(s string, match bool) {
		if s != "" {
			parts = append(parts, Part{s, match})
		}
	}
	for at := from; at < to; {
		next, size := to, 0
		for _, w := range words {
			if i := strings.Index(low[at:to], w); i >= 0 && (at+i < next || at+i == next && len(w) > size) {
				next, size = at+i, len(w)
			}
		}
		put(text[at:next], false)
		put(text[next:next+size], true)
		at = next + size
		if size == 0 {
			break
		}
	}
	return parts
}
