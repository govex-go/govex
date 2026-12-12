package store

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func openTemp(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "notes.json")
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open(%s): %v", path, err)
	}
	return s, path
}

func TestOpenMissingFileStartsEmpty(t *testing.T) {
	s, path := openTemp(t)
	if got := s.List(); len(got) != 0 {
		t.Fatalf("new store has %d notes, want 0", len(got))
	}
	if s.Path() != path {
		t.Fatalf("Path() = %q, want %q", s.Path(), path)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("opening must not create the file before the first write, stat err = %v", err)
	}
}

// A second Open on the same file stands in for a server restart.
func TestNotesSurviveReopen(t *testing.T) {
	s, path := openTemp(t)
	first, err := s.Add("buy milk")
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.Add("call the plumber")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(first.ID); err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	got := reopened.List()
	if len(got) != 1 || got[0].ID != second.ID || got[0].Text != "call the plumber" {
		t.Fatalf("after reopen got %+v, want only note %d", got, second.ID)
	}
	if !got[0].Created.Equal(second.Created) {
		t.Fatalf("created time changed across reopen: %v != %v", got[0].Created, second.Created)
	}

	// IDs keep counting after a restart, so a deleted ID is never reused.
	third, err := reopened.Add("water the plants")
	if err != nil {
		t.Fatal(err)
	}
	if third.ID <= second.ID {
		t.Fatalf("ID %d reused or went backwards after reopen (last was %d)", third.ID, second.ID)
	}
}

func TestListReturnsACopy(t *testing.T) {
	s, _ := openTemp(t)
	if _, err := s.Add("original"); err != nil {
		t.Fatal(err)
	}
	snapshot := s.List()
	snapshot[0].Text = "changed by caller"
	if got := s.List()[0].Text; got != "original" {
		t.Fatalf("List exposed internal state: got %q", got)
	}
}

func TestDeleteUnknownIDIsNoop(t *testing.T) {
	s, path := openTemp(t)
	if err := s.Delete(42); err != nil {
		t.Fatalf("Delete(unknown) = %v, want nil", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("a no-op delete must not write the file, stat err = %v", err)
	}
}

func TestCorruptFileIsReportedAndKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notes.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(path); err == nil {
		t.Fatal("Open on a corrupt file succeeded, want an error")
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "{not json" {
		t.Fatalf("corrupt file was modified: %q, %v", data, err)
	}
}

// A failed write must leave memory as it was, so the page never shows a note
// that is not on disk.
func TestFailedWriteKeepsPreviousState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing-dir", "notes.json")
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if _, err := s.Add("cannot be saved"); err == nil {
		t.Fatal("Add into a missing directory succeeded, want an error")
	}
	if got := s.List(); len(got) != 0 {
		t.Fatalf("failed Add left %d notes in memory, want 0", len(got))
	}
}

// Every browser tab runs its handlers on its own goroutine, so the store is
// hit concurrently. Run with -race.
func TestConcurrentTabs(t *testing.T) {
	s, path := openTemp(t)
	const tabs, perTab = 8, 25

	var wg sync.WaitGroup
	errs := make(chan error, tabs*perTab)
	for tab := 0; tab < tabs; tab++ {
		wg.Add(1)
		go func(tab int) {
			defer wg.Done()
			for i := 0; i < perTab; i++ {
				n, err := s.Add(fmt.Sprintf("tab %d note %d", tab, i))
				if err != nil {
					errs <- err
					return
				}
				_ = s.List()
				if i%5 == 0 {
					if err := s.Delete(n.ID); err != nil {
						errs <- err
						return
					}
				}
			}
		}(tab)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}

	const want = tabs * (perTab - perTab/5)
	if got := len(s.List()); got != want {
		t.Fatalf("in memory: %d notes, want %d", got, want)
	}

	reopened, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	got := reopened.List()
	if len(got) != want {
		t.Fatalf("on disk: %d notes, want %d", len(got), want)
	}
	seen := make(map[int]bool, len(got))
	for _, n := range got {
		if seen[n.ID] {
			t.Fatalf("duplicate ID %d on disk", n.ID)
		}
		seen[n.ID] = true
	}

	// No temporary files are left next to the data file.
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "notes.json" {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("data directory holds %v, want only notes.json", names)
	}
}
