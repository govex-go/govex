package router

import (
	"testing"

	goxrt "github.com/govex-go/govex/pkg/runtime"
)

func newMatchTestTree(t testing.TB) *Tree {
	t.Helper()
	tree := NewTree()
	page := func(*goxrt.Context, *Nav, Params) (goxrt.Component, bool) { return nil, false }
	for _, pattern := range []string{
		"/",
		"/projects/new",
		"/projects/{id}",
		"/projects/{id}/edit",
		"/docs/{path...}",
		"/teams/{team}/members/{member}",
		"/deep/{a}/{b}/{c}/{d}/{e}/{f}/edit",
		"/deep/{a}/{b}/{c}/{path...}",
	} {
		if err := tree.Add(pattern, page); err != nil {
			t.Fatal(err)
		}
	}
	if err := tree.Redirect("/home", "/"); err != nil {
		t.Fatal(err)
	}
	return tree
}

func TestTreeMatchBehaviour(t *testing.T) {
	tree := newMatchTestTree(t)

	for _, tc := range []struct {
		path     string
		pattern  string // empty means no match
		redirect string
		params   map[string]string
	}{
		{path: "/", pattern: "/"},
		{path: "", pattern: "/"},
		{path: "/?tab=1#top", pattern: "/"},
		{path: "/projects/new", pattern: "/projects/new"},
		{path: "/projects/new/", pattern: "/projects/new"},
		{path: "projects/new", pattern: "/projects/new"},
		{path: "//projects//new//", pattern: "/projects/new"},
		{path: "/projects/new?x=1#frag", pattern: "/projects/new"},
		{path: "/projects/42", pattern: "/projects/{id}", params: map[string]string{"id": "42"}},
		{path: "/projects/42/", pattern: "/projects/{id}", params: map[string]string{"id": "42"}},
		{path: "/projects/42/edit", pattern: "/projects/{id}/edit", params: map[string]string{"id": "42"}},
		{path: "/projects/42/edit/?q=1", pattern: "/projects/{id}/edit", params: map[string]string{"id": "42"}},
		{path: "/teams/core/members/ann", pattern: "/teams/{team}/members/{member}", params: map[string]string{"team": "core", "member": "ann"}},
		{path: "/docs", pattern: "/docs/{path...}", params: map[string]string{"path": ""}},
		{path: "/docs/", pattern: "/docs/{path...}", params: map[string]string{"path": ""}},
		{path: "/docs/intro", pattern: "/docs/{path...}", params: map[string]string{"path": "intro"}},
		{path: "/docs/routing/radix-tree/", pattern: "/docs/{path...}", params: map[string]string{"path": "routing/radix-tree"}},
		{path: "/docs//a//b", pattern: "/docs/{path...}", params: map[string]string{"path": "a/b"}},
		{
			path: "/deep/1/2/3/4/5/6/edit", pattern: "/deep/{a}/{b}/{c}/{d}/{e}/{f}/edit",
			params: Params{"a": "1", "b": "2", "c": "3", "d": "4", "e": "5", "f": "6"},
		},
		{
			path: "/deep/1/2/3/4/5/6/view", pattern: "/deep/{a}/{b}/{c}/{path...}",
			params: Params{"a": "1", "b": "2", "c": "3", "path": "4/5/6/view"},
		},
		{path: "/home", pattern: "/home", redirect: "/"},
		{path: "/home/", pattern: "/home", redirect: "/"},
		{path: "/does-not-exist"},
		{path: "/projects"},
		{path: "/projects/42/unknown"},
		{path: "/projects/42/edit/extra"},
		{path: "/teams/core/members"},
	} {
		got := tree.Match(tc.path)
		if got.Matched != (tc.pattern != "") || got.Pattern != tc.pattern || got.RedirectTo != tc.redirect {
			t.Errorf("Match(%q): matched=%t pattern=%q redirect=%q, want pattern=%q redirect=%q",
				tc.path, got.Matched, got.Pattern, got.RedirectTo, tc.pattern, tc.redirect)
			continue
		}
		if len(got.Params) != len(tc.params) {
			t.Errorf("Match(%q): params=%v, want %v", tc.path, got.Params, tc.params)
			continue
		}
		for k, want := range tc.params {
			if v, ok := got.Params[k]; !ok || v != want {
				t.Errorf("Match(%q): params[%q]=%q (present=%t), want %q", tc.path, k, v, ok, want)
			}
		}
	}
}

func TestTreeMatchAllocations(t *testing.T) {
	if testing.Short() {
		t.Skip("allocation counts are measured in full test runs only")
	}
	tree := newMatchTestTree(t)

	// The only allocations allowed for a matched dynamic route are those of
	// the returned Params map itself.
	var sink Params
	paramMapAllocs := testing.AllocsPerRun(100, func() {
		m := make(Params, 1)
		m["id"] = "42"
		sink = m
	})
	_ = sink

	for _, tc := range []struct {
		name string
		path string
		max  float64
	}{
		{name: "root", path: "/", max: 0},
		{name: "static", path: "/projects/new", max: 0},
		{name: "static_trailing_slash", path: "/projects/new/", max: 0},
		{name: "static_query", path: "/projects/new?tab=1", max: 0},
		{name: "redirect", path: "/home", max: 0},
		{name: "miss", path: "/does-not-exist", max: 0},
		{name: "miss_after_param_backtrack", path: "/projects/42/unknown", max: 0},
		{name: "parameter", path: "/projects/42/edit", max: paramMapAllocs},
		{name: "catch_all", path: "/docs/routing/radix-tree", max: paramMapAllocs},
		{name: "catch_all_after_deep_backtrack", path: "/deep/1/2/3/4/5/6/view", max: paramMapAllocs},
	} {
		var res MatchResult
		allocs := testing.AllocsPerRun(100, func() {
			res = tree.Match(tc.path)
		})
		_ = res
		if allocs > tc.max {
			t.Errorf("%s: Match(%q) made %v allocations per call, want at most %v", tc.name, tc.path, allocs, tc.max)
		}
	}
}

func TestRejectedCatchAllDoesNotReserveParamName(t *testing.T) {
	tree := NewTree()
	if err := tree.Redirect("/files/{owner}/{path...}/edit", "/"); err == nil {
		t.Fatal("accepted a non-final catch-all")
	}
	if err := tree.Redirect("/files/{id}/edit", "/editor"); err != nil {
		t.Fatalf("rejected route left a parameter behind: %v", err)
	}
	got := tree.Match("/files/42/edit")
	if !got.Matched || got.RedirectTo != "/editor" || got.Params["id"] != "42" {
		t.Fatalf("unexpected match: %+v", got)
	}
}
