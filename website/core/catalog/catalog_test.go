package catalog

import (
	"os"
	"testing"

	"website/core/guides"
)

func TestExamples(t *testing.T) {
	seen := map[string]bool{}
	for _, e := range All() {
		if seen[e.Slug] {
			t.Errorf("duplicate slug %q", e.Slug)
		}
		seen[e.Slug] = true
		if _, _, _, ok := guides.Find(e.Guide); !ok {
			t.Errorf("%s: unknown guide %q", e.Slug, e.Guide)
		}
		if len(e.Files) == 0 || e.Files[0].Lines < 5 {
			t.Errorf("%s: no source", e.Slug)
		}
		if _, err := os.Stat("../../public/icons/" + e.Icon + ".svg"); err != nil {
			t.Errorf("%s: %v", e.Slug, err)
		}
	}
}

func TestTopicsCoverEveryExample(t *testing.T) {
	total := 0
	for _, topic := range Topics() {
		if n := len(ByTopic(topic.Name)); n != topic.Count {
			t.Errorf("%s: %d examples, counted %d", topic.Name, n, topic.Count)
		}
		total += topic.Count
	}
	if total != len(All()) {
		t.Errorf("topics cover %d of %d examples", total, len(All()))
	}
}

func TestFindWrapsAround(t *testing.T) {
	all := All()
	_, prev, _, _ := Find(all[0].Slug)
	_, _, next, _ := Find(all[len(all)-1].Slug)
	if prev.Slug != all[len(all)-1].Slug || next.Slug != all[0].Slug {
		t.Fatalf("got prev %q, next %q", prev.Slug, next.Slug)
	}
}
