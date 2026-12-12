// Package store keeps notes in a JSON file using only the Go standard library.
//
// Every change is written to a temporary file in the same directory, flushed
// to disk and then renamed over the data file, so a crash or power loss leaves
// either the old file or the new one, never half of each. One mutex serializes
// all reads and writes, because every browser tab runs its handlers on its own
// goroutine.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Note is one saved note.
type Note struct {
	ID      int       `json:"id"`
	Text    string    `json:"text"`
	Created time.Time `json:"created"`
}

// fileFormat is what goes on disk. NextID is saved so that IDs are never
// reused after a restart.
type fileFormat struct {
	NextID int    `json:"next_id"`
	Notes  []Note `json:"notes"`
}

// Store is a notes collection persisted to one JSON file. It is safe for
// concurrent use.
type Store struct {
	mu     sync.Mutex
	path   string
	nextID int
	notes  []Note
}

// Open loads the notes saved at path. A missing file is an empty store; the
// file is created on the first change. A file that cannot be read or parsed is
// an error and is left untouched.
func Open(path string) (*Store, error) {
	s := &Store{path: path, nextID: 1}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	var f fileFormat
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	s.notes = f.Notes
	if f.NextID > s.nextID {
		s.nextID = f.NextID
	}
	for _, n := range s.notes {
		if n.ID >= s.nextID {
			s.nextID = n.ID + 1
		}
	}
	return s, nil
}

var (
	defaultOnce  sync.Once
	defaultStore *Store
	defaultErr   error
)

// Default returns the store shared by every session of the app. It reads the
// file named by the NOTES_FILE environment variable, or notes.json in the
// directory the server was started from.
func Default() (*Store, error) {
	defaultOnce.Do(func() {
		path := os.Getenv("NOTES_FILE")
		if path == "" {
			path = "notes.json"
		}
		defaultStore, defaultErr = Open(path)
	})
	return defaultStore, defaultErr
}

// Path returns the file the store writes to.
func (s *Store) Path() string { return s.path }

// List returns a copy of the notes, oldest first.
func (s *Store) List() []Note {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Note(nil), s.notes...)
}

// Add saves a new note. On error nothing changes, in memory or on disk.
func (s *Store) Add(text string) (Note, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return Note{}, errors.New("note is empty")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	n := Note{ID: s.nextID, Text: text, Created: time.Now().UTC().Truncate(time.Second)}
	notes := append(append([]Note(nil), s.notes...), n)
	if err := s.saveLocked(s.nextID+1, notes); err != nil {
		return Note{}, err
	}
	s.notes = notes
	s.nextID++
	return n, nil
}

// Delete removes the note with the given ID. An unknown ID is not an error.
// On error nothing changes, in memory or on disk.
func (s *Store) Delete(id int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, n := range s.notes {
		if n.ID != id {
			continue
		}
		notes := append(append([]Note(nil), s.notes[:i]...), s.notes[i+1:]...)
		if err := s.saveLocked(s.nextID, notes); err != nil {
			return err
		}
		s.notes = notes
		return nil
	}
	return nil
}

// saveLocked writes the file atomically. The caller holds s.mu.
func (s *Store) saveLocked(nextID int, notes []Note) error {
	if notes == nil {
		notes = []Note{}
	}
	data, err := json.MarshalIndent(fileFormat{NextID: nextID, Notes: notes}, "", "  ")
	if err != nil {
		return fmt.Errorf("encode notes: %w", err)
	}

	dir := filepath.Dir(s.path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(s.path)+".*.tmp")
	if err != nil {
		return fmt.Errorf("save notes: %w", err)
	}
	tmpPath := tmp.Name()
	// Close the handle before renaming: Windows cannot rename an open file.
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		// os.Rename replaces an existing file, on Windows too.
		err = os.Rename(tmpPath, s.path)
	}
	if err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("save notes: %w", err)
	}

	// Flush the directory entry too, so the rename itself survives a power
	// loss. Not every platform can sync a directory (Windows cannot), and the
	// data is already safe on disk, so this is best effort.
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}
