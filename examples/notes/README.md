# GoVex Notes Example

A small notes app whose notes survive a server restart. The storage is a plain
Go package that uses only the standard library, so GoVex itself stays free of
dependencies.

## What it demonstrates

- **`core/store/store.go`**: an atomic JSON file store. Each change is written
  to a temporary file in the same directory, flushed with `fsync`, and renamed
  over `notes.json`, so a crash leaves the old file or the new one, never a
  half-written mix. The next note ID is saved too, so IDs are not reused after a
  restart.
- **Safe with many tabs**: every browser tab runs its handlers on its own
  goroutine, and all of them share one store. A `sync.Mutex` serializes reads
  and writes. `core/store/store_test.go` hits the store from several goroutines
  and is meant to run with `-race`.
- **No half-saved state**: if a write fails, the store keeps its previous
  notes and the page shows the error instead of a note that is not on disk.
- **`core/App.gox`**: the component calls the store like any other Go package
  imported through `go.mod`.

Other tabs see new notes when they press "Show changes from other tabs" or
reload. To push changes to every tab as they happen, combine the store with a
shared flow, as in [`examples/collab-board`](../collab-board).

## Run locally

From the GoVex repository root:

```bash
go run ./cmd/govex dev examples/notes --port 6546
```

Open <http://localhost:6546>, add a few notes, stop the server and start it
again: the notes are still there.

Notes are saved to `notes.json` in the directory the server runs in: the
project directory (`examples/notes`) under `govex dev`, or the current directory
for a built binary. Set `NOTES_FILE` to use another file:

```bash
NOTES_FILE=/var/lib/notes/notes.json go run ./cmd/govex dev examples/notes
```

## Test and build

```bash
cd examples/notes && go test -race ./...    # store tests
go run ./cmd/govex check examples/notes     # from the repository root
go run ./cmd/govex build examples/notes -o /tmp/notes-app
```
