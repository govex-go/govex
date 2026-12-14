package cli

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

type FmtOptions struct {
	Dir   string
	Check bool
}

// NeedsFormattingError reports a file that differs in check mode.
type NeedsFormattingError struct {
	Path string
}

func (e *NeedsFormattingError) Error() string {
	return e.Path + ": needs formatting"
}

func Fmt(opts FmtOptions) error {
	dir := strings.TrimSpace(opts.Dir)
	if dir == "" {
		dir = "."
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}

	info, err := os.Stat(absDir)
	if err != nil {
		return err
	}

	if !info.IsDir() && filepath.Ext(absDir) != ".gox" {
		return errors.New("the file is not a gox")
	}

	if !info.IsDir() {
		return formatFile(absDir, opts.Check)

	}

	return filepath.WalkDir(absDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if d.Name() == ".gox" {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() && filepath.Ext(path) == ".gox" {
			return formatFile(path, opts.Check)
		}
		return nil
	})

}

func formatFile(path string, check bool) error {
	src, err := os.ReadFile(path)
	if err != nil {
		return err
	}

	original := string(src)
	output, err := formatGoX(path, original)
	if err != nil {
		return err
	}
	if output == original {
		return nil
	}
	if check {
		return &NeedsFormattingError{Path: path}
	}
	return os.WriteFile(path, []byte(output), 0o644)
}
