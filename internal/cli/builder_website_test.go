package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestWebsiteRoutes(t *testing.T) {
	dir := t.TempDir()
	copyExampleDir(t, filepath.Join(detectGoXRepoRoot(), "website"), dir)

	b, err := NewBuilder(dir)
	if err != nil {
		t.Fatal(err)
	}
	b.ForceEmbeddedSDK = true
	if _, _, _, err := b.CompileGox(); err != nil {
		t.Fatalf("compile website: %v", err)
	}
	if err := b.ensureAutoMain(); err != nil {
		t.Fatalf("generate website main: %v", err)
	}

	// Compile and test the generated Go module rather than hand-building a
	// router that could drift from website/_app.gox.
	if err := os.WriteFile(filepath.Join(b.WorkDir, "website_routes_test.go"), []byte(websiteRoutesTest), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "test", "-count=1", ".")
	cmd.Dir = b.WorkDir
	cmd.Env = append(os.Environ(), "GOWORK=off")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated website route tests failed: %v\n%s", err, out)
	}
}

// The site embeds copies of docs/*.md because go:embed cannot leave its module.
func TestWebsiteGuidesMatchDocs(t *testing.T) {
	root := detectGoXRepoRoot()
	docs, err := filepath.Glob(filepath.Join(root, "docs", "*.md"))
	if err != nil || len(docs) == 0 {
		t.Fatalf("no docs found: %v", err)
	}
	for _, doc := range docs {
		want, err := os.ReadFile(doc)
		if err != nil {
			t.Fatal(err)
		}
		name := filepath.Base(doc)
		got, err := os.ReadFile(filepath.Join(root, "website", "core", "guides", "content", name))
		if err != nil || normalizeEOL(got) != normalizeEOL(want) {
			t.Errorf("website guide is out of date, run: cp docs/%s website/core/guides/content/", name)
		}
	}
}

func normalizeEOL(b []byte) string { return strings.ReplaceAll(string(b), "\r\n", "\n") }

const websiteRoutesTest = `package main

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	rootpkg "__gox_internal__/gen/__app__"
	"github.com/newoxanamerym/GoVex/pkg/server"
)

func TestRoutes(t *testing.T) {
	cfg := rootpkg.AppConfig()
	app := server.NewWithRouter(cfg.Title, rootpkg.BuildRouter())
	app.TitleTemplate = cfg.TitleTemplate
	app.HeadHTML = cfg.HeadHTML

	for _, tc := range []struct {
		path     string
		status   int
		body     []string
		head     []string
		notHead  []string
	}{
		{"/", http.StatusOK, []string{"<title>GoVex, web apps written in Go</title>", "Write the whole web app in Go"}, []string{
			"<meta property=\"og:title\" content=\"GoVex, web apps written in Go\" />",
			"<link rel=\"canonical\" href=\"https://govex-website.onrender.com/\" />",
			"<link rel=\"icon\" type=\"image/svg+xml\" href=\"/favicon.svg\" />",
		}, nil},
		{"/docs", http.StatusOK, []string{"<title>Docs | GoVex</title>", "/docs/architecture"}, nil, nil},
		{"/docs/getting-started", http.StatusOK, []string{"<title>Getting started | GoVex</title>", "go install"}, []string{
			"<meta property=\"og:title\" content=\"Getting started | GoVex Docs\" />",
			"<link rel=\"canonical\" href=\"https://govex-website.onrender.com/docs/getting-started\" />",
		}, nil},
		{"/docs/does-not-exist", http.StatusNotFound, []string{"This page fell off the wall", "/docs/does-not-exist"}, nil, []string{"Getting started | GoVex Docs"}},
		{"/examples", http.StatusOK, []string{"<title>Examples | GoVex</title>", "/examples/minesweeper"}, []string{
			"<meta property=\"og:title\" content=\"GoVex Examples &amp; Routing Tour\" />",
			"<link rel=\"canonical\" href=\"https://govex-website.onrender.com/examples\" />",
		}, nil},
		{"/examples/undo-board", http.StatusOK, []string{"<title>Undo board | GoVex</title>", "UndoBoard.gox"}, nil, nil},
		{"/does-not-exist", http.StatusNotFound, []string{"This page fell off the wall", "/does-not-exist"}, []string{
			"<meta property=\"og:title\" content=\"Page not found | GoVex\" />",
		}, nil},
	} {
		t.Run(tc.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, tc.path, nil))
			if w.Code != tc.status {
				t.Fatalf("status = %d, want %d", w.Code, tc.status)
			}
			body := w.Body.String()
			menuButton := regexp.MustCompile("<button[^>]* aria-controls=\"site-menu\"[^>]*>").FindString(body)
			if !strings.Contains(menuButton, " aria-expanded=\"false\"") {
				t.Errorf("mobile menu button must start collapsed, got %q", menuButton)
			}
			for _, want := range tc.body {
				if !strings.Contains(body, want) {
					t.Errorf("response missing %q", want)
				}
			}
			for _, want := range tc.head {
				if !strings.Contains(body, want) {
					t.Errorf("response missing head %q", want)
				}
			}
			for _, unwanted := range tc.notHead {
				if strings.Contains(body, unwanted) {
					t.Errorf("response still contains shared head %q", unwanted)
				}
			}
			if tc.status == http.StatusNotFound {
				for _, link := range []string{
					"<a[^>]* href=\"/\"[^>]*>\\s*Go home\\s*</a>",
					"<a[^>]* href=\"/docs\"[^>]*>\\s*Browse the guides\\s*</a>",
				} {
					if !regexp.MustCompile(link).MatchString(body) {
						t.Errorf("404 page missing navigation matching %s", link)
					}
				}
			}
		})
	}
}
`
