package store

import (
	"fmt"

	"github.com/newoxanamerym/GoVex/pkg/flow"
)

const (
	StatusTodo  = "todo"
	StatusDoing = "doing"
	StatusDone  = "done"
)

// Task is a single collaborative card. Status is a plain string so it can flow
// through .gox component props without extra type conversions.
type Task struct {
	ID     string
	Title  string
	Status string
	Author string
}

// BoardState is the shared document broadcast to every subscribed browser tab.
type BoardState struct {
	Tasks     []Task
	NextID    int
	Revision  int
	LastEvent string
}

// BoardActions keeps domain actions isolated from the built-in Ctrl namespace.
type BoardActions struct {
	Add       func(title, author string)
	Rename    func(id, title string)
	Advance   func(id string)
	Remove    func(id string)
	ClearDone func()
	Reset     func()
}

var initialBoard = BoardState{
	Tasks: []Task{
		{ID: "task-1", Title: "Draft the launch checklist", Status: StatusTodo, Author: "Nova"},
		{ID: "task-2", Title: "Try it in two tabs", Status: StatusDoing, Author: "Nova"},
		{ID: "task-3", Title: "Write the first version", Status: StatusDone, Author: "Nova"},
	},
	NextID:    3,
	Revision:  1,
	LastEvent: "Nothing has changed yet",
}

// Board is a shared multi-session flow with a bounded undo/redo stack.
// Every successful Add / Rename / Advance / Remove / ClearDone / Reset records one step,
// so Undo and Redo fan out to every connected tab just like normal writes.
var Board = flow.DefineSharedWithActions("collab-board", initialBoard, func(ctrl flow.Controller[BoardState]) BoardActions {
	return BoardActions{
		Add: func(title, author string) {
			ctrl.Mutate(func(s *BoardState) {
				s.NextID++
				s.Tasks = append(s.Tasks, Task{
					ID:     fmt.Sprintf("task-%d", s.NextID),
					Title:  title,
					Status: StatusTodo,
					Author: author,
				})
				touch(s, fmt.Sprintf("%s added %q", author, title))
			})
		},
		Rename: func(id, title string) {
			ctrl.Mutate(func(s *BoardState) {
				for i := range s.Tasks {
					if s.Tasks[i].ID == id && s.Tasks[i].Title != title {
						s.Tasks[i].Title = title
						touch(s, fmt.Sprintf("Renamed to %q", title))
						return
					}
				}
			})
		},
		Advance: func(id string) {
			ctrl.Mutate(func(s *BoardState) {
				for i := range s.Tasks {
					if s.Tasks[i].ID != id {
						continue
					}
					next := StatusTodo
					switch s.Tasks[i].Status {
					case StatusTodo:
						next = StatusDoing
					case StatusDoing:
						next = StatusDone
					}
					s.Tasks[i].Status = next
					touch(s, fmt.Sprintf("%q moved to %s", s.Tasks[i].Title, StatusLabel(next)))
					return
				}
			})
		},
		Remove: func(id string) {
			ctrl.Mutate(func(s *BoardState) {
				for i := range s.Tasks {
					if s.Tasks[i].ID != id {
						continue
					}
					title := s.Tasks[i].Title
					s.Tasks = append(s.Tasks[:i], s.Tasks[i+1:]...)
					touch(s, fmt.Sprintf("%q deleted", title))
					return
				}
			})
		},
		ClearDone: func() {
			ctrl.Mutate(func(s *BoardState) {
				kept := s.Tasks[:0]
				removed := 0
				for _, task := range s.Tasks {
					if task.Status == StatusDone {
						removed++
						continue
					}
					kept = append(kept, task)
				}
				s.Tasks = kept
				if removed > 0 {
					touch(s, fmt.Sprintf("Finished cards cleared: %d", removed))
				}
			})
		},
		Reset: func() {
			ctrl.Reset()
		},
	}
}).WithHistory(40)

func touch(s *BoardState, event string) {
	s.Revision++
	s.LastEvent = event
}

// StatusLabel returns the human-readable column name for a status.
func StatusLabel(status string) string {
	switch status {
	case StatusDoing:
		return "In progress"
	case StatusDone:
		return "Done"
	default:
		return "Backlog"
	}
}

// TasksByStatus filters a snapshot without mutating the shared flow.
func TasksByStatus(tasks []Task, status string) []Task {
	out := make([]Task, 0, len(tasks))
	for _, task := range tasks {
		if task.Status == status {
			out = append(out, task)
		}
	}
	return out
}

// CountByStatus returns how many tasks currently sit in a column.
func CountByStatus(tasks []Task, status string) int {
	count := 0
	for _, task := range tasks {
		if task.Status == status {
			count++
		}
	}
	return count
}
