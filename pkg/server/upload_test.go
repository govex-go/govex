package server

import (
	"bytes"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"path/filepath"
	"testing"
	"time"

	goxrt "github.com/govex-go/govex/pkg/runtime"
)

func TestHandleUploadDispatchesAndCleansTempFiles(t *testing.T) {
	app := New("test", func(ctx *goxrt.Context) goxrt.Component { return nil })

	var gotName string
	var gotContent []byte
	var gotTempPath string
	savedPath := filepath.Join(t.TempDir(), "saved.txt")

	rtCtx := goxrt.NewContext()
	rtCtx.RegisterUploadHandler("u1", func(files []goxrt.UploadFile) {
		if len(files) != 1 {
			return
		}
		gotName = files[0].Name
		gotTempPath = files[0].TempPath
		gotContent, _ = files[0].ReadAll()
		_ = files[0].SaveTo(savedPath)
	})
	sess := &wsSession{id: "tab-123", app: app, rtCtx: rtCtx}
	if !app.registerWSSession(sess) {
		t.Fatal("registerWSSession failed")
	}
	defer app.unregisterWSSession(sess)

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("sid", "tab-123")
	_ = mw.WriteField("id", "u1")
	fw, err := mw.CreateFormFile("files", "../../evil/hello.txt")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write([]byte("hello govex upload"))
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "http://localhost/_gox/upload", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Origin", "http://localhost")
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("POST /_gox/upload status = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
	if gotName != "hello.txt" {
		t.Fatalf("sanitized filename = %q, want %q", gotName, "hello.txt")
	}
	if string(gotContent) != "hello govex upload" {
		t.Fatalf("uploaded content = %q", string(gotContent))
	}
	saved, err := os.ReadFile(savedPath)
	if err != nil || string(saved) != "hello govex upload" {
		t.Fatalf("SaveTo failed: %v %q", err, string(saved))
	}
	if _, err := os.Stat(gotTempPath); !os.IsNotExist(err) {
		t.Fatalf("expected temp file %q to be moved/cleaned up", gotTempPath)
	}

	// Cross-origin POST must be rejected with 403.
	badReq := httptest.NewRequest(http.MethodPost, "http://localhost/_gox/upload", &body)
	badReq.Header.Set("Content-Type", mw.FormDataContentType())
	badReq.Header.Set("Origin", "https://evil.example")
	badRec := httptest.NewRecorder()
	app.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin upload status = %d, want 403", badRec.Code)
	}
}

// Test uploads through the real HTTP handler rather than sanitizing an isolated
// string, since multipart's FileName also handles the current OS's paths.
func TestHandleUploadNormalizesNames(t *testing.T) {
	for _, tc := range []struct {
		name string
		want string
	}{
		{"../../hello.txt", "hello.txt"},
		{`C:\fakepath\hello.txt`, "hello.txt"},
		{`..\..\evil\hello.txt`, "hello.txt"},
		{"hello\t.txt", "hello.txt"},
		{"..", ""},
		{`C:hello.txt`, "hello.txt"},
		{".. ", ""},
		{".\t.", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := New("test", func(ctx *goxrt.Context) goxrt.Component { return nil })
			ctx := goxrt.NewContext()
			var got []goxrt.UploadFile
			ctx.RegisterUploadHandler("u1", func(files []goxrt.UploadFile) { got = files })
			sess := &wsSession{id: "tab-123", app: app, rtCtx: ctx}
			if !app.registerWSSession(sess) {
				t.Fatal("registerWSSession failed")
			}
			defer app.unregisterWSSession(sess)

			rec := sendNamedUpload(t, app, tc.name, "text/plain", []byte("test"))
			if tc.want == "" {
				if rec.Code != http.StatusBadRequest || len(got) != 0 {
					t.Fatalf("invalid name: status=%d files=%v", rec.Code, got)
				}
			} else if rec.Code != http.StatusOK || len(got) != 1 || got[0].Name != tc.want {
				t.Fatalf("status=%d files=%v, want one file named %q", rec.Code, got, tc.want)
			}
		})
	}
}

func sendNamedUpload(t *testing.T, app *App, name, declaredMIME string, content []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	if err := mw.WriteField("sid", "tab-123"); err != nil {
		t.Fatal(err)
	}
	if err := mw.WriteField("id", "u1"); err != nil {
		t.Fatal(err)
	}
	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition", mime.FormatMediaType("form-data", map[string]string{"name": "files", "filename": name}))
	header.Set("Content-Type", declaredMIME)
	fw, err := mw.CreatePart(header)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "http://localhost/_gox/upload", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Origin", "http://localhost")
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	return rec
}

func TestHandleUploadSniffsContentWithoutLosingBytes(t *testing.T) {
	for _, tc := range []struct {
		name     string
		declared string
		content  []byte
		want     string
	}{
		{"spoofed.png", "image/png", bytes.Repeat([]byte("plain text\n"), 100), "text/plain; charset=utf-8"},
		{"real.png", "application/octet-stream", []byte("\x89PNG\r\n\x1a\n"), "image/png"},
		{"short.txt", "text/plain", []byte("x"), "text/plain; charset=utf-8"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := New("test", func(ctx *goxrt.Context) goxrt.Component { return nil })
			ctx := goxrt.NewContext()
			var file goxrt.UploadFile
			var data []byte
			var readErr error
			ctx.RegisterUploadHandler("u1", func(files []goxrt.UploadFile) {
				if len(files) == 1 {
					file = files[0]
					data, readErr = file.ReadAll()
				}
			})
			sess := &wsSession{id: "tab-123", app: app, rtCtx: ctx}
			if !app.registerWSSession(sess) {
				t.Fatal("registerWSSession failed")
			}
			defer app.unregisterWSSession(sess)

			rec := sendNamedUpload(t, app, tc.name, tc.declared, tc.content)
			if rec.Code != http.StatusOK || file.MIME != tc.declared || file.SniffedMIME != tc.want {
				t.Fatalf("status=%d declared=%q sniffed=%q, want declared=%q sniffed=%q", rec.Code, file.MIME, file.SniffedMIME, tc.declared, tc.want)
			}
			if readErr != nil || file.Size != int64(len(tc.content)) || !bytes.Equal(data, tc.content) {
				t.Fatalf("uploaded content did not round-trip: size=%d err=%v", file.Size, readErr)
			}
			if _, err := os.Stat(file.TempPath); !os.IsNotExist(err) {
				t.Fatalf("expected temp file cleaned up, got %v", err)
			}
		})
	}
}

// uploadPart is one part of a multipart body, a plain field when file is false.
type uploadPart struct {
	name, value string
	file        bool
}

func postUploadParts(t *testing.T, app *App, target string, parts []uploadPart) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for _, p := range parts {
		var w io.Writer
		var err error
		if p.file {
			w, err = mw.CreateFormFile("files", p.name)
		} else {
			w, err = mw.CreateFormField(p.name)
		}
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, p.value); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, target, &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Origin", "http://localhost")
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	return rec
}

// newUploadSession registers the session "tab-123" after one finished render that
// left the upload handler "u1". It returns the files of the last upload.
func newUploadSession(t *testing.T, app *App) (*wsSession, *[]goxrt.UploadFile) {
	t.Helper()
	var got []goxrt.UploadFile
	ctx := goxrt.NewContext()
	ctx.BeginRender()
	ctx.RegisterUploadHandler("u1", func(files []goxrt.UploadFile) { got = files })
	ctx.EndRender()
	sess := &wsSession{id: "tab-123", app: app, rtCtx: ctx}
	if !app.registerWSSession(sess) {
		t.Fatal("registerWSSession failed")
	}
	t.Cleanup(func() { app.unregisterWSSession(sess) })
	return sess, &got
}

// A file that cannot be staged answers 500, so pointing the temp directory at a
// path that does not exist shows whether a request got as far as the disk.
func breakTempDir(t *testing.T) {
	t.Helper()
	missing := filepath.Join(t.TempDir(), "missing")
	for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(key, missing)
	}
}

func TestHandleUploadRejectsBeforeStaging(t *testing.T) {
	const base = "http://localhost/_gox/upload"
	sid := uploadPart{name: "sid", value: "tab-123"}
	id := uploadPart{name: "id", value: "u1"}
	file := uploadPart{name: "a.txt", value: "data", file: true}

	for _, tc := range []struct {
		name   string
		target string
		parts  []uploadPart
		want   int
	}{
		{"unknown sid in the URL", base + "?sid=nobody", []uploadPart{sid, id, file}, http.StatusNotFound},
		{"unknown sid field", base, []uploadPart{{name: "sid", value: "nobody"}, id, file}, http.StatusNotFound},
		{"unknown handler", base + "?sid=tab-123", []uploadPart{sid, {name: "id", value: "nope"}, file}, http.StatusNotFound},
		{"no sid", base, []uploadPart{id, file}, http.StatusBadRequest},
		{"no handler id", base + "?sid=tab-123", []uploadPart{sid, file}, http.StatusBadRequest},
		{"fields after the file", base, []uploadPart{file, sid, id}, http.StatusBadRequest},
		// The control: a request that passes the checks does reach the disk.
		{"valid", base + "?sid=tab-123", []uploadPart{sid, id, file}, http.StatusInternalServerError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := New("test", func(ctx *goxrt.Context) goxrt.Component { return nil })
			_, got := newUploadSession(t, app)
			breakTempDir(t)
			rec := postUploadParts(t, app, tc.target, tc.parts)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d (%s)", rec.Code, tc.want, rec.Body.String())
			}
			if len(*got) != 0 {
				t.Fatalf("handler ran with %v", *got)
			}
		})
	}
}

// unreadBody fails the test when the handler reads from it.
type unreadBody struct{ t *testing.T }

func (b unreadBody) Read([]byte) (int, error) {
	b.t.Error("the request body was read")
	return 0, io.EOF
}

func TestHandleUploadUnknownSessionLeavesBodyUnread(t *testing.T) {
	app := New("test", func(ctx *goxrt.Context) goxrt.Component { return nil })
	req := httptest.NewRequest(http.MethodPost, "http://localhost/_gox/upload?sid=nobody", unreadBody{t})
	req.Header.Set("Content-Type", "multipart/form-data; boundary=b")
	req.Header.Set("Origin", "http://localhost")
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 (%s)", rec.Code, rec.Body.String())
	}
}

// BeginRender empties the handler map, so an upload that arrives during a render is
// staged, and the dispatch, which the session runs after that render, decides.
func TestHandleUploadDuringRender(t *testing.T) {
	app := New("test", func(ctx *goxrt.Context) goxrt.Component { return nil })
	sess, _ := newUploadSession(t, app)
	var got []goxrt.UploadFile
	sess.rtCtx.BeginRender()
	sess.rtCtx.OnUpdate = func(fn func()) bool {
		sess.rtCtx.RegisterUploadHandler("u1", func(files []goxrt.UploadFile) { got = files })
		sess.rtCtx.EndRender()
		fn()
		return true
	}
	rec := postUploadParts(t, app, "http://localhost/_gox/upload?sid=tab-123", []uploadPart{
		{name: "id", value: "u1"}, {name: "a.txt", value: "data", file: true},
	})
	if rec.Code != http.StatusOK || len(got) != 1 {
		t.Fatalf("status = %d with %d files, want 200 with 1", rec.Code, len(got))
	}
}

// Another upload's handler holds renderMu while it runs. The check must not wait for it.
func TestHandleUploadStagesBehindSlowHandler(t *testing.T) {
	app := New("test", func(ctx *goxrt.Context) goxrt.Component { return nil })
	sess, _ := newUploadSession(t, app)
	sess.renderMu.Lock()
	release := time.AfterFunc(10*time.Second, sess.renderMu.Unlock)
	staged := false
	sess.rtCtx.OnUpdate = func(fn func()) bool {
		staged = release.Stop() // false when the upload got here only after the unlock
		fn()
		return true
	}
	rec := postUploadParts(t, app, "http://localhost/_gox/upload?sid=tab-123", []uploadPart{
		{name: "id", value: "u1"}, {name: "a.txt", value: "data", file: true},
	})
	if rec.Code != http.StatusOK || !staged {
		t.Fatalf("status = %d, staged while the lock was held: %v", rec.Code, staged)
	}
}

// Until the first render is done nobody knows the handlers, so the upload is
// staged and the dispatch, which runs after that render, decides.
func TestHandleUploadBeforeFirstRender(t *testing.T) {
	app := New("test", func(ctx *goxrt.Context) goxrt.Component { return nil })
	ctx := goxrt.NewContext()
	var got []goxrt.UploadFile
	ctx.OnUpdate = func(fn func()) bool {
		ctx.RegisterUploadHandler("u1", func(files []goxrt.UploadFile) { got = files })
		fn()
		return true
	}
	sess := &wsSession{id: "tab-123", app: app, rtCtx: ctx}
	if !app.registerWSSession(sess) {
		t.Fatal("registerWSSession failed")
	}
	defer app.unregisterWSSession(sess)

	rec := postUploadParts(t, app, "http://localhost/_gox/upload?sid=tab-123", []uploadPart{
		{name: "id", value: "u1"}, {name: "a.txt", value: "data", file: true},
	})
	if rec.Code != http.StatusOK || len(got) != 1 {
		t.Fatalf("status = %d with %d files, want 200 with 1", rec.Code, len(got))
	}
}

func TestHandleUploadLimitsFileCount(t *testing.T) {
	for _, tc := range []struct{ files, want int }{
		{maxUploadFiles, http.StatusOK},
		{maxUploadFiles + 1, http.StatusRequestEntityTooLarge},
	} {
		app := New("test", func(ctx *goxrt.Context) goxrt.Component { return nil })
		_, got := newUploadSession(t, app)
		tmp := t.TempDir()
		for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
			t.Setenv(key, tmp)
		}
		parts := []uploadPart{{name: "sid", value: "tab-123"}, {name: "id", value: "u1"}}
		for i := 0; i < tc.files; i++ {
			parts = append(parts, uploadPart{name: "a.txt", value: "x", file: true})
		}
		rec := postUploadParts(t, app, "http://localhost/_gox/upload?sid=tab-123", parts)
		if rec.Code != tc.want {
			t.Fatalf("%d files: status = %d, want %d (%s)", tc.files, rec.Code, tc.want, rec.Body.String())
		}
		if tc.want == http.StatusOK && len(*got) != tc.files {
			t.Fatalf("handler got %d files, want %d", len(*got), tc.files)
		}
		if left, err := os.ReadDir(tmp); err != nil || len(left) != 0 {
			t.Fatalf("%d files: temp files left behind: %v %v", tc.files, left, err)
		}
	}
}
