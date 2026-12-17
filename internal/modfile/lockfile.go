package modfile

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const LockFileName = "_mod.lock"

// LockedPackage records the pinned source, version, commit, and integrity hash for an installed package.
type LockedPackage struct {
	Source     string `json:"source"`
	Subpath    string `json:"subpath,omitempty"`
	Version    string `json:"version"`
	Commit     string `json:"commit,omitempty"`
	Integrity  string `json:"integrity"`
	Path       string `json:"path"`
	Transitive bool   `json:"transitive,omitempty"`
}

// LockFile represents the _mod.lock manifest at the root of a GoVex project.
type LockFile struct {
	Version  int                      `json:"version"`
	Packages map[string]LockedPackage `json:"packages"`
}

// LoadLock reads _mod.lock from dir, returning an empty initialized LockFile if it does not exist.
func LoadLock(dir string) (*LockFile, error) {
	path := filepath.Join(dir, LockFileName)
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return &LockFile{
				Version:  1,
				Packages: make(map[string]LockedPackage),
			}, nil
		}
		return nil, fmt.Errorf("modfile: read %s: %w", path, err)
	}
	var lf LockFile
	if err := json.Unmarshal(data, &lf); err != nil {
		return nil, fmt.Errorf("modfile: parse %s: %w", path, err)
	}
	if lf.Version == 0 {
		lf.Version = 1
	}
	if lf.Packages == nil {
		lf.Packages = make(map[string]LockedPackage)
	}
	return &lf, nil
}

// SaveLock writes lf to _mod.lock in dir as deterministic, indented JSON.
func SaveLock(dir string, lf *LockFile) error {
	if lf == nil {
		return fmt.Errorf("modfile: nil lockfile")
	}
	if lf.Version == 0 {
		lf.Version = 1
	}
	if lf.Packages == nil {
		lf.Packages = make(map[string]LockedPackage)
	}
	data, err := json.MarshalIndent(lf, "", "  ")
	if err != nil {
		return fmt.Errorf("modfile: marshal %s: %w", LockFileName, err)
	}
	data = append(data, '\n')
	path := filepath.Join(dir, LockFileName)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("modfile: write %s: %w", path, err)
	}
	return nil
}
