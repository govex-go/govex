package play

import "github.com/newoxanamerym/GoVex/pkg/flow"

var Columns = []string{"To do", "Doing", "Done"}

type Card struct {
	Title  string
	Column int
}

type Cards struct{ List []Card }

// In returns the cards of one column.
func (b Cards) In(column int) (in []Card) {
	for _, c := range b.List {
		if c.Column == column {
			in = append(in, c)
		}
	}
	return in
}

type BoardActions struct{ Move func(title string, by int) }

// Board lives as long as the browser session and remembers 20 steps.
var Board = flow.DefineWithActions("undo-board", Cards{List: []Card{
	{"Write the schema", 2},
	{"Review the API", 1},
	{"Add a health check", 0},
	{"Load test", 0},
}}, func(ctrl flow.Controller[Cards]) BoardActions {
	return BoardActions{Move: func(title string, by int) {
		ctrl.Mutate(func(b *Cards) {
			for i := range b.List {
				if to := b.List[i].Column + by; b.List[i].Title == title && to >= 0 && to < len(Columns) {
					b.List[i].Column = to
				}
			}
		})
	}}
}).WithHistory(20)
