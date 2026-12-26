package server

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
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
