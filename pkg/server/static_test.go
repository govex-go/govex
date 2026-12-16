package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	goxrt "github.com/newoxanamerym/GoVex/pkg/runtime"
)

// TestStaticDirRejectsSymlinkEscape checks that a symlink inside StaticDir
// pointing outside it is not served, while regular files still are.
func TestStaticDirRejectsSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	static := filepath.Join(root, "static")
	outside := filepath.Join(root, "outside")
	if err := os.MkdirAll(static, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("TOP-SECRET"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(static, "ok.txt"), []byte("public"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(static, "link.txt")); err != nil {
		t.Skipf("symlinks not supported: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(static, "linkdir")); err != nil {
		t.Skipf("symlinks not supported: %v", err)
	}
	// In-root symlinks must keep working.
	if err := os.Symlink(filepath.Join(static, "ok.txt"), filepath.Join(static, "inner.txt")); err != nil {
		t.Skipf("symlinks not supported: %v", err)
	}
	if err := os.Symlink(filepath.Join(static, "ok.txt"), filepath.Join(static, "alias.html")); err != nil {
		t.Skipf("symlinks not supported: %v", err)
	}

	app := New("Test", func(ctx *goxrt.Context) goxrt.Component {
		return &counterTestComp{ctx: ctx}
	})
	app.StaticDir = static
	get := func(p string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		return rec
	}

	if rec := get("/ok.txt"); rec.Code != http.StatusOK || rec.Body.String() != "public" {
		t.Fatalf("regular file: status=%d body=%q", rec.Code, rec.Body.String())
	}
	if rec := get("/link.txt"); strings.Contains(rec.Body.String(), "TOP-SECRET") {
		t.Fatalf("symlink escape served: status=%d body=%q", rec.Code, rec.Body.String())
	}
	if rec := get("/linkdir/secret.txt"); strings.Contains(rec.Body.String(), "TOP-SECRET") {
		t.Fatalf("directory symlink escape served: status=%d body=%q", rec.Code, rec.Body.String())
	}
	if rec := get("/inner.txt"); rec.Code != http.StatusOK || rec.Body.String() != "public" {
		t.Fatalf("in-root symlink: status=%d body=%q", rec.Code, rec.Body.String())
	}
	if rec := get("/alias.html"); rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("content type from requested name: status=%d type=%q", rec.Code, rec.Header().Get("Content-Type"))
	}
}
