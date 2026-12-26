package cli

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/govex-go/govex/internal/modfile"
)

func TestDoctorHealthyProject(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "_app.gox"), []byte("mod app\n\nexport component App() { return <h1>Hello</h1>\n}"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module testapp\n\ngo 1.22\n"), 0o644)

	code := Doctor(dir)
	if code != 0 {
		t.Fatalf("expected exit code 0 for healthy project, got %d", code)
	}
}

func TestDoctorMissingAppGox(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module testapp\n\ngo 1.22\n"), 0o644)

	code := Doctor(dir)
	if code == 0 {
		t.Fatalf("expected exit code 1 for missing _app.gox, got %d", code)
	}
}

func TestDoctorModGoxNoGoMod(t *testing.T) {
	for _, name := range []string{"_mod.gox", "_mods.gox"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, name), []byte("map {\n\troot -> \"./App.gox\"\n}"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "App.gox"), []byte("mod app\n\nexport component App() { return <h1>Hello</h1>\n}"), 0o644); err != nil {
				t.Fatal(err)
			}
			if code := Doctor(dir); code != 0 {
				t.Fatalf("Doctor returned %d for %s without go.mod; want 0", code, name)
			}
		})
	}
}

func TestDoctorNoGoModNoAppGox(t *testing.T) {
	dir := t.TempDir()

	code := Doctor(dir)
	if code == 0 {
		t.Fatalf("expected exit code 1 for project with neither go.mod nor _mod.gox, got %d", code)
	}
}

func TestDoctorShortAppGox(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "_app.gox"), []byte("x"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module testapp\n\ngo 1.22\n"), 0o644)

	code := Doctor(dir)
	if code == 0 {
		t.Fatalf("expected exit code 1 for short _app.gox, got %d", code)
	}
}

func TestDoctorMalformedGoMod(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "_app.gox"), []byte("mod app\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "go.mod"), []byte("not-a-module\n"), 0o644)

	code := Doctor(dir)
	if code == 0 {
		t.Fatalf("expected exit code 1 for malformed go.mod, got %d", code)
	}
}

func TestDoctorMissingGoModWithAppGox(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "_app.gox"), []byte("mod app\n"), 0o644)

	code := Doctor(dir)
	if code == 0 {
		t.Fatalf("expected exit code 1 for missing go.mod/_mod.gox, got %d", code)
	}
}

func TestDoctorFindsBuilderEntrypoints(t *testing.T) {
	for _, tc := range []struct {
		name, path, manifest string
	}{
		{"core fallback", "core/App.gox", ""},
		{"src fallback", "src/App.gox", ""},
		{"root alias", "pages/Start.gox", "map {\n root -> \"./pages/Start.gox\"\n}\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, tc.path)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("\n// Entry point\n/* Module */\nmod app\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module testapp\n\ngo 1.22\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if tc.manifest != "" {
				if err := os.WriteFile(filepath.Join(dir, "_mod.gox"), []byte(tc.manifest), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if got := Doctor(dir); got != 0 {
				t.Fatalf("Doctor returned %d for %s; want 0", got, tc.path)
			}
		})
	}
}

func TestDoctorExtensionEntrypoint(t *testing.T) {
	const manifest = "pkg {\n    name -> \"widgets\"\n    entry -> \"./index.gox\"\n}\n"
	const entry = "mod widgets\n\nexport component Widget() { return <span>Widget</span> }\n"
	for _, tc := range []struct {
		name, manifestFile, entry string
		app                       bool
		want                      int
	}{
		{name: "package without app", manifestFile: "_mod.gox", entry: entry},
		{name: "alternate manifest", manifestFile: "_mods.gox", entry: entry},
		{name: "missing package entry", manifestFile: "_mod.gox", app: true, want: 1},
		{name: "invalid package entry", manifestFile: "_mod.gox", entry: "mod widgets\nexport component Broken() { return <span> }\n", app: true, want: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			files := map[string]string{tc.manifestFile: manifest}
			if tc.entry != "" {
				files["index.gox"] = tc.entry
			}
			if tc.app {
				files["_app.gox"] = "mod app\n\nexport component App() { return <h1>Hello</h1> }\n"
			}
			for name, data := range files {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if got := Doctor(dir); got != tc.want {
				t.Fatalf("Doctor returned %d; want %d", got, tc.want)
			}
		})
	}
}

func TestDoctorAcceptsMinimalScaffold(t *testing.T) {
	dir := t.TempDir()
	if _, err := InitProject(InitOptions{Dir: dir, Template: "minimal"}); err != nil {
		t.Fatal(err)
	}
	if got := Doctor(dir); got != 0 {
		t.Fatalf("Doctor returned %d for the minimal scaffold; want 0", got)
	}
}

func TestDoctorFailsOnBrokenModGox(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "_app.gox"), []byte("mod app\n\nexport component App() { return <h1>Hello</h1>\n}"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module testapp\n\ngo 1.22\n"), 0o644)
	// The alias points at a file that does not exist: modfile.Load must reject it.
	if err := os.WriteFile(filepath.Join(dir, "_mod.gox"), []byte("map {\n    root -> \"./missing.gox\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if code := Doctor(dir); code == 0 {
		t.Fatalf("Doctor returned 0 for _mod.gox with a missing target; want 1")
	}
}

func TestDoctorFailsOnMalformedModGox(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "_app.gox"), []byte("mod app\n\nexport component App() { return <h1>Hello</h1>\n}"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module testapp\n\ngo 1.22\n"), 0o644)
	if err := os.WriteFile(filepath.Join(dir, "_mod.gox"), []byte("map {\n    root -> \"./App.gox\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if code := Doctor(dir); code == 0 {
		t.Fatalf("Doctor returned 0 for unparsable _mod.gox; want 1")
	}
}

func TestDoctorFailsOnMalformedModLock(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "_app.gox"), []byte("mod app\n\nexport component App() { return <h1>Hello</h1>\n}"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module testapp\n\ngo 1.22\n"), 0o644)
	if err := os.WriteFile(filepath.Join(dir, "_mod.gox"), []byte("map {\n    root -> \"./App.gox\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "App.gox"), []byte("mod app\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "_mod.lock"), []byte("{ not json"), 0o644); err != nil {
		t.Fatal(err)
	}

	if code := Doctor(dir); code == 0 {
		t.Fatalf("Doctor returned 0 for malformed _mod.lock; want 1")
	}
}

// writeLockedFixture installs one package on disk, locks it with its real
// integrity hash, and returns the project dir plus the package's entry file.
func writeLockedFixture(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "_app.gox"), []byte("mod app\n\nexport component App() { return <h1>Hello</h1>\n}"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module testapp\n\ngo 1.22\n"), 0o644)
	if err := os.WriteFile(filepath.Join(dir, "_mod.gox"), []byte("map {\n    root -> \"./App.gox\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "App.gox"), []byte("mod app\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	pkgRel := ".gox/pkg/vex-toast-0.1.0"
	pkgAbs := filepath.Join(dir, filepath.FromSlash(pkgRel))
	if err := os.MkdirAll(pkgAbs, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgAbs, "_mod.gox"), []byte("pkg {\n    name  -> \"vex-toast\"\n    entry -> \"./index.gox\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	entry := filepath.Join(pkgAbs, "index.gox")
	if err := os.WriteFile(entry, []byte("mod vex_toast\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	integrity, err := hashDirSHA256(pkgAbs)
	if err != nil {
		t.Fatal(err)
	}
	lf := &modfile.LockFile{
		Version: 1,
		Packages: map[string]modfile.LockedPackage{
			"toast": {
				Source:    "https://example.com/vex-toast-0.1.0.tar.gz",
				Version:   "archive",
				Integrity: integrity,
				Path:      pkgRel,
			},
		},
	}
	if err := modfile.SaveLock(dir, lf); err != nil {
		t.Fatal(err)
	}
	return dir, entry
}

func TestDoctorVerifiesPkgIntegrity(t *testing.T) {
	dir, entry := writeLockedFixture(t)
	if code := Doctor(dir); code != 0 {
		t.Fatalf("Doctor returned %d for intact locked package; want 0", code)
	}

	// Tamper with the installed package: the recorded hash must no longer match.
	if err := os.WriteFile(entry, []byte("mod vex_toast // tampered\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := Doctor(dir); code == 0 {
		t.Fatalf("Doctor returned 0 for tampered locked package; want 1")
	}

	// Restore the entry and delete the package directory: missing must fail too.
	if err := os.WriteFile(entry, []byte("mod vex_toast\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Dir(entry)); err != nil {
		t.Fatal(err)
	}
	if code := Doctor(dir); code == 0 {
		t.Fatalf("Doctor returned 0 for missing locked package; want 1")
	}
}

func TestDoctorWarnsOnLockWithoutIntegrity(t *testing.T) {
	dir, _ := writeLockedFixture(t)
	lf, err := modfile.LoadLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	lp := lf.Packages["toast"]
	lp.Integrity = ""
	lf.Packages["toast"] = lp
	if err := modfile.SaveLock(dir, lf); err != nil {
		t.Fatal(err)
	}
	// A missing integrity hash is a warning, not a failure.
	if code := Doctor(dir); code != 0 {
		t.Fatalf("Doctor returned %d for lock entry without integrity hash; want 0", code)
	}
}

func installFakeGo(t *testing.T, output string) string {
	t.Helper()
	bin := t.TempDir()
	if runtime.GOOS == "windows" {
		script := filepath.Join(bin, "go.cmd")
		if err := os.WriteFile(script, []byte("@echo "+output+"\r\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	} else {
		script := filepath.Join(bin, "go")
		if err := os.WriteFile(script, []byte("#!/bin/sh\necho '"+output+"'\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return bin
}

func TestDoctorPreflightHappyPath(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"version":1,"packages":[]}`))
	}))
	defer srv.Close()
	t.Setenv("GOVEX_REGISTRY_URL", srv.URL)
	t.Setenv("GO111MODULE", "")
	t.Setenv("GOFLAGS", "")

	if code := DoctorPreflight(t.TempDir()); code != 0 {
		t.Fatalf("DoctorPreflight returned %d on healthy environment; want 0", code)
	}
}

func TestDoctorPreflightGoMissingAndTooOld(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	t.Setenv("GOVEX_REGISTRY_URL", srv.URL)

	t.Run("missing go", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		if code := DoctorPreflight(t.TempDir()); code == 0 {
			t.Fatalf("DoctorPreflight returned 0 with go missing; want 1")
		}
	})

	t.Run("too old go", func(t *testing.T) {
		t.Setenv("PATH", installFakeGo(t, "go version go1.20.14 linux/amd64"))
		res := checkGoVersion()
		if res.status != statusFail {
			t.Fatalf("checkGoVersion status = %v, want fail (%s)", res.status, res.label)
		}
		if code := DoctorPreflight(t.TempDir()); code == 0 {
			t.Fatalf("DoctorPreflight returned 0 with Go 1.20; want 1")
		}
	})
}

func TestDoctorPreflightGoEnv(t *testing.T) {
	t.Run("clean defaults", func(t *testing.T) {
		t.Setenv("GO111MODULE", "")
		t.Setenv("GOFLAGS", "")
		t.Setenv("CGO_ENABLED", "")
		if res := checkGoEnv(); res.status != statusOK {
			t.Fatalf("got status %v (%s), want OK", res.status, res.label)
		}
	})

	t.Run("weird GOFLAGS and GO111MODULE", func(t *testing.T) {
		t.Setenv("GO111MODULE", "off")
		t.Setenv("GOFLAGS", "-mod=vendor")
		t.Setenv("CGO_ENABLED", "0")
		res := checkGoEnv()
		if res.status != statusWarn {
			t.Fatalf("got status %v (%s), want WARN", res.status, res.label)
		}
		for _, want := range []string{"GO111MODULE", "GOFLAGS", "CGO_ENABLED=0"} {
			if !strings.Contains(res.label, want) {
				t.Fatalf("label %q missing %q", res.label, want)
			}
		}
	})
}

func TestDoctorPreflightLockedModValidation(t *testing.T) {
	dir, _ := writeLockedFixture(t)
	if res := checkPreflightSDK(dir); res.status != statusOK {
		t.Fatalf("expected OK for valid lock fixture, got %v (%s)", res.status, res.label)
	}
	if err := os.Remove(filepath.Join(dir, ".gox", "pkg", "vex-toast-0.1.0", "_mod.gox")); err != nil {
		t.Fatal(err)
	}
	if res := checkPreflightSDK(dir); res.status != statusFail {
		t.Fatalf("expected FAIL when locked package lacks _mod.gox, got %v (%s)", res.status, res.label)
	}
}

func TestDoctorPreflightOfflineRegistryIsOK(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	srv.Close()
	t.Setenv("GOVEX_REGISTRY_URL", srv.URL)
	if res := checkRegistryReachability(); res.status != statusOK {
		t.Fatalf("unreachable registry returned status %v (%s), want OK", res.status, res.label)
	}
}
