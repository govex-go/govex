package play

import (
	"fmt"

	"github.com/newoxanamerym/GoVex/pkg/flow"
)

const WallRows, WallCols = 12, 20

// Pixels holds an index into Inks for every square.
type Pixels [WallRows][WallCols]int

var Inks = []string{"Blank", "White", "Navy", "Cyan", "Yellow", "Coral"}

// Wall is shared: painting a square re-renders every open tab.
var Wall = flow.DefineShared("pixel-wall", gopher()).
	WithEqual(func(prev, next Pixels) bool { return prev == next })

// Describe says where the keyboard square is, for screen readers.
func Describe(p Pixels, row, col int) string {
	return fmt.Sprintf("Pixel wall. Row %d, column %d is %s. Arrow keys move, Space paints.",
		row+1, col+1, Inks[p[row][col]])
}

func gopher() Pixels {
	ink := map[rune]int{'w': 1, 'k': 2, 'c': 3, 'y': 4}
	var p Pixels
	for r, line := range []string{
		"..cc............cc..",
		".cccccccccccccccccc.",
		"..cccccccccccccccc..",
		"..cwwwwwccccwwwwwc..",
		"..wwwwwwwccwwwwwww..",
		"..wwwkkwwccwwwkkww..",
		"..wwwkkwwkkwwwkkww..",
		"..cwwwwwykkywwwwwc..",
		"..cccccyyyyyyccccc..",
		"..ccccccwwwwcccccc..",
		"..ccccccwwwwcccccc..",
		".cccccccccccccccccc.",
	} {
		for c, ch := range line {
			p[r][c] = ink[ch]
		}
	}
	return p
}
