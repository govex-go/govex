package play

import (
	"bytes"
	"context"
	"encoding/base64"
	"image/png"
	"strings"
	"testing"
	"time"
)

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

func TestSheet(t *testing.T) {
	s := Receipt()
	if got, _ := s.Show("D6"); got != "554.6" {
		t.Errorf("total = %q", got)
	}
	s = s.With("B2", "100")
	if got, _ := s.Show("D6"); got != "486.16" {
		t.Errorf("total after a new price = %q", got)
	}
	for formula, want := range map[string]string{
		"=1 + 2*3": "7", "=-(4-1)": "-3", "=d2": "200",
		"=A1": "A1 is text", "=1/0": "divides by 0", "=2 *": "unfinished", "=C5": "loops back", `=os.Exit(1)`: "not supported",
	} {
		if got, _ := s.With("C5", formula).Show("C5"); got != want {
			t.Errorf("%s = %q, want %q", formula, got, want)
		}
	}
}

func TestWorkThrough(t *testing.T) {
	var last []Job
	WorkThrough(context.Background(), 16, func(now []Job) { last = now })
	for i, job := range last {
		if job != Done {
			t.Fatalf("job %d is %s", i, job)
		}
	}
	if len(last) != JobCount {
		t.Fatalf("%d jobs", len(last))
	}

	ctx, leave := context.WithCancel(context.Background())
	leave()
	if took := WorkThrough(ctx, 1, func([]Job) {}); took > 2*time.Second {
		t.Fatalf("kept working for %s after the visitor left", took)
	}
}

func TestDraw(t *testing.T) {
	v := WholeSet
	for range maxDepth + 3 {
		v = v.Into(19)
	}
	if v.Depth != maxDepth {
		t.Fatalf("depth %d", v.Depth)
	}
	p := Draw(WholeSet)
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(p.Src, "data:image/png;base64,"))
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil || img.Bounds().Dx() != fractalWidth {
		t.Fatalf("%v, %v", img, err)
	}
}
