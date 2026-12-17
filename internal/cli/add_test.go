package cli

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/newoxanamerym/GoVex/internal/modfile"
)

func TestParsePackageTarget(t *testing.T) {
	cases := []struct {
		raw     string
		kind    string
		source  string
		subpath string
		ver     string
	}{
		{
			raw:    "github.com/acme/vex-toast@v0.1.0",
			kind:   "forge",
			source: "github.com/acme/vex-toast",
			ver:    "v0.1.0",
		},
		{
			raw:     "https://github.com/acme/monorepo//packages/toast@v1.2.3",
			kind:    "forge",
			source:  "github.com/acme/monorepo",
			subpath: "packages/toast",
			ver:     "v1.2.3",
		},
		{
			raw:    "https://cdn.example.com/vex-toast-0.1.0.tar.gz",
			kind:   "archive",
			source: "https://cdn.example.com/vex-toast-0.1.0.tar.gz",
			ver:    "archive",
		},
		{
			raw:    "git@github.com:acme/private-pkg.git@v0.2.0",
			kind:   "git",
			source: "git@github.com:acme/private-pkg.git",
			ver:    "v0.2.0",
		},
	}

	for _, tc := range cases {
		pt, err := parsePackageTarget(tc.raw)
		if err != nil {
			t.Fatalf("parsePackageTarget(%q) error: %v", tc.raw, err)
		}
		if pt.Kind != tc.kind || pt.Source != tc.source || pt.Subpath != tc.subpath || pt.Version != tc.ver {
			t.Fatalf("parsePackageTarget(%q) = %+v, want kind=%q source=%q subpath=%q ver=%q",
				tc.raw, pt, tc.kind, tc.source, tc.subpath, tc.ver)
		}
	}
}

func TestRunAddAndInstallFromHTTPArchive(t *testing.T) {
	archiveBytes := buildTestTarGz(t, map[string]string{
		"vex-toast-0.1.0/_mod.gox": `pkg {
    name    -> "vex-toast"
    version -> "0.1.0"
    entry   -> "./index.gox"
}
map {
    components -> "./src/components/"
}
`,
		"vex-toast-0.1.0/index.gox": `mod vex_toast

from "components" export { Toast }
`,
		"vex-toast-0.1.0/src/components/Toast.gox": `mod components

export component Toast(msg string) {
    return <div>{msg}</div>
}
`,
	})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/gzip")
		_, _ = w.Write(archiveBytes)
	}))
	defer srv.Close()

	projDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(projDir, "go.mod"), []byte("module example.com/demo\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "_mod.gox"), []byte("map {\n    root -> \"./core/App.gox\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(projDir, "core"), 0o755); err != nil {
		t.Fatal(err)
	}
	appGox := `mod app

from "toast" use { Toast }

export component App() {
    return <Toast msg="added via govex add" />
}
`
	if err := os.WriteFile(filepath.Join(projDir, "core", "App.gox"), []byte(appGox), 0o644); err != nil {
		t.Fatal(err)
	}

	archiveURL := srv.URL + "/vex-toast-0.1.0.tar.gz"
	if err := RunAdd([]string{archiveURL, "--as", "toast", projDir}); err != nil {
		t.Fatalf("RunAdd failed: %v", err)
	}

	mf, err := modfile.Load(projDir)
	if err != nil {
		t.Fatalf("modfile.Load failed: %v", err)
	}
	if target, ok := mf.Aliases["toast"]; !ok || !strings.Contains(target, ".gox/pkg/") {
		t.Fatalf("expected toast alias in _mod.gox, got %+v", mf.Aliases)
	}

	lf, err := modfile.LoadLock(projDir)
	if err != nil {
		t.Fatalf("modfile.LoadLock failed: %v", err)
	}
	lp, ok := lf.Packages["toast"]
	if !ok || lp.Source != archiveURL || !strings.HasPrefix(lp.Integrity, "sha256-") {
		t.Fatalf("unexpected lock entry: %+v", lp)
	}

	// Verify the added package compiles and builds cleanly end-to-end.
	b, err := NewBuilder(projDir)
	if err != nil {
		t.Fatalf("NewBuilder failed: %v", err)
	}
	if _, err := b.Check(); err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if _, err := b.Build(filepath.Join(projDir, "app-bin"), false); err != nil {
		t.Fatalf("Build failed: %v", err)
	}

	// Delete .gox/pkg/ and verify `govex install` restores it from `_mod.lock`.
	if err := os.RemoveAll(filepath.Join(projDir, ".gox", "pkg")); err != nil {
		t.Fatal(err)
	}
	if err := RunInstall([]string{projDir}); err != nil {
		t.Fatalf("RunInstall failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(projDir, filepath.FromSlash(lp.Path), "index.gox")); err != nil {
		t.Fatalf("expected restored package index.gox: %v", err)
	}

	// Tamper integrity in _mod.lock and ensure RunInstall rejects it.
	if err := os.RemoveAll(filepath.Join(projDir, ".gox", "pkg")); err != nil {
		t.Fatal(err)
	}
	lp.Integrity = "sha256-deadbeef"
	lf.Packages["toast"] = lp
	if err := modfile.SaveLock(projDir, lf); err != nil {
		t.Fatal(err)
	}
	if err := RunInstall([]string{projDir}); err == nil || !strings.Contains(err.Error(), "integrity mismatch") {
		t.Fatalf("expected integrity mismatch error, got: %v", err)
	}
}

func buildTestTarGz(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, content := range files {
		hdr := &tar.Header{
			Name: name,
			Mode: 0o644,
			Size: int64(len(content)),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
