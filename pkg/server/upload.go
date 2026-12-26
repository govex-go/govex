package server

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	goxrt "github.com/govex-go/govex/pkg/runtime"
)

const defaultMaxUploadBytes = 32 << 20 // 32 MiB

func (a *App) handleUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !a.checkSameOrigin(r) {
		http.Error(w, "cross-origin upload forbidden", http.StatusForbidden)
		return
	}

	maxBytes := a.MaxUploadBytes
	if maxBytes <= 0 {
		maxBytes = defaultMaxUploadBytes
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)

	mr, err := r.MultipartReader()
	if err != nil {
		http.Error(w, "invalid multipart upload", http.StatusBadRequest)
		return
	}

	var sid, handlerID string
	var files []goxrt.UploadFile
	cleanupAll := func() {
		for _, f := range files {
			_ = f.Cleanup()
		}
	}

	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			cleanupAll()
			http.Error(w, "upload failed or exceeds size limit", http.StatusRequestEntityTooLarge)
			return
		}
		name := part.FormName()
		fn := part.FileName()
		if fn == "" {
			valBytes, readErr := io.ReadAll(io.LimitReader(part, 4096))
			_ = part.Close()
			if readErr != nil {
				cleanupAll()
				http.Error(w, "invalid upload field", http.StatusBadRequest)
				return
			}
			switch name {
			case "sid":
				sid = strings.TrimSpace(string(valBytes))
			case "id":
				handlerID = strings.TrimSpace(string(valBytes))
			}
			continue
		}

		tmp, err := os.CreateTemp("", "gox-upload-*")
		if err != nil {
			_ = part.Close()
			cleanupAll()
			http.Error(w, "unable to stage upload", http.StatusInternalServerError)
			return
		}
		written, copyErr := io.Copy(tmp, part)
		closeErr := tmp.Close()
		_ = part.Close()
		if copyErr != nil || closeErr != nil {
			_ = os.Remove(tmp.Name())
			cleanupAll()
			http.Error(w, "upload write failed or exceeds size limit", http.StatusRequestEntityTooLarge)
			return
		}
		mimeType := strings.TrimSpace(part.Header.Get("Content-Type"))
		if mimeType == "" {
			mimeType = "application/octet-stream"
		}
		files = append(files, goxrt.UploadFile{
			Name:     filepath.Base(fn),
			Size:     written,
			MIME:     mimeType,
			TempPath: tmp.Name(),
		})
	}
	defer cleanupAll()

	if sid == "" || handlerID == "" {
		http.Error(w, "missing upload session or handler id", http.StatusBadRequest)
		return
	}
	sess := a.lookupWSSession(sid)
	if sess == nil {
		http.Error(w, "active session not found", http.StatusNotFound)
		return
	}

	done := make(chan bool, 1)
	queued := sess.rtCtx.Update(func() {
		done <- sess.rtCtx.DispatchUpload(handlerID, files)
	})
	if !queued {
		http.Error(w, "session unavailable", http.StatusServiceUnavailable)
		return
	}
	ok := <-done
	if !ok {
		http.Error(w, "upload handler not found", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "count": len(files)})
}
