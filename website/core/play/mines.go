package play

import (
	"fmt"
	"math/rand/v2"
)

const MineRows, MineCols, mineCount = 8, 12, 14

type square struct {
	mine, open, flag bool
	near             int
}

// Minefield stays on the server. The browser only ever receives opened squares.
type Minefield struct {
	squares       [MineRows][MineCols]square
	started, lost bool
	opened, flags int
}

func NewGame() *Minefield { return &Minefield{} }

func (g *Minefield) won() bool  { return g.opened == MineRows*MineCols-mineCount }
func (g *Minefield) over() bool { return g.lost || g.won() }

// around calls fn for the neighbours of a square that are on the board.
func around(r, c int, fn func(r, c int)) {
	for y := max(r-1, 0); y <= min(r+1, MineRows-1); y++ {
		for x := max(c-1, 0); x <= min(c+1, MineCols-1); x++ {
			if y != r || x != c {
				fn(y, x)
			}
		}
	}
}

// lay places the mines after the first click, so that click is always safe.
func (g *Minefield) lay(r, c int) {
	g.started = true
	for placed := 0; placed < mineCount; {
		y, x := rand.IntN(MineRows), rand.IntN(MineCols)
		if g.squares[y][x].mine || max(y-r, r-y) <= 1 && max(x-c, c-x) <= 1 {
			continue
		}
		g.squares[y][x].mine = true
		around(y, x, func(y, x int) { g.squares[y][x].near++ })
		placed++
	}
}

func (g *Minefield) Open(r, c int) {
	if !g.started {
		g.lay(r, c)
	}
	s := &g.squares[r][c]
	if g.over() || s.open || s.flag {
		return
	}
	if s.mine {
		g.lost = true
		return
	}
	s.open = true
	g.opened++
	if s.near == 0 {
		around(r, c, g.Open)
	}
}

func (g *Minefield) Flag(r, c int) {
	s := &g.squares[r][c]
	if g.over() || s.open {
		return
	}
	s.flag = !s.flag
	if s.flag {
		g.flags++
	} else {
		g.flags--
	}
}

func (g *Minefield) Status() string {
	switch {
	case g.lost:
		return "That was a mine."
	case g.won():
		return "Cleared. Well played."
	}
	return fmt.Sprintf("%d mines, %d flags", mineCount, g.flags)
}

// Look names the state of a square. It is both the CSS class and the spoken label.
func (g *Minefield) Look(r, c int) string {
	s := g.squares[r][c]
	switch {
	case g.over() && s.mine:
		return "bomb"
	case s.open:
		return "open"
	case s.flag:
		return "flag"
	}
	return "closed"
}

// Class adds the number to an open square's look, so each number has its colour.
func (g *Minefield) Class(r, c int) string {
	look := g.Look(r, c)
	if look == "open" {
		look += fmt.Sprintf(" near-%d", g.squares[r][c].near)
	}
	return "mine " + look
}

func (g *Minefield) Label(r, c int) string {
	if s := g.squares[r][c]; s.open && s.near > 0 {
		return fmt.Sprint(s.near)
	}
	return ""
}
