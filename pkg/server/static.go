package server

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	goxrt "github.com/newoxanamerym/GoVex/pkg/runtime"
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

// handleComponentsJS serves the components that run in the browser. See
// goxrt.RegisterClient.
func (a *App) handleComponentsJS(w http.ResponseWriter, r *http.Request) {
	script := goxrt.ClientScript()
	if script == "" {
		http.NotFound(w, r)
		return
	}
	sum := sha256.Sum256([]byte(script))
	h := w.Header()
	h.Set("Content-Type", "application/javascript; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	h.Set("ETag", `"`+hex.EncodeToString(sum[:16])+`"`)
	http.ServeContent(w, r, "", time.Time{}, strings.NewReader(script))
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
		if full != base && !strings.HasPrefix(full, base+string(filepath.Separator)) {
			return false
		}
		// os.Stat, os.Open and http.ServeFile all follow symlinks, so the
		// lexical check above is not enough: resolve both paths and check
		// containment again on the real locations.
		realBase, err := filepath.EvalSymlinks(base)
		if err != nil {
			return false
		}
		realFull, err := filepath.EvalSymlinks(full)
		if err != nil {
			return false
		}
		if realFull != realBase && !strings.HasPrefix(realFull, realBase+string(filepath.Separator)) {
			return false
		}
		if info, err := os.Stat(realFull); err == nil && info.Mode().IsRegular() {
			open := func() (io.ReadCloser, error) { return os.Open(realFull) }
			serve := func() {
				// Serve under the requested name so the content type comes
				// from the link the client asked for, not from its target.
				// Keep ServeFile's redirect for */index.html.
				if strings.HasSuffix(r.URL.Path, "/index.html") {
					http.Redirect(w, r, "./", http.StatusMovedPermanently)
					return
				}
				f, err := os.Open(realFull)
				if err != nil {
					http.NotFound(w, r)
					return
				}
				defer f.Close()
				http.ServeContent(w, r, cleaned, info.ModTime(), f)
			}
			a.serveStaticFile(w, r, cleaned, "disk:"+realFull, info, open, serve)
			return true
		}
		return false
	}

	if a.DevMode && serveDisk() {
		return true
	}
	if a.StaticFS != nil {
		if info, err := fs.Stat(a.StaticFS, rel); err == nil && !info.IsDir() {
			open := func() (io.ReadCloser, error) { return a.StaticFS.Open(rel) }
			a.serveStaticFile(w, r, cleaned, "fs:"+rel, info, open, func() { http.ServeFileFS(w, r, a.StaticFS, rel) })
			return true
		}
	}
	return serveDisk()
}

// compressibleStaticExts lists the text asset types that static serving gzips.
var compressibleStaticExts = map[string]bool{
	".css":  true,
	".js":   true,
	".svg":  true,
	".json": true,
	".txt":  true,
}

// maxStaticHashSize caps how large a static file may be for it to be read,
// content-hashed and (for text assets) gzip-encoded with the result kept in
// memory. Larger files are never read up front.
const maxStaticHashSize = 8 << 20

// errStaticChanged reports that a static file changed while it was being read.
var errStaticChanged = errors.New("static file changed while reading")

// staticAsset caches a static file's content-hash ETag and gzip encoding. It
// describes the file only while its size and modification time are unchanged;
// once describes the single build shared by concurrent first requests.
type staticAsset struct {
	size    int64
	modTime time.Time

	once     sync.Once
	err      error
	etag     string
	gzip     []byte // nil unless the file is compressible and gzip makes it smaller
	gzipETag string
}

func (s *staticAsset) matches(info fs.FileInfo) bool {
	return s.size == info.Size() && s.modTime.Equal(info.ModTime())
}

func (s *staticAsset) build(open func() (io.ReadCloser, error), compressible bool) {
	f, err := open()
	if err != nil {
		s.err = err
		return
	}
	defer f.Close()
	hash := sha256.New()
	var data bytes.Buffer
	var dst io.Writer = hash
	if compressible {
		dst = io.MultiWriter(hash, &data)
	}
	n, err := io.Copy(dst, io.LimitReader(f, s.size+1))
	if err != nil {
		s.err = err
		return
	}
	if n != s.size {
		s.err = errStaticChanged
		return
	}
	sum := hash.Sum(nil)
	tag := hex.EncodeToString(sum[:16])
	s.etag = `"` + tag + `"`
	if compressible {
		if gz := gzipBytes(data.Bytes()); len(gz) < data.Len() {
			s.gzip, s.gzipETag = gz, `"`+tag+`-gzip"`
		}
	}
}

// staticAssetFor returns the cached asset for key, building it at most once
// per size/mtime even when requests for the file arrive concurrently.
func (a *App) staticAssetFor(key string, info fs.FileInfo, open func() (io.ReadCloser, error), compressible bool) (*staticAsset, error) {
	fresh := &staticAsset{size: info.Size(), modTime: info.ModTime()}
	v, loaded := a.staticCache.LoadOrStore(key, fresh)
	s := v.(*staticAsset)
	if loaded && !s.matches(info) {
		// The file changed: replace the stale entry unless another request
		// already did so for this same version.
		if a.staticCache.CompareAndSwap(key, v, fresh) {
			s = fresh
		} else if cur, ok := a.staticCache.Load(key); ok && cur.(*staticAsset).matches(info) {
			s = cur.(*staticAsset)
		} else {
			s = fresh // build for this request only
		}
	}
	s.once.Do(func() { s.build(open, compressible) })
	if s.err != nil {
		a.staticCache.CompareAndDelete(key, s)
		return nil, s.err
	}
	return s, nil
}

// staticModTimeETag is a weak validator for files that are not read up front:
// it changes whenever the file's size or modification time does.
func staticModTimeETag(info fs.FileInfo) string {
	return `W/"` + strconv.FormatInt(info.Size(), 16) + "-" + strconv.FormatInt(info.ModTime().UnixNano(), 16) + `"`
}

// serveStaticFile adds ETag, Cache-Control and (for text assets) gzip to a
// static file response. serve is the plain http.ServeFile/ServeFileFS call,
// which answers If-None-Match from the ETag header and keeps handling
// Last-Modified, Range and HEAD.
//
// Only compressible files up to maxStaticHashSize, and files without a
// modification time (such as embed.FS entries) up to that size, are read to
// compute a content-hash ETag. Other files get a weak ETag derived from size
// and modification time, or none when there is no modification time, and are
// served exactly as before.
func (a *App) serveStaticFile(w http.ResponseWriter, r *http.Request, cleaned, key string, info fs.FileInfo, open func() (io.ReadCloser, error), serve func()) {
	h := w.Header()
	if h.Get("Cache-Control") == "" {
		h.Set("Cache-Control", "no-cache")
	}
	ext := strings.ToLower(path.Ext(cleaned))
	compressible := compressibleStaticExts[ext]
	if compressible {
		h.Add("Vary", "Accept-Encoding")
	}
	// An ETag chosen by middleware describes the identity body, so keep it
	// and serve that body.
	if h.Get("ETag") != "" {
		serve()
		return
	}
	small := info.Size() <= maxStaticHashSize
	if !small || (!compressible && !info.ModTime().IsZero()) {
		if !info.ModTime().IsZero() {
			h.Set("ETag", staticModTimeETag(info))
		}
		serve()
		return
	}
	asset, err := a.staticAssetFor(key, info, open, compressible)
	if err != nil {
		serve() // let ServeFile report the error as before
		return
	}
	// Range requests and non-canonical paths keep the identity response.
	if asset.gzip != nil && r.URL.Path == cleaned && r.Header.Get("Range") == "" &&
		h.Get("Content-Encoding") == "" && acceptsGzip(r) {
		ctype := h.Get("Content-Type")
		if ctype == "" {
			ctype = mime.TypeByExtension(ext)
		}
		if ctype != "" {
			h.Set("Content-Type", ctype)
			h.Set("Content-Encoding", "gzip")
			h.Set("ETag", asset.gzipETag)
			http.ServeContent(w, r, cleaned, info.ModTime(), bytes.NewReader(asset.gzip))
			return
		}
	}
	h.Set("ETag", asset.etag)
	serve()
}
