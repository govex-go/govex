package play

import "testing"

func TestMinefield(t *testing.T) {
	for range 50 {
		g := NewGame()
		g.Open(3, 3)
		if g.lost || !g.squares[3][3].open || g.squares[3][3].near != 0 {
			t.Fatal("the first click must open an empty area")
		}
		mines := 0
		for r := range g.squares {
			for c, s := range g.squares[r] {
				if s.mine {
					mines++
					continue
				}
				near := 0
				around(r, c, func(r, c int) {
					if g.squares[r][c].mine {
						near++
					}
				})
				if near != s.near {
					t.Fatalf("square %d,%d counts %d mines, want %d", r, c, s.near, near)
				}
			}
		}
		if mines != mineCount {
			t.Fatalf("%d mines, want %d", mines, mineCount)
		}
		for r := range g.squares {
			for c, s := range g.squares[r] {
				if !s.mine {
					g.Open(r, c)
				}
			}
		}
		if !g.won() || g.lost {
			t.Fatal("opening every safe square must win")
		}
	}
}

func TestFindMatches(t *testing.T) {
	res := FindMatches(`a+`, "baab a")
	if res.Count != 2 || res.Parts[1].Text != "aa" || !res.Parts[1].Match || res.Summary() != "2 matches" {
		t.Errorf("unexpected result %+v", res)
	}
	if res := FindMatches(`(`, "x"); res.Problem == "" || res.Parts[0].Text != "x" {
		t.Errorf("an invalid pattern must be reported and keep the text: %+v", res)
	}
	if res := FindMatches(`x*`, "ab"); res.Count != 0 {
		t.Errorf("empty matches must be skipped: %+v", res)
	}
}

func TestSearchPackages(t *testing.T) {
	if got := SearchPackages("encode json"); len(got) != 1 || got[0].Path != "encoding/json" {
		t.Errorf("got %+v", got)
	}
	if len(SearchPackages("")) != len(Packages) {
		t.Error("an empty query must list everything")
	}
}
