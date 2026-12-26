package runtime

import (
	"errors"
	"io"
	"os"
	"path/filepath"
)

// UploadFile represents a file uploaded via `onUpload={...}` or `onDropFiles={...}`.
// TempPath is automatically removed after the handler returns unless moved via SaveTo.
type UploadFile struct {
	Name     string
	Size     int64
	MIME     string
	TempPath string
}

// Open opens the temporary uploaded file for streaming reads.
func (f UploadFile) Open() (*os.File, error) {
	if f.TempPath == "" {
		return nil, errors.New("upload file has no temp path")
	}
	return os.Open(f.TempPath)
}

// ReadAll reads the entire uploaded file into memory.
func (f UploadFile) ReadAll() ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

// SaveTo moves (or copies across filesystems) the uploaded file to dst, creating parent directories.
func (f UploadFile) SaveTo(dst string) error {
	if f.TempPath == "" {
		return errors.New("upload file has no temp path")
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := os.Rename(f.TempPath, dst); err == nil {
		return nil
	}
	src, err := os.Open(f.TempPath)
	if err != nil {
		return err
	}
	defer src.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, src); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return err
	}
	return out.Close()
}

// Cleanup removes the temporary file if it still exists.
func (f UploadFile) Cleanup() error {
	if f.TempPath == "" {
		return nil
	}
	err := os.Remove(f.TempPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// RegisterUploadHandler registers a typed file-upload handler for the current render pass.
func (c *Context) RegisterUploadHandler(id string, fn func(files []UploadFile)) {
	if c == nil || fn == nil {
		return
	}
	c.mu.Lock()
	if c.UploadHandlers == nil {
		c.UploadHandlers = make(map[string]func(files []UploadFile))
	}
	c.UploadHandlers[id] = fn
	c.mu.Unlock()
}

// DispatchUpload invokes the registered upload handler for id with the uploaded files.
func (c *Context) DispatchUpload(id string, files []UploadFile) bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	fn := c.UploadHandlers[id]
	c.mu.Unlock()
	if fn == nil {
		return false
	}
	fn(files)
	return true
}
