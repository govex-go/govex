package play

import (
	"fmt"
	"regexp"
	"strings"
)

type Part struct {
	Text  string
	Match bool
}

type Matches struct {
	Parts   []Part
	Count   int
	Problem string
}

// FindMatches splits text into matched and unmatched parts. Go's regexp runs in linear time, so a
// visitor's pattern cannot stall the server.
func FindMatches(pattern, text string) (res Matches) {
	if len(pattern) > 200 || len(text) > 2000 {
		return Matches{Problem: "That is longer than this example accepts."}
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		msg := strings.TrimPrefix(err.Error(), "error parsing regexp: ")
		return Matches{Problem: "Not a valid pattern: " + msg, Parts: []Part{{Text: text}}}
	}
	end := 0
	for _, at := range re.FindAllStringIndex(text, -1) {
		if at[0] == at[1] {
			continue
		}
		res.Parts = append(res.Parts, Part{Text: text[end:at[0]]}, Part{text[at[0]:at[1]], true})
		end = at[1]
		res.Count++
	}
	res.Parts = append(res.Parts, Part{Text: text[end:]})
	return res
}

func (m Matches) Class() string {
	if m.Problem != "" {
		return "hint bad"
	}
	if m.Count > 0 {
		return "hint good"
	}
	return "hint"
}

func (m Matches) Summary() string {
	switch {
	case m.Problem != "":
		return m.Problem
	case m.Count == 1:
		return "1 match"
	}
	return fmt.Sprintf("%d matches", m.Count)
}
