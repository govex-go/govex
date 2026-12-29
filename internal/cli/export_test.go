package cli

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// exportTestApp is a small router app: "/hidden" is reachable only through
// _app.gox, "/posts/hello" only through a link on the home page.
var exportTestApp = map[string]string{
	"_mod.gox": `map {
    root  -> "./_app.gox"
    pages -> "./core/pages/"
}
`,
	"_app.gox": `mod __app__

from "pages" use { Home, Hidden, Post, NotFound }

app {
    title  = "Export Test"
    src    = "./core"
    static = "./public"

    head (
        <link rel="stylesheet" href="/site.css" />
    )
}

routes {
    "/"             -> Home
    "/hidden"       -> Hidden
    "/posts/{slug}" -> Post
    _               -> NotFound
}
`,
	"core/pages/Home.gox": `mod pages

export component Home() {
    return (
        <main>
            <h1>Export home</h1>
            <a href="/posts/hello">Hello post</a>
            <a href="//cdn.example.com/lib.js">CDN</a>
            <a href="/site.css">Stylesheet</a>
            <img src="/img/logo.svg" alt="logo" />
            <button type="button" onClick={@js(document.body.classList.toggle("dark"))}>Theme</button>
        </main>
    )
}
`,
	"core/pages/Hidden.gox": `mod pages

export component Hidden() {
    return <p>Hidden page</p>
}
`,
	"core/pages/Post.gox": `mod pages

export component Post(slug string) {
    return (
        <article>
            <p>Post {slug}</p>
            <a href="/">Home</a>
        </article>
    )
}
`,
	"core/pages/NotFound.gox": `mod pages

export component NotFound() {
    return <p>Nothing here</p>
}
`,
	"public/site.css":     "body { color: black; }\n",
	"public/img/logo.svg": `<svg xmlns="http://www.w3.org/2000/svg"></svg>` + "\n",
}

func writeExportTestApp(t *testing.T) string {
	t.Helper()
	return writeExportFiles(t, t.TempDir(), exportTestApp)
}

func writeExportFiles(t *testing.T, dir string, files map[string]string) string {
	t.Helper()
	for rel, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func readExported(t *testing.T, outDir, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(outDir, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatalf("expected exported file %s: %v", rel, err)
	}
	return string(data)
}

func TestExportStaticSite(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs a GoVex app")
	}
	projectDir := writeExportTestApp(t)
	outDir := filepath.Join(t.TempDir(), "dist")
	// A stale file from an earlier export (marked by .nojekyll) must not survive.
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"stale.html", ".nojekyll"} {
		if err := os.WriteFile(filepath.Join(outDir, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	var log bytes.Buffer
	res, err := Export(ExportOptions{
		ProjectDir: projectDir,
		OutDir:     outDir,
		BasePath:   "/sub/",
		Log:        &log,
	})
	if err != nil {
		t.Fatalf("Export: %v\n%s", err, log.String())
	}

	wantPages := []string{"/", "/hidden", "/404", "/posts/hello"}
	if !reflect.DeepEqual(res.Pages, wantPages) {
		t.Errorf("exported pages %q, want %q", res.Pages, wantPages)
	}

	home := readExported(t, outDir, "index.html")
	for _, want := range []string{
		"Export home",
		`href="/sub/posts/hello"`,
		`href="/sub/site.css"`,
		`src="/sub/img/logo.svg"`,
		`href="//cdn.example.com/lib.js"`,
		`data-gox-js-click=`,
		`querySelectorAll("[data-gox-js-click]")`,
	} {
		if !strings.Contains(home, want) {
			t.Errorf("index.html is missing %q:\n%s", want, home)
		}
	}
	for _, unwanted := range []string{`/_gox/client.js`, `href="/posts/hello"`, `/sub/sub/`} {
		if strings.Contains(home, unwanted) {
			t.Errorf("index.html still contains %q", unwanted)
		}
	}

	if got := readExported(t, outDir, "hidden/index.html"); !strings.Contains(got, "Hidden page") {
		t.Errorf("hidden/index.html has unexpected content:\n%s", got)
	}
	post := readExported(t, outDir, "posts/hello/index.html")
	if !strings.Contains(post, "Post hello") || !strings.Contains(post, `href="/sub/"`) {
		t.Errorf("posts/hello/index.html has unexpected content:\n%s", post)
	}
	if got := readExported(t, outDir, "404.html"); !strings.Contains(got, "Nothing here") {
		t.Errorf("404.html has unexpected content:\n%s", got)
	}

	if got := readExported(t, outDir, "site.css"); got != exportTestApp["public/site.css"] {
		t.Errorf("site.css = %q", got)
	}
	if got := readExported(t, outDir, "img/logo.svg"); got != exportTestApp["public/img/logo.svg"] {
		t.Errorf("img/logo.svg = %q", got)
	}
	if info, err := os.Stat(filepath.Join(outDir, ".nojekyll")); err != nil || info.Size() != 0 {
		t.Errorf(".nojekyll missing or not empty: %v", err)
	}
	// A link to a static asset is copied, not crawled as a page.
	if info, err := os.Stat(filepath.Join(outDir, "site.css")); err != nil || info.IsDir() {
		t.Errorf("site.css should be a copied file, not an exported page: %v", err)
	}
	if _, err := os.Stat(filepath.Join(outDir, "stale.html")); !os.IsNotExist(err) {
		t.Errorf("stale output was not removed: %v", err)
	}
}

func TestExportRejectsUnsafeOutDir(t *testing.T) {
	projectDir := writeExportTestApp(t)
	for _, out := range []string{
		projectDir,
		filepath.Dir(projectDir),
		filepath.Join(projectDir, "public"),
		filepath.Join(projectDir, "public", "img"),
	} {
		_, err := Export(ExportOptions{ProjectDir: projectDir, OutDir: out})
		if err == nil || !strings.Contains(err.Error(), "--out") {
			t.Errorf("Export(out=%s) error = %v, want an --out error", out, err)
		}
	}
	if _, err := os.Stat(filepath.Join(projectDir, "_app.gox")); err != nil {
		t.Fatalf("project files were removed: %v", err)
	}
}

func TestExportRejectsInvalidBase(t *testing.T) {
	projectDir := writeExportTestApp(t)
	for _, base := range []string{`/a"b`, "/a b", "/a?x", "/a#x", "https://example.com"} {
		_, err := Export(ExportOptions{ProjectDir: projectDir, OutDir: filepath.Join(t.TempDir(), "out"), BasePath: base})
		if err == nil || !strings.Contains(err.Error(), "--base") {
			t.Errorf("Export(base=%q) error = %v, want a --base error", base, err)
		}
	}
}

func TestNormalizeExportBase(t *testing.T) {
	for in, want := range map[string]string{
		"":         "",
		"/":        "",
		" /GoVex ": "/GoVex",
		"GoVex":    "/GoVex",
		"/a/b/":    "/a/b",
	} {
		if got := normalizeExportBase(in); got != want {
			t.Errorf("normalizeExportBase(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestExportInternalLinks(t *testing.T) {
	page := `<a class="x" href="/docs">a</a><a href="/docs/routing#guards">b</a><a href="/">c</a>` +
		`<a href="https://go.dev">d</a><a href="//cdn.example">e</a><a href="#top">f</a><link href="/site.css">` +
		`<a href="/../../etc/passwd">g</a><a href="/docs/">h</a><a href="/q?x=1">i</a>` +
		`<a href="/files/%2e%2e/%2E%2e/x">j</a><a href="/a%20b">k</a><a href="/a%5C..%5Cb">l</a>` +
		`<a href="/a\b">m</a><a href="/a%00b">n</a><a href="/100%">o</a><a href="/a&amp;b">p</a>`
	want := []string{"/docs", "/docs/routing", "/", "/etc/passwd", "/docs", "/q", "/x", "/a b", "/a&b"}
	wantUnsafe := []string{`/a%5C..%5Cb`, `/a\b`, `/a%00b`, `/100%`}
	got, unsafe := exportInternalLinks(page)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("links: got %q, want %q", got, want)
	}
	if !reflect.DeepEqual(unsafe, wantUnsafe) {
		t.Errorf("unsafe links: got %q, want %q", unsafe, wantUnsafe)
	}
}

func TestExportMultilineAnchorsAndBaseRewrite(t *testing.T) {
	page := "<a\n  href=\"/docs\">a</a><a\thref=\"/guide\">b</a>"
	want := []string{"/docs", "/guide"}
	got, unsafe := exportInternalLinks(page)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("links: got %q, want %q", got, want)
	}
	if len(unsafe) != 0 {
		t.Errorf("links: unexpected unsafe %q", unsafe)
	}

	in := `<img srcset="/a.png 1x, /b.png 2x, //cdn.example/c.png 3x" src="/d.png">` +
		`<video poster="/p.jpg"></video><form action="/submit"></form>`
	wantHTML := `<img srcset="/base/a.png 1x, /base/b.png 2x, //cdn.example/c.png 3x" src="/base/d.png">` +
		`<video poster="/base/p.jpg"></video><form action="/base/submit"></form>`
	if out := rewriteExportHTML(in, "/base"); out != wantHTML {
		t.Errorf("rewrite: got %q, want %q", out, wantHTML)
	}

	// Attributes that only end in a rewritten name must keep their values.
	inOther := `<button formaction="/x">b</button><div data-action="/y"></div>` +
		`<video data-poster="/z"></video><img data-srcset="/s.png 1x" src="/d.png">`
	wantOther := `<button formaction="/x">b</button><div data-action="/y"></div>` +
		`<video data-poster="/z"></video><img data-srcset="/s.png 1x" src="/base/d.png">`
	if out := rewriteExportHTML(inOther, "/base"); out != wantOther {
		t.Errorf("rewrite non-url attrs: got %q, want %q", out, wantOther)
	}
}

func TestExportRewritesStyleAddresses(t *testing.T) {
	in := `<style>@font-face{src:url(/fonts/a.woff2)}` + "\n" + `.b{background:url("/b.svg"), url( '/c.svg' ), url(//cdn.example/d.svg), url(e.svg), url(data:image/png;base64,/9j/)}</style>` +
		`<div style="mask:url(/f.svg);background:url(&#34;/g.svg&#34;)"></div><code>url(/h.svg)</code>`
	want := `<style>@font-face{src:url(/base/fonts/a.woff2)}` + "\n" + `.b{background:url("/base/b.svg"), url( '/base/c.svg' ), url(//cdn.example/d.svg), url(e.svg), url(data:image/png;base64,/9j/)}</style>` +
		`<div style="mask:url(/base/f.svg);background:url(&#34;/base/g.svg&#34;)"></div><code>url(/h.svg)</code>`
	if got := rewriteExportHTML(in, "/base"); got != want {
		t.Errorf("rewrite:\n got %s\nwant %s", got, want)
	}
	if got := rewriteExportHTML(in, ""); got != in {
		t.Errorf("rewrite without a base changed the page: %s", got)
	}
}

func TestCheckExportOutDirReplaceable(t *testing.T) {
	root := t.TempDir()
	projectDir := filepath.Join(root, "project")
	mk := func(rel string, files ...string) string {
		dir := filepath.Join(root, rel)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			if err := os.WriteFile(filepath.Join(dir, f), nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	missing := filepath.Join(root, "missing")
	empty := mk("empty")
	earlier := mk("earlier", ".nojekyll", "index.html")
	foreign := mk("foreign", "notes.txt")
	file := filepath.Join(root, "file")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		out     string
		force   bool
		wantErr bool
	}{
		{missing, false, false},
		{empty, false, false},
		{earlier, false, false},
		{foreign, false, true},
		{foreign, true, false},
		{file, false, true},
		{file, true, false},
	} {
		err := checkExportOutDir(tc.out, projectDir, "", tc.force)
		if (err != nil) != tc.wantErr {
			t.Errorf("checkExportOutDir(%s, force=%v) = %v, want error %v", tc.out, tc.force, err, tc.wantErr)
		}
		if err != nil && !strings.Contains(err.Error(), "--force") {
			t.Errorf("checkExportOutDir(%s) error %q does not mention --force", tc.out, err)
		}
	}
	// --force never overrides the protected directories.
	static := mk("shared/public")
	for _, out := range []string{projectDir, root, filepath.Dir(static), static} {
		if err := checkExportOutDir(out, projectDir, static, true); err == nil {
			t.Errorf("checkExportOutDir(%s, force=true) accepted a protected directory", out)
		}
	}
}

func TestExportStaticRoutes(t *testing.T) {
	src := `mod __app__
routes {
    "/"            -> Home
    "/about"       -> About
    "/posts/{id}"  -> Post
    "/files/{p...}" -> Files
    "/old"         => "/about"
    "/admin" {
        "/"        -> AdminHome
        "/users"   -> Users
    }
    _              -> NotFound
}
`
	path := filepath.Join(t.TempDir(), "_app.gox")
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	got, _, err := exportProjectInfo(filepath.Dir(path), path)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"/", "/about", "/admin", "/admin/users"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestWaitForExportServerReportsEarlyExit(t *testing.T) {
	addr, err := freeLoopbackAddr()
	if err != nil {
		t.Fatal(err)
	}
	exited := make(chan struct{})
	close(exited)
	err = waitForExportServer(addr, exited, func() error { return errors.New("exit status 1") }, 5*time.Second)
	if err == nil || !strings.Contains(err.Error(), "exit status 1") {
		t.Fatalf("got %v, want the app's exit error", err)
	}
}

// TestExportKeepsLinkedPagesInsideOutDir is a regression test: percent-encoded
// dot segments and backslashes in a link must not write outside --out.
func TestExportKeepsLinkedPagesInsideOutDir(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs a GoVex app")
	}
	root := t.TempDir()
	projectDir := writeExportFiles(t, filepath.Join(root, "project"), map[string]string{
		"_mod.gox": exportTestApp["_mod.gox"],
		"_app.gox": `mod __app__

from "pages" use { Home, Evil, Post, NotFound }

app {
    title = "Escape Test"
    src   = "./core"
}

routes {
    "/"                -> Home
    "/evil3"           -> Evil
    "/files/{slug...}" -> Post
    _                  -> NotFound
}
`,
		"core/pages/Home.gox": `mod pages

export component Home() {
    return (
        <main>
            <a href="/files/%2e%2e/%2e%2e/%2e%2e/evil3">dots</a>
            <a href="/files/..%5C..%5C..%5Cevil4">backslash</a>
            <a href="/files/ok">ok</a>
        </main>
    )
}
`,
		"core/pages/Evil.gox": `mod pages

export component Evil() {
    return <p>Evil page</p>
}
`,
		"core/pages/Post.gox":     exportTestApp["core/pages/Post.gox"],
		"core/pages/NotFound.gox": exportTestApp["core/pages/NotFound.gox"],
	})
	outDir := filepath.Join(root, "a", "b", "c", "dist")

	var log bytes.Buffer
	if _, err := Export(ExportOptions{ProjectDir: projectDir, OutDir: outDir, Log: &log}); err != nil {
		t.Fatalf("Export: %v\n%s", err, log.String())
	}

	for _, escaped := range []string{
		filepath.Join(root, "a", "b", "evil3"),
		filepath.Join(root, "a", "b", "c", "evil3"),
		filepath.Join(root, "a", "evil3"),
	} {
		if _, err := os.Stat(escaped); !os.IsNotExist(err) {
			t.Errorf("export wrote outside --out: %s exists (err=%v)", escaped, err)
		}
	}
	if got := readExported(t, outDir, "evil3/index.html"); !strings.Contains(got, "Evil page") {
		t.Errorf("evil3/index.html has unexpected content:\n%s", got)
	}
	if got := readExported(t, outDir, "files/ok/index.html"); !strings.Contains(got, "Post ok") {
		t.Errorf("files/ok/index.html has unexpected content:\n%s", got)
	}
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if strings.Contains(d.Name(), "evil4") || strings.Contains(d.Name(), `\`) {
			t.Errorf("unsafe link was exported as %s", p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(log.String(), "Skipped link") || !strings.Contains(log.String(), "evil4") {
		t.Errorf("expected a log line for the skipped backslash link:\n%s", log.String())
	}
}

func TestExportRejectsOutDirContainingStaticDir(t *testing.T) {
	root := t.TempDir()
	app := map[string]string{}
	for k, v := range exportTestApp {
		if !strings.HasPrefix(k, "public/") {
			app[k] = v
		}
	}
	app["_app.gox"] = strings.Replace(exportTestApp["_app.gox"], `static = "./public"`, `static = "../shared/public"`, 1)
	projectDir := writeExportFiles(t, filepath.Join(root, "project"), app)
	writeExportFiles(t, filepath.Join(root, "shared"), map[string]string{"public/site.css": "body {}\n"})

	for _, out := range []string{
		filepath.Join(root, "shared"),
		filepath.Join(root, "shared", "public"),
	} {
		_, err := Export(ExportOptions{ProjectDir: projectDir, OutDir: out, Log: io.Discard})
		if err == nil || !strings.Contains(err.Error(), "--out") {
			t.Errorf("Export(out=%s) error = %v, want an --out error", out, err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "shared", "public", "site.css")); err != nil {
		t.Fatalf("static assets were removed: %v", err)
	}
}

func TestExportRefusesUnrelatedNonEmptyOutDir(t *testing.T) {
	projectDir := writeExportTestApp(t)
	outDir := t.TempDir()
	keep := filepath.Join(outDir, "keep.txt")
	if err := os.WriteFile(keep, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Export(ExportOptions{ProjectDir: projectDir, OutDir: outDir, Log: io.Discard})
	if err == nil || !strings.Contains(err.Error(), "--force") {
		t.Errorf("Export into a non-empty unrelated directory: error = %v, want a --force hint", err)
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("unrelated file was removed: %v", err)
	}
}

// TestCrawlExportGuardsOutputPath checks the last-resort guard: a page whose
// output file would land outside outDir is skipped, not written.
func TestCrawlExportGuardsOutputPath(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "<p>page</p>")
	}))
	defer srv.Close()
	root := t.TempDir()
	outDir := filepath.Join(root, "a", "dist")
	var log bytes.Buffer
	pages, err := crawlExport(srv.URL, outDir, "", "", []string{"/../../evil", "/ok"}, &log)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"/", "/ok", "/404"}; !reflect.DeepEqual(pages, want) {
		t.Errorf("pages %q, want %q", pages, want)
	}
	if _, err := os.Stat(filepath.Join(root, "evil")); !os.IsNotExist(err) {
		t.Errorf("crawl wrote outside outDir: %v", err)
	}
	if !strings.Contains(log.String(), "Skipped /../../evil") {
		t.Errorf("expected a skip log line:\n%s", log.String())
	}
}
