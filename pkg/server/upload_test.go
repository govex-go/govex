package server

import (
	"bytes"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"path/filepath"
	"testing"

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
