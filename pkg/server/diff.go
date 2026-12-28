package server

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

// patchPart is one piece of a page: new HTML, or a range of the page the browser
// already has. Ranges count UTF-16 code units, like JavaScript strings. In JSON a
// part is a string or a pair of numbers.
type patchPart struct {
	Text     string
	From, To int // Range to copy when To > From
}

func (p patchPart) MarshalJSON() ([]byte, error) {
	if p.To > p.From {
		return []byte(fmt.Sprintf("[%d,%d]", p.From, p.To)), nil
	}
	return marshalText(p.Text)
}

func (p *patchPart) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '[' {
		var r [2]int
		err := json.Unmarshal(b, &r)
		p.From, p.To = r[0], r[1]
		return err
	}
	return json.Unmarshal(b, &p.Text)
}

// minKeep is the shortest unchanged text worth copying from the old page. A range costs
// about this much to describe.
const minKeep = 24

// diffPage describes next as pieces of prev and new HTML. It compares the page tag by
// tag, so two changes far apart do not send everything between them. The time it takes
// grows with the length of the page, not with its square.
func diffPage(prev, next string) []patchPart {
	start, end := commonEnds(prev, next)
	d := &differ{prev: prev}
	d.copy(0, start)
	a, b := prev[start:len(prev)-end], next[start:len(next)-end]
	d.middle(start, a, b)
	d.copy(len(prev)-end, len(prev))
	return d.parts()
}

// commonEnds returns the lengths of the text prev and next share at the start and at
// the end. Both cut between characters.
func commonEnds(prev, next string) (start, end int) {
	limit := min(len(prev), len(next))
	for start < limit && prev[start] == next[start] {
		start++
	}
	for start > 0 && !(runeStartAt(prev, start) && runeStartAt(next, start)) {
		start--
	}
	for end < limit-start && prev[len(prev)-1-end] == next[len(next)-1-end] {
		end++
	}
	for end > 0 && !utf8.RuneStart(next[len(next)-end]) {
		end--
	}
	return start, end
}

// splitTags cuts s before every '<', so each piece is a tag with the text after it.
// n is tagCount(s).
func splitTags(s string, n int) []string {
	if n == 0 {
		return nil
	}
	out := make([]string, 0, n)
	for s != "" {
		tag, rest := nextTag(s)
		out = append(out, tag)
		s = rest
	}
	return out
}

// tagCount is how many pieces splitTags would return.
func tagCount(s string) int {
	if s == "" {
		return 0
	}
	return 1 + strings.Count(s[1:], "<")
}

// nextTag returns the first piece of a nonempty s and the rest.
func nextTag(s string) (string, string) {
	i := strings.IndexByte(s[1:], '<')
	if i < 0 {
		return s, ""
	}
	return s[:i+1], s[i+1:]
}

type differ struct {
	prev string
	ops  []patchOp
}

type patchOp struct {
	text     string
	from, to int // Bytes of prev to copy when to > from
}

func (d *differ) copy(from, to int) {
	if from == to {
		return
	}
	if n := len(d.ops); n > 0 && d.ops[n-1].to == from && d.ops[n-1].to > d.ops[n-1].from {
		d.ops[n-1].to = to
		return
	}
	d.ops = append(d.ops, patchOp{from: from, to: to})
}

func (d *differ) write(s string) {
	if s != "" {
		d.ops = append(d.ops, patchOp{text: s})
	}
}

// middle compares the pieces a, which start at byte at of prev, with the pieces b.
func (d *differ) middle(at int, sa, sb string) {
	na, nb := tagCount(sa), tagCount(sb)
	if na == nb {
		// The common case: the same elements with other text or attributes.
		for sa != "" {
			a, ra := nextTag(sa)
			b, rb := nextTag(sb)
			d.piece(at, a, b)
			at += len(a)
			sa, sb = ra, rb
		}
		return
	}
	a, b := splitTags(sa, na), splitTags(sb, nb)
	if len(a) == 0 || len(b) == 0 {
		d.write(strings.Join(b, ""))
		return
	}
	// Elements came or went. Pieces that occur once on both sides show what moved where,
	// and the pieces between two of them are compared on their own.
	i, j := 0, 0
	for _, m := range append(anchors(a, b), [2]int{len(a), len(b)}) {
		if m[0] < i || m[1] < j {
			continue // Covered by the run after the last anchor
		}
		d.gap(at, a[i:m[0]], b[j:m[1]])
		for ; i < m[0]; i++ {
			at += len(a[i])
		}
		for j = m[1]; i < len(a) && j < len(b) && a[i] == b[j]; i, j = i+1, j+1 {
			d.copy(at, at+len(a[i]))
			at += len(a[i])
		}
	}
}

// gap compares the pieces between two anchors.
func (d *differ) gap(at int, a, b []string) {
	for len(a) > 0 && len(b) > 0 && a[0] == b[0] {
		d.copy(at, at+len(a[0]))
		at, a, b = at+len(a[0]), a[1:], b[1:]
	}
	same := 0
	for same < len(a) && same < len(b) && a[len(a)-1-same] == b[len(b)-1-same] {
		same++
	}
	tail := a[len(a)-same:]
	a, b = a[:len(a)-same], b[:len(b)-same]
	// Pieces of the same kind are most likely the same elements with other attributes.
	for len(a) > 0 && len(b) > 0 && (len(a) == len(b) || tagName(a[0]) == tagName(b[0])) {
		d.piece(at, a[0], b[0])
		at, a, b = at+len(a[0]), a[1:], b[1:]
	}
	d.write(strings.Join(b, ""))
	for _, s := range a {
		at += len(s)
	}
	for _, s := range tail {
		d.copy(at, at+len(s))
		at += len(s)
	}
}

func tagName(s string) string {
	if i := strings.IndexAny(s, " />"); i > 1 {
		return s[:i]
	}
	if i := strings.IndexByte(s, '>'); i >= 0 {
		return s[:i]
	}
	return s
}

func (d *differ) piece(at int, a, b string) {
	if a == b {
		d.copy(at, at+len(a))
		return
	}
	start, end := commonEnds(a, b)
	d.copy(at, at+start)
	d.write(b[start : len(b)-end])
	d.copy(at+len(a)-end, at+len(a))
}

// anchors pairs the pieces that occur exactly once in a and once in b, keeping the
// longest run that is in the same order on both sides.
func anchors(a, b []string) [][2]int {
	type place struct{ a, b, inA, inB int }
	seen := make(map[string]*place, len(a))
	for i, s := range a {
		if p := seen[s]; p != nil {
			p.inA++
		} else {
			seen[s] = &place{a: i, inA: 1}
		}
	}
	for j, s := range b {
		if p := seen[s]; p != nil {
			p.inB++
			p.b = j
		}
	}
	var pairs [][2]int
	for i, s := range a {
		if p := seen[s]; p.inA == 1 && p.inB == 1 {
			pairs = append(pairs, [2]int{i, p.b})
		}
	}
	// Longest increasing subsequence of the positions in b.
	var tails []int // tails[n] is the pair that ends the best run of length n+1
	before := make([]int, len(pairs))
	for i, p := range pairs {
		n := sort.Search(len(tails), func(k int) bool { return pairs[tails[k]][1] >= p[1] })
		before[i] = -1
		if n > 0 {
			before[i] = tails[n-1]
		}
		if n == len(tails) {
			tails = append(tails, i)
		} else {
			tails[n] = i
		}
	}
	if len(tails) == 0 {
		return nil
	}
	run := make([][2]int, len(tails))
	for i, n := tails[len(tails)-1], len(tails)-1; n >= 0; i, n = before[i], n-1 {
		run[n] = pairs[i]
	}
	return run
}

// parts joins the operations, drops copies too short to be worth it and converts byte
// positions to UTF-16 ones.
func (d *differ) parts() []patchPart {
	var out []patchPart
	var text strings.Builder
	flush := func() {
		if text.Len() > 0 {
			out = append(out, patchPart{Text: text.String()})
			text.Reset()
		}
	}
	at, at16 := 0, 0
	to16 := func(i int) int {
		at16 += utf16Len(d.prev[at:i])
		at = i
		return at16
	}
	for i, op := range d.ops {
		if op.to <= op.from {
			text.WriteString(op.text)
			continue
		}
		if op.to-op.from < minKeep && i > 0 && i < len(d.ops)-1 {
			text.WriteString(d.prev[op.from:op.to])
			continue
		}
		flush()
		out = append(out, patchPart{From: to16(op.from), To: to16(op.to)})
	}
	flush()
	return out
}
