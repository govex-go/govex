package server

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

//go:embed client.js
var clientJS []byte

// clientJSETag, clientJSGzip and clientJSGzipETag are computed once so that
// /_gox/client.js revalidation and compression cost nothing per request.
var (
	clientJSETag     = clientJSHashETag("")
	clientJSGzip     = gzipBytes(clientJS)
	clientJSGzipETag = clientJSHashETag("-gzip")
)

func clientJSHashETag(suffix string) string {
	sum := sha256.Sum256(clientJS)
	return `"` + hex.EncodeToString(sum[:16]) + suffix + `"`
}

func gzipBytes(data []byte) []byte {
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	_, _ = zw.Write(data)
	_ = zw.Close()
	return buf.Bytes()
}

func (a *App) handleClientJS(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "application/javascript; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	h.Add("Vary", "Accept-Encoding")
	body, etag := clientJS, clientJSETag
	if acceptsGzip(r) && h.Get("Content-Encoding") == "" {
		h.Set("Content-Encoding", "gzip")
		body, etag = clientJSGzip, clientJSGzipETag
	}
	h.Set("ETag", etag)
	// ServeContent answers If-None-Match with 304 and handles HEAD and Range.
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(body))
}

func (a *App) tryServeStatic(w http.ResponseWriter, r *http.Request) bool {
	if (r.Method != http.MethodGet && r.Method != http.MethodHead) || r.URL.Path == "/" {
		return false
	}
	if a.StaticFS == nil && a.StaticDir == "" {
		return false
	}
	cleaned := path.Clean("/" + r.URL.Path)
	rel := strings.TrimPrefix(cleaned, "/")
	if rel == "" || rel == "." {
		return false
	}

	serveDisk := func() bool {
		if a.StaticDir == "" {
			return false
		}
		base := filepath.Clean(a.StaticDir)
		full := filepath.Join(base, filepath.FromSlash(rel))
		if full == base || strings.HasPrefix(full, base+string(filepath.Separator)) {
			if info, err := os.Stat(full); err == nil && info.Mode().IsRegular() {
				http.ServeFile(w, r, full)
				return true
			}
		}
		return false
	}

	if a.DevMode && serveDisk() {
		return true
	}
	if a.StaticFS != nil {
		if info, err := fs.Stat(a.StaticFS, rel); err == nil && !info.IsDir() {
			http.ServeFileFS(w, r, a.StaticFS, rel)
			return true
		}
	}
	return serveDisk()
}
