package server

import (
	"bufio"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"strings"
	"unicode"

	goxrt "github.com/govex-go/govex/pkg/runtime"
)

const defaultMaxUploadBytes = 32 << 20 // 32 MiB

// normalizeUploadName strips control characters and both kinds of path
// separators, regardless of the server's operating system. An empty result
// means that the supplied name has no usable basename.
func normalizeUploadName(name string) string {
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, name)
	name = path.Base(strings.ReplaceAll(name, `\`, "/"))
	// Windows drive-relative names can have no slash (for example C:file).
	if len(name) >= 2 && name[1] == ':' && ((name[0] >= 'A' && name[0] <= 'Z') || (name[0] >= 'a' && name[0] <= 'z')) {
		name = name[2:]
	}
	if name == "/" || strings.TrimRight(name, ". ") == "" {
		return ""
	}
	return name
}

func (a *App) handleUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !a.checkSameOrigin(r) {
		http.Error(w, "cross-origin upload forbidden", http.StatusForbidden)
		return
	}

	sidParam := strings.TrimSpace(r.URL.Query().Get("sid"))
	var sess *wsSession
	if sidParam != "" {
		sess = a.lookupWSSession(sidParam)
	}
	maxBytes := a.MaxUploadBytes
	if sess != nil {
		if perSess := sess.rtCtx.MaxUploadBytesLimit(); perSess > 0 {
			maxBytes = perSess
		}
	}
	if maxBytes <= 0 {
		maxBytes = defaultMaxUploadBytes
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)

	mr, err := r.MultipartReader()
	if err != nil {
		log.Printf("gox: upload rejected (sid=%q): invalid multipart: %v", sidParam, err)
		http.Error(w, "invalid multipart upload", http.StatusBadRequest)
		return
	}

	var sid, handlerID string
	meta := make(map[string]string)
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
			log.Printf("gox: upload rejected (sid=%q, limit=%d): %v", sid, maxBytes, err)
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
			val := strings.TrimSpace(string(valBytes))
			switch name {
			case "sid":
				sid = val
			case "id":
				handlerID = val
			default:
				if name != "" {
					meta[name] = val
				}
			}
			continue
		}

		fn = normalizeUploadName(fn)
		if fn == "" {
			_ = part.Close()
			cleanupAll()
			http.Error(w, "invalid upload filename", http.StatusBadRequest)
			return
		}
		// Sniff at most 512 bytes without consuming them from the stream.
		// Peek permits shorter files and preserves the original upload body.
		reader := bufio.NewReaderSize(part, 512)
		prefix, peekErr := reader.Peek(512)
		if peekErr != nil && peekErr != io.EOF {
			_ = part.Close()
			cleanupAll()
			log.Printf("gox: upload rejected (sid=%q, limit=%d): %v", sid, maxBytes, peekErr)
			http.Error(w, "upload failed or exceeds size limit", http.StatusRequestEntityTooLarge)
			return
		}
		sniffedMIME := http.DetectContentType(prefix)

		tmp, err := os.CreateTemp("", "gox-upload-*")
		if err != nil {
			_ = part.Close()
			cleanupAll()
			http.Error(w, "unable to stage upload", http.StatusInternalServerError)
			return
		}
		written, copyErr := io.Copy(tmp, reader)
		closeErr := tmp.Close()
		_ = part.Close()
		if copyErr != nil || closeErr != nil {
			_ = os.Remove(tmp.Name())
			cleanupAll()
			log.Printf("gox: upload rejected (sid=%q, limit=%d): %v", sid, maxBytes, copyErr)
			http.Error(w, "upload write failed or exceeds size limit", http.StatusRequestEntityTooLarge)
			return
		}
		mimeType := strings.TrimSpace(part.Header.Get("Content-Type"))
		if mimeType == "" {
			mimeType = "application/octet-stream"
		}
		files = append(files, goxrt.UploadFile{
			Name:        fn,
			Size:        written,
			MIME:        mimeType,
			SniffedMIME: sniffedMIME,
			TempPath:    tmp.Name(),
		})
	}
	defer cleanupAll()

	if sid == "" {
		sid = sidParam
	}
	if sid == "" || handlerID == "" {
		http.Error(w, "missing upload session or handler id", http.StatusBadRequest)
		return
	}
	if sess == nil {
		sess = a.lookupWSSession(sid)
	}
	if sess == nil {
		http.Error(w, "active session not found", http.StatusNotFound)
		return
	}

	done := make(chan bool, 1)
	queued := sess.rtCtx.Update(func() {
		sess.rtCtx.SetUploadMeta(meta)
		defer sess.rtCtx.SetUploadMeta(nil)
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
