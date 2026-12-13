# GoVex Collaborative Board Example

A real-time multi-session task board built with only the Go standard library and
GoVex itself. Open the app in two browser tabs: adding, editing, moving, deleting, undoing,
and redoing cards fans out to every tab through the same shared flow.

## What it demonstrates

- **`core/store/board.go`**: `flow.DefineSharedWithActions` for a shared board
  (`Data / Ctrl / Actions`) with `flow` actions isolated from built-in controls.
- **Bounded history**: `.WithHistory(40)` enables `Ctrl.Undo()`, `Ctrl.Redo()`,
  `Ctrl.CanUndo()`, and `Ctrl.CanRedo()` for the shared board.
- **Live Undo / Redo buttons** in `core/pages/Board.gox`: availability is driven by
  `Ctrl.CanUndo()` / `Ctrl.CanRedo()`, and a successful step refreshes every
  subscribed session just like any other write.
- **`core/theme/styles.go`**: reusable `styles.Style` definitions, responsive
  `AutoGrid`, hover states, and dark mode kept out of the `.gox` markup.
- **`core/components/Column.gox`**: a reusable board column that binds the same
  shared flow and filters its own cards.

## Run locally

From the GoVex repository root:

```bash
go run ./cmd/govex dev examples/collab-board --port 6545
```

Then open <http://localhost:6545>, duplicate the tab, and collaborate.

## Verify sources

```bash
go run ./cmd/govex check examples/collab-board
```
