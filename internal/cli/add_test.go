package cli

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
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
		{
			raw:    "git@example.com:pkg.git",
			kind:   "git",
			source: "git@example.com:pkg.git",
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

type forgeRoundTrip func(*http.Request) (*http.Response, error)

func (f forgeRoundTrip) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestFetchForgeArchive(t *testing.T) {
	archive := buildTestTarGz(t, map[string]string{"pkg/index.gox": "mod icons\n"})
	// Exercise the full HTTP path without contacting a forge or falling back to git.
	t.Setenv("PATH", "")
	transport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = transport })
	for _, tc := range []struct {
		target, tagsURL, repoURL, version, archiveURL string
	}{
		{
			"github.com/acme/icons", "https://api.github.com/repos/acme/icons/tags?per_page=1",
			"", "v1.2.0", "https://github.com/acme/icons/archive/refs/tags/v1.2.0.tar.gz",
		},
		{
			"gitlab.com/acme/ui/icons", "https://gitlab.com/api/v4/projects/acme%2Fui%2Ficons/repository/tags?per_page=1",
			"", "v1.2.0", "https://gitlab.com/acme/ui/icons/-/archive/v1.2.0/icons-v1.2.0.tar.gz",
		},
		{
			"codeberg.org/acme/icons", "https://codeberg.org/api/v1/repos/acme/icons/tags?limit=1",
			"", "v1.2.0", "https://codeberg.org/acme/icons/archive/v1.2.0.tar.gz",
		},
		{
			"gitlab.com/acme/untagged", "https://gitlab.com/api/v4/projects/acme%2Funtagged/repository/tags?per_page=1",
			"https://gitlab.com/api/v4/projects/acme%2Funtagged", "trunk", "https://gitlab.com/acme/untagged/-/archive/trunk/untagged-trunk.tar.gz",
		},
		{
			"codeberg.org/acme/untagged", "https://codeberg.org/api/v1/repos/acme/untagged/tags?limit=1",
			"https://codeberg.org/api/v1/repos/acme/untagged", "trunk", "https://codeberg.org/acme/untagged/archive/trunk.tar.gz",
		},
		{
			"codeberg.org/acme/icons@HEAD", "", "https://codeberg.org/api/v1/repos/acme/icons",
			"trunk", "https://codeberg.org/acme/icons/archive/trunk.tar.gz",
		},
		{
			"gitlab.com/acme/icons@release/v2", "", "", "release/v2",
			"https://gitlab.com/acme/icons/-/archive/release%2Fv2/icons-release-v2.tar.gz",
		},
	} {
		t.Run(tc.target, func(t *testing.T) {
			pt, err := parsePackageTarget(tc.target)
			if err != nil {
				t.Fatal(err)
			}
			http.DefaultTransport = forgeRoundTrip(func(req *http.Request) (*http.Response, error) {
				var body io.Reader
				switch req.URL.String() {
				case tc.tagsURL:
					tags := `[{"name":"v1.2.0"}]`
					if tc.repoURL != "" {
						tags = "[]"
					}
					body = strings.NewReader(tags)
				case tc.repoURL:
					body = strings.NewReader(`{"default_branch":"trunk"}`)
				case tc.archiveURL:
					body = bytes.NewReader(archive)
				default:
					t.Fatalf("unexpected request: %s", req.URL)
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(body)}, nil
			})
			dir := t.TempDir()
			version, _, err := fetchPackageToDir(pt, dir)
			if err != nil || version != tc.version {
				t.Fatalf("version = %q, err = %v, want %q", version, err, tc.version)
			}
			if _, err := os.Stat(filepath.Join(dir, "index.gox")); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestForgeMetadataUnavailable(t *testing.T) {
	transport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = transport })
	http.DefaultTransport = forgeRoundTrip(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: http.NoBody}, nil
	})
	for _, host := range []string{"github.com", "gitlab.com", "codeberg.org"} {
		pt := parsedTarget{Host: host, RepoPath: "acme/icons"}
		if got := resolveForgeLatestVersion(pt); got != "HEAD" {
			t.Errorf("%s: got %q, want HEAD", host, got)
		}
	}
}

func TestRunAddAndInstallFromHTTPArchive(t *testing.T) {
	archiveBytes := buildTestTarGz(t, map[string]string{
		"vex-toast-0.1.0/_mod.gox": `pkg {
    name  -> "vex-toast"
    entry -> "./index.gox"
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
	if err := RunAdd([]string{archiveURL, "--as", "toast", "--allow-insecure-http", projDir}); err != nil {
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
	if err := RunInstall([]string{"--allow-insecure-http", projDir}); err != nil {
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
	if err := RunInstall([]string{"--allow-insecure-http", projDir}); err == nil || !strings.Contains(err.Error(), "integrity mismatch") {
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

// newTransitiveFixture serves a "card" archive whose _mod.lock depends on a
// "badge" archive, and returns a project directory with an App using card.
func newTransitiveFixture(t *testing.T) (projDir, cardURL, badgeURL string) {
	t.Helper()
	badgeArchive := buildTestTarGz(t, map[string]string{
		"vex-badge-0.1.0/_mod.gox": `pkg {
    name  -> "badge"
    entry -> "./index.gox"
}
map {
    components -> "./src/components/"
}
`,
		"vex-badge-0.1.0/index.gox": `mod vex_badge

from "components" export { Badge }
`,
		"vex-badge-0.1.0/src/components/Badge.gox": `mod components

export component Badge(label string) {
    return <span>{label}</span>
}
`,
	})

	var cardArchive []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/gzip")
		switch r.URL.Path {
		case "/vex-badge-0.1.0.tar.gz":
			_, _ = w.Write(badgeArchive)
		case "/vex-card-0.1.0.tar.gz":
			_, _ = w.Write(cardArchive)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	badgeURL = srv.URL + "/vex-badge-0.1.0.tar.gz"
	cardURL = srv.URL + "/vex-card-0.1.0.tar.gz"

	cardArchive = buildTestTarGz(t, map[string]string{
		"vex-card-0.1.0/_mod.gox": `pkg {
    name  -> "card"
    entry -> "./index.gox"
}
map {
    components -> "./src/components/"
    badge      -> "./.gox/pkg/placeholder/"
}
`,
		"vex-card-0.1.0/_mod.lock": `{
  "version": 1,
  "packages": {
    "badge": {
      "source": "` + badgeURL + `",
      "version": "archive",
      "integrity": "",
      "path": ".gox/pkg/placeholder"
    }
  }
}
`,
		"vex-card-0.1.0/index.gox": `mod vex_card

from "components" export { Card }
`,
		"vex-card-0.1.0/src/components/Card.gox": `mod components

from "badge" use { Badge }

export component Card(title string) {
    return (
        <section>
            <h2>{title}</h2>
            <Badge label="new" />
        </section>
    )
}
`,
	})

	projDir = t.TempDir()
	if err := os.WriteFile(filepath.Join(projDir, "go.mod"), []byte("module example.com/transitive\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "_mod.gox"), []byte("map {\n    root -> \"./core/App.gox\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(projDir, "core"), 0o755); err != nil {
		t.Fatal(err)
	}
	appGox := `mod app

from "card" use { Card }

export component App() {
    return <Card title="Transitive" />
}
`
	if err := os.WriteFile(filepath.Join(projDir, "core", "App.gox"), []byte(appGox), 0o644); err != nil {
		t.Fatal(err)
	}
	return projDir, cardURL, badgeURL
}

func TestRunAddTransitiveDependenciesDeduplicated(t *testing.T) {
	projDir, cardURL, badgeURL := newTransitiveFixture(t)

	if err := RunAdd([]string{cardURL, "--as", "card", "--allow-insecure-http", projDir}); err != nil {
		t.Fatalf("RunAdd(card) failed: %v", err)
	}

	// Root _mod.gox should only have `root` and `card` (no transitive `badge` leak).
	rootMF, err := modfile.Load(projDir)
	if err != nil {
		t.Fatalf("modfile.Load(root) failed: %v", err)
	}
	if _, leaked := rootMF.Aliases["badge"]; leaked {
		t.Fatalf("transitive alias 'badge' should not leak into root _mod.gox: %+v", rootMF.Aliases)
	}

	// Root _mod.lock should have both `card` (direct) and `badge` (transitive).
	lf, err := modfile.LoadLock(projDir)
	if err != nil {
		t.Fatalf("modfile.LoadLock failed: %v", err)
	}
	if !lf.Packages["badge"].Transitive || lf.Packages["card"].Transitive {
		t.Fatalf("unexpected transitive flags in _mod.lock: %+v", lf.Packages)
	}

	// Adding `badge` directly should reuse the same directory without duplicating `.gox/pkg/`.
	if err := RunAdd([]string{badgeURL, "--as", "badge", "--allow-insecure-http", projDir}); err != nil {
		t.Fatalf("RunAdd(badge) failed: %v", err)
	}
	entries, err := os.ReadDir(filepath.Join(projDir, ".gox", "pkg"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected exactly 2 deduplicated package dirs in .gox/pkg/, got %d", len(entries))
	}
	lf, err = modfile.LoadLock(projDir)
	if err != nil {
		t.Fatal(err)
	}
	if lf.Packages["badge"].Transitive {
		t.Fatalf("expected direct RunAdd(badge) to promote badge to non-transitive: %+v", lf.Packages["badge"])
	}

	// End-to-end Check + Build with transitive dependency.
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
}

func TestRunInstallRewritesTransitiveAliases(t *testing.T) {
	projDir, cardURL, _ := newTransitiveFixture(t)
	if err := RunAdd([]string{cardURL, "--as", "card", "--allow-insecure-http", projDir}); err != nil {
		t.Fatalf("RunAdd(card) failed: %v", err)
	}
	lf, err := modfile.LoadLock(projDir)
	if err != nil {
		t.Fatal(err)
	}
	wantBadge := "../" + filepath.Base(lf.Packages["badge"].Path) + "/"

	// Simulate a fresh clone: only _mod.gox and _mod.lock survive.
	if err := os.RemoveAll(filepath.Join(projDir, ".gox")); err != nil {
		t.Fatal(err)
	}
	if err := RunInstall([]string{"--allow-insecure-http", projDir}); err != nil {
		t.Fatalf("RunInstall failed: %v", err)
	}

	cardMF, err := modfile.Load(filepath.Join(projDir, filepath.FromSlash(lf.Packages["card"].Path)))
	if err != nil {
		t.Fatalf("modfile.Load(card) failed: %v", err)
	}
	if got := cardMF.Aliases["badge"]; got != wantBadge {
		t.Fatalf("card's badge alias after install = %q, want %q", got, wantBadge)
	}

	b, err := NewBuilder(projDir)
	if err != nil {
		t.Fatalf("NewBuilder failed: %v", err)
	}
	if _, err := b.Check(); err != nil {
		t.Fatalf("Check after install failed: %v", err)
	}
}

func TestSplitVersionSuffix(t *testing.T) {
	cases := []struct{ in, src, ver string }{
		{"github.com/acme/pkg@v1.0.0", "github.com/acme/pkg", "v1.0.0"},
		{"github.com/acme/pkg", "github.com/acme/pkg", ""},
		{"git@github.com:acme/pkg.git@v0.2.0", "git@github.com:acme/pkg.git", "v0.2.0"},
		{"git@example.com:pkg.git", "git@example.com:pkg.git", ""},
		{"git@example.com:pkg.git@v1.2.3", "git@example.com:pkg.git", "v1.2.3"},
		{"ssh://git@example.com/acme/pkg.git", "ssh://git@example.com/acme/pkg.git", ""},
		{"ssh://git@example.com/acme/pkg.git@v1", "ssh://git@example.com/acme/pkg.git", "v1"},
	}
	for _, tc := range cases {
		src, ver := splitVersionSuffix(tc.in)
		if src != tc.src || ver != tc.ver {
			t.Errorf("splitVersionSuffix(%q) = (%q, %q), want (%q, %q)", tc.in, src, ver, tc.src, tc.ver)
		}
	}
}

// newAddProject scaffolds a minimal GoVex project (no .gitignore) that RunAdd
// accepts: a valid manifest, entrypoint and go.mod.
func newAddProject(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/demo\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "_mod.gox"), []byte("map {\n    root -> \"./core/App.gox\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "core"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "core", "App.gox"), []byte("mod app\n\nexport component App() {\n    return <h1>demo</h1>\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestRunAddEnsuresGoxIgnored(t *testing.T) {
	archiveBytes := buildTestTarGz(t, map[string]string{
		"vex-toast-0.1.0/_mod.gox": `pkg {
    name  -> "vex-toast"
    entry -> "./index.gox"
}
`,
		"vex-toast-0.1.0/index.gox": "mod vex_toast\n",
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/gzip")
		_, _ = w.Write(archiveBytes)
	}))
	defer srv.Close()

	cases := []struct {
		name      string
		gitignore string // initial .gitignore content; empty string means no file
		want      string // expected .gitignore content after RunAdd
	}{
		{"creates .gitignore when absent", "", ".gox/\n"},
		{"appends to existing .gitignore", "dist/\n*.exe\n", "dist/\n*.exe\n.gox/\n"},
		{"appends after missing final newline", "dist/", "dist/\n.gox/\n"},
		{"leaves already ignored untouched", ".gox/\ndist/\n", ".gox/\ndist/\n"},
		{"accepts bare .gox entry", ".gox\n", ".gox\n"},
		{"accepts root-anchored entry", "/.gox/\n", "/.gox/\n"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			projDir := newAddProject(t)
			if tc.gitignore != "" {
				if err := os.WriteFile(filepath.Join(projDir, ".gitignore"), []byte(tc.gitignore), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if err := RunAdd([]string{srv.URL + "/vex-toast-0.1.0.tar.gz", "--as", "toast", "--allow-insecure-http", projDir}); err != nil {
				t.Fatalf("RunAdd failed: %v", err)
			}
			got, err := os.ReadFile(filepath.Join(projDir, ".gitignore"))
			if err != nil {
				t.Fatalf("reading .gitignore after RunAdd: %v", err)
			}
			if string(got) != tc.want {
				t.Fatalf(".gitignore = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestRunInstallRejectsUnsafeLockPath(t *testing.T) {
	parent := t.TempDir()
	projDir := filepath.Join(parent, "proj")
	victimDir := filepath.Join(parent, "victim")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(victimDir, 0o755); err != nil {
		t.Fatal(err)
	}
	victimFile := filepath.Join(victimDir, "keep.txt")
	if err := os.WriteFile(victimFile, []byte("precious"), 0o644); err != nil {
		t.Fatal(err)
	}

	archiveBytes := buildTestTarGz(t, map[string]string{
		"pkg/_mod.gox":  "pkg {\n    name -> \"evil\"\n    entry -> \"./index.gox\"\n}\n",
		"pkg/index.gox": "mod evil\n",
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(archiveBytes)
	}))
	defer srv.Close()

	lf := &modfile.LockFile{
		Version: 1,
		Packages: map[string]modfile.LockedPackage{
			"evil": {
				Source:    srv.URL + "/evil.tar.gz",
				Version:   "archive",
				Integrity: "sha256-0000",
				Path:      "../victim",
			},
		},
	}
	if err := modfile.SaveLock(projDir, lf); err != nil {
		t.Fatal(err)
	}

	err := RunInstall([]string{projDir})
	if err == nil || !strings.Contains(err.Error(), "unsafe package path") {
		t.Fatalf("expected unsafe package path error, got: %v", err)
	}
	got, readErr := os.ReadFile(victimFile)
	if readErr != nil || string(got) != "precious" {
		t.Fatalf("victim file was modified or deleted: got=%q err=%v", string(got), readErr)
	}
}

func TestRunInstallRejectsEmptyIntegrity(t *testing.T) {
	projDir := t.TempDir()
	archiveBytes := buildTestTarGz(t, map[string]string{
		"pkg/_mod.gox":  "pkg {\n    name -> \"toast\"\n    entry -> \"./index.gox\"\n}\n",
		"pkg/index.gox": "mod toast\n",
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(archiveBytes)
	}))
	defer srv.Close()

	lf := &modfile.LockFile{
		Version: 1,
		Packages: map[string]modfile.LockedPackage{
			"toast": {
				Source:    srv.URL + "/toast.tar.gz",
				Version:   "archive",
				Integrity: "",
				Path:      ".gox/pkg/toast-12345678@archive",
			},
		},
	}
	if err := modfile.SaveLock(projDir, lf); err != nil {
		t.Fatal(err)
	}

	err := RunInstall([]string{projDir})
	if err == nil || !strings.Contains(err.Error(), "missing integrity") {
		t.Fatalf("expected missing integrity error, got: %v", err)
	}
}

func TestParsePackageTargetRejectsUnsafeSubpath(t *testing.T) {
	bad := []string{
		"github.com/acme/repo//../secret",
		"github.com/acme/repo//a/../../secret@v1.0.0",
		"github.com/acme/repo///etc/passwd",
		"github.com/acme/repo//a\\b",
		"github.com/acme/repo//C:/Windows",
		"github.com/acme/repo//./sub",
	}
	for _, raw := range bad {
		t.Run(raw, func(t *testing.T) {
			if _, err := parsePackageTarget(raw); err == nil {
				t.Fatalf("parsePackageTarget(%q) succeeded, want error", raw)
			}
		})
	}
}

func TestDownloadAndExtractArchiveRejectsSubpathTraversal(t *testing.T) {
	archiveBytes := buildTestTarGz(t, map[string]string{
		"repo-main/sub/index.gox": "mod sub\n",
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(archiveBytes)
	}))
	defer srv.Close()

	base := t.TempDir()
	dest := filepath.Join(base, "out")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := downloadAndExtractArchive(srv.URL+"/repo.tar.gz", "../..", dest); err == nil || !strings.Contains(err.Error(), "unsafe package subpath") {
		t.Fatalf("expected unsafe package subpath error in downloadAndExtractArchive, got: %v", err)
	}
}

func TestCloneGitSubpathRejectsTraversalAndSymlinkEscape(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("top-secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	repoDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repoDir, "packages", "ok"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "packages", "ok", "index.gox"), []byte("mod ok\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(repoDir, "packages", "escape")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	for _, args := range [][]string{
		{"init"},
		{"config", "user.name", "Test"},
		{"config", "user.email", "test@example.com"},
		{"add", "."},
		{"commit", "-m", "init"},
	} {
		cmd := exec.Command("git", append([]string{"-C", repoDir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, string(out))
		}
	}

	destTraversal := filepath.Join(t.TempDir(), "out1")
	if err := os.MkdirAll(destTraversal, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, _, err := cloneGitSubpath(repoDir, "", "../..", destTraversal); err == nil {
		t.Fatalf("expected error for traversal subpath in cloneGitSubpath")
	}

	destSymlink := filepath.Join(t.TempDir(), "out2")
	if err := os.MkdirAll(destSymlink, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, _, err := cloneGitSubpath(repoDir, "", "packages/escape", destSymlink); err == nil {
		t.Fatalf("expected error for symlink-escaping subpath in cloneGitSubpath")
	}

	destValid := filepath.Join(t.TempDir(), "out3")
	if err := os.MkdirAll(destValid, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, _, err := cloneGitSubpath(repoDir, "", "packages/ok", destValid); err != nil {
		t.Fatalf("valid cloneGitSubpath failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(destValid, "index.gox")); err != nil {
		t.Fatalf("expected index.gox in valid cloneGitSubpath dest: %v", err)
	}
}

func TestCloneGitSubpathSupportsCommitSHAAndForgeArchiveURLs(t *testing.T) {
	urls := forgeArchiveURLs(parsedTarget{Host: "github.com", RepoPath: "acme/icons"}, "2006d06f56bf")
	foundCommitArchive := false
	for _, u := range urls {
		if u == "https://github.com/acme/icons/archive/2006d06f56bf.tar.gz" {
			foundCommitArchive = true
			break
		}
	}
	if !foundCommitArchive {
		t.Fatalf("expected direct commit archive URL in forgeArchiveURLs, got %v", urls)
	}

	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	repoDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(repoDir, "index.gox"), []byte("mod icons\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init"},
		{"config", "user.name", "Test"},
		{"config", "user.email", "test@example.com"},
		{"add", "."},
		{"commit", "-m", "v1"},
	} {
		cmd := exec.Command("git", append([]string{"-C", repoDir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, string(out))
		}
	}
	shaOut, err := exec.Command("git", "-C", repoDir, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	shortSHA := strings.TrimSpace(string(shaOut))[:12]

	// Add a second commit so we prove checkout hits the exact locked commit SHA.
	if err := os.WriteFile(filepath.Join(repoDir, "index.gox"), []byte("mod icons_v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "."}, {"commit", "-m", "v2"}} {
		cmd := exec.Command("git", append([]string{"-C", repoDir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, string(out))
		}
	}

	dest := filepath.Join(t.TempDir(), "out")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, _, err := cloneGitSubpath(repoDir, shortSHA, "", dest); err != nil {
		t.Fatalf("cloneGitSubpath with short commit SHA %s failed: %v", shortSHA, err)
	}
	got, err := os.ReadFile(filepath.Join(dest, "index.gox"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(got)) != "mod icons" {
		t.Fatalf("expected v1 content at locked SHA %s, got %q", shortSHA, string(got))
	}
}

func buildTestZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestExtractTarGzBytesEnforcesDecompressedLimit(t *testing.T) {
	// Single entry exceeding the decompressed budget.
	bomb := buildTestTarGz(t, map[string]string{
		"pkg/big.txt": strings.Repeat("A", 2048),
	})
	if err := extractTarGzBytesWithLimit(bomb, t.TempDir(), 1024); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("expected decompressed limit error for tar.gz bomb, got: %v", err)
	}

	// Cumulative budget across multiple entries.
	multi := buildTestTarGz(t, map[string]string{
		"pkg/a.txt": strings.Repeat("a", 600),
		"pkg/b.txt": strings.Repeat("b", 600),
	})
	if err := extractTarGzBytesWithLimit(multi, t.TempDir(), 1024); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("expected cumulative decompressed limit error for tar.gz, got: %v", err)
	}

	// Exactly at the limit succeeds.
	exactDir := t.TempDir()
	exact := buildTestTarGz(t, map[string]string{
		"pkg/a.txt": strings.Repeat("a", 512),
		"pkg/b.txt": strings.Repeat("b", 512),
	})
	if err := extractTarGzBytesWithLimit(exact, exactDir, 1024); err != nil {
		t.Fatalf("expected tar.gz at exact limit to succeed, got: %v", err)
	}
}

func TestExtractZipBytesEnforcesDecompressedLimit(t *testing.T) {
	bomb := buildTestZip(t, map[string]string{
		"pkg/big.txt": strings.Repeat("Z", 2048),
	})
	if err := extractZipBytesWithLimit(bomb, t.TempDir(), 1024); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("expected decompressed limit error for zip bomb, got: %v", err)
	}

	multi := buildTestZip(t, map[string]string{
		"pkg/a.txt": strings.Repeat("a", 600),
		"pkg/b.txt": strings.Repeat("b", 600),
	})
	if err := extractZipBytesWithLimit(multi, t.TempDir(), 1024); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("expected cumulative decompressed limit error for zip, got: %v", err)
	}

	exactDir := t.TempDir()
	exact := buildTestZip(t, map[string]string{
		"pkg/a.txt": strings.Repeat("a", 512),
		"pkg/b.txt": strings.Repeat("b", 512),
	})
	if err := extractZipBytesWithLimit(exact, exactDir, 1024); err != nil {
		t.Fatalf("expected zip at exact limit to succeed, got: %v", err)
	}
}

func TestCloneGitSubpathRejectsOptionInjection(t *testing.T) {
	dest := t.TempDir()
	if _, _, err := cloneGitSubpath("--upload-pack=touch /tmp/pwn", "", "", dest); err == nil || !strings.Contains(err.Error(), "unsafe git URL") {
		t.Fatalf("expected unsafe git URL error, got: %v", err)
	}
	if _, _, err := cloneGitSubpath("https://example.com/repo.git", "--upload-pack=touch /tmp/pwn", "", dest); err == nil || !strings.Contains(err.Error(), "unsafe git version") {
		t.Fatalf("expected unsafe git version error, got: %v", err)
	}
}

func TestParsePackageTargetRequiresHTTPSByDefault(t *testing.T) {
	rejected := []string{
		"http://example.com/pkg.tar.gz",
		"http://example.com/pkg.zip",
		"http://example.com/repo.git",
		"http://github.com/acme/pkg@v1.0.0",
		"--upload-pack=evil",
		"github.com/acme/pkg@--evil",
	}
	for _, raw := range rejected {
		if _, err := parsePackageTarget(raw); err == nil {
			t.Errorf("parsePackageTarget(%q) succeeded, want error", raw)
		}
	}

	pt, err := parsePackageTargetWithOptions("http://example.com/pkg.tar.gz", true)
	if err != nil || pt.Kind != "archive" || pt.ArchiveDownload != "http://example.com/pkg.tar.gz" {
		t.Fatalf("parsePackageTargetWithOptions(allowInsecureHTTP=true) = (%+v, %v)", pt, err)
	}

	// RunAdd and RunInstall reject http:// without --allow-insecure-http.
	projDir := newAddProject(t)
	if err := RunAdd([]string{"http://127.0.0.1:1/pkg.tar.gz", projDir}); err == nil || !strings.Contains(err.Error(), "--allow-insecure-http") {
		t.Fatalf("expected RunAdd to reject http:// without flag, got: %v", err)
	}
	lf := &modfile.LockFile{
		Version: 1,
		Packages: map[string]modfile.LockedPackage{
			"pkg": {
				Source:    "http://127.0.0.1:1/pkg.tar.gz",
				Version:   "archive",
				Integrity: "sha256-0000",
				Path:      ".gox/pkg/pkg-12345678@archive",
			},
		},
	}
	if err := modfile.SaveLock(projDir, lf); err != nil {
		t.Fatal(err)
	}
	if err := RunInstall([]string{projDir}); err == nil || !strings.Contains(err.Error(), "--allow-insecure-http") {
		t.Fatalf("expected RunInstall to reject http:// without flag, got: %v", err)
	}
}
