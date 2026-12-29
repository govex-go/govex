package cli

import (
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/govex-go/govex/internal/parser"
)

// ExportOptions configures Export.
type ExportOptions struct {
	ProjectDir string    // GoVex project to export (default ".")
	OutDir     string    // Output directory, replaced on every export (default "dist")
	BasePath   string    // URL prefix the site is served under, e.g. "/GoVex" ("" or "/" for the root)
	Log        io.Writer // Progress and app output (default os.Stdout)
	// Force replaces OutDir even when it is not empty and holds no .nojekyll
	// marker from an earlier export.
	Force bool
	// ClientJS runs components in the browser where possible, so that they also work on
	// the exported pages.
	ClientJS bool
}

// ExportResult describes a finished static export.
type ExportResult struct {
	OutDir string   // Absolute output directory
	Pages  []string // URL paths written as HTML, in crawl order
}

// exportNotFoundPath is requested to capture the app's 404 page as 404.html.
const exportNotFoundPath = "/404"

// exportStaticShim replaces client.js in exported pages: it runs client-only
// @js(...) click handlers (data-gox-js-click) without a WebSocket connection.
const exportStaticShim = `<script>(function(){document.querySelectorAll("[data-gox-js-click]").forEach(function(el){el.addEventListener("click",function(){var code=el.getAttribute("data-gox-js-click");if(!code)return;try{new Function(code)()}catch(_){}})});var root=document.getElementById("gox-root");if(root){root.setAttribute("data-gox-state","static")}})();</script>`

// Export builds the project, runs it on a free loopback port, crawls its
// pages and writes them as static HTML (plus the static assets directory and
// .nojekyll) to opts.OutDir, ready for GitHub Pages, Cloudflare Pages or Netlify.
//
// Crawling starts at "/" and every parameter-free route in _app.gox, then
// follows the root-relative <a href> links of each page. When BasePath is set,
// root-relative href, src and content attributes and the url() addresses in the
// page's styles are prefixed with it.
func Export(opts ExportOptions) (*ExportResult, error) {
	if opts.ProjectDir == "" {
		opts.ProjectDir = "."
	}
	if opts.OutDir == "" {
		opts.OutDir = "dist"
	}
	logw := opts.Log
	if logw == nil {
		logw = os.Stdout
	}
	logw = &lockedWriter{w: logw}

	base := normalizeExportBase(opts.BasePath)
	if err := validateExportBase(base); err != nil {
		return nil, err
	}

	b, err := NewBuilder(opts.ProjectDir)
	if err != nil {
		return nil, err
	}
	b.ClientJS = opts.ClientJS
	outDir, err := filepath.Abs(opts.OutDir)
	if err != nil {
		return nil, err
	}

	rootGox, err := b.findRootGox()
	if err != nil {
		return nil, err
	}
	seeds, staticDir, err := exportProjectInfo(b.ProjectDir, rootGox)
	if err != nil {
		return nil, err
	}
	if err := checkExportOutDir(outDir, b.ProjectDir, staticDir, opts.Force); err != nil {
		return nil, err
	}

	tmpDir, err := os.MkdirTemp("", "govex-export-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)
	binPath := filepath.Join(tmpDir, "app")
	if runtime.GOOS == "windows" {
		binPath += ".exe"
	}
	fmt.Fprintf(logw, "Building %s\n", b.ProjectDir)
	if _, err := b.Build(binPath, false); err != nil {
		return nil, err
	}

	addr, err := freeLoopbackAddr()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(binPath)
	cmd.Dir = b.ProjectDir
	cmd.Env = append(os.Environ(), "GOX_ADDR="+addr)
	cmd.Stdout = logw
	cmd.Stderr = logw
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start app: %w", err)
	}
	exited := make(chan struct{})
	var waitErr error
	go func() {
		waitErr = cmd.Wait()
		close(exited)
	}()
	defer func() {
		_ = cmd.Process.Kill()
		<-exited
	}()
	if err := waitForExportServer(addr, exited, func() error { return waitErr }, 30*time.Second); err != nil {
		return nil, err
	}

	if err := os.RemoveAll(outDir); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(outDir, ".nojekyll"), nil, 0o644); err != nil {
		return nil, err
	}

	pages, err := crawlExport("http://"+addr, outDir, base, staticDir, seeds, logw)
	if err != nil {
		return nil, err
	}

	if opts.ClientJS {
		if err := exportScripts("http://"+addr, outDir); err != nil {
			return nil, err
		}
	}
	if staticDir != "" {
		if err := copyExportDir(staticDir, outDir); err != nil {
			return nil, fmt.Errorf("copy static assets: %w", err)
		}
	}
	fmt.Fprintf(logw, "Exported %d page(s) to %s\n", len(pages), outDir)
	return &ExportResult{OutDir: outDir, Pages: pages}, nil
}

// exportScripts saves the scripts that run components in the browser.
func exportScripts(baseURL, outDir string) error {
	for _, name := range []string{"components.js", "client.js"} {
		resp, err := http.Get(baseURL + "/_gox/" + name)
		if err != nil {
			return err
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return err
		}
		if resp.StatusCode == http.StatusNotFound {
			return nil // No component can run in the browser
		}
		if err := os.MkdirAll(filepath.Join(outDir, "_gox"), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(outDir, "_gox", name), body, 0o644); err != nil {
			return err
		}
	}
	return nil
}

func crawlExport(baseURL, outDir, base, staticDir string, seeds []string, logw io.Writer) ([]string, error) {
	client := &http.Client{
		Timeout: 30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	queue := []string{"/"}
	queue = append(queue, seeds...)
	queue = append(queue, exportNotFoundPath)
	// Links found on pages must resolve; seeds from _app.gox and the 404
	// probe may legitimately redirect (guards) or be missing (sub-routers).
	fromLink := map[string]bool{}
	seen := map[string]bool{}
	seenUnsafe := map[string]bool{}
	var pending []string
	for _, p := range queue {
		if !seen[p] {
			seen[p] = true
			pending = append(pending, p)
		}
	}

	var pages []string
	for len(pending) > 0 {
		urlPath := pending[0]
		pending = pending[1:]

		resp, err := client.Get(baseURL + (&url.URL{Path: urlPath}).EscapedPath())
		if err != nil {
			return nil, fmt.Errorf("fetch %s: %w", urlPath, err)
		}
		body, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if readErr != nil {
			return nil, fmt.Errorf("read %s: %w", urlPath, readErr)
		}

		file := ""
		switch {
		case resp.StatusCode == http.StatusOK:
			file = exportOutputFile(urlPath)
		case urlPath == exportNotFoundPath && resp.StatusCode == http.StatusNotFound:
			file = "404.html"
		case resp.StatusCode >= 300 && resp.StatusCode < 400:
			fmt.Fprintf(logw, "Skipped %s (redirects to %s)\n", urlPath, resp.Header.Get("Location"))
			continue
		case fromLink[urlPath]:
			return nil, fmt.Errorf("GET %s returned status %d, want 200", urlPath, resp.StatusCode)
		default:
			fmt.Fprintf(logw, "Skipped %s (status %d)\n", urlPath, resp.StatusCode)
			continue
		}

		// Final guard: never write outside outDir, whatever the URL path held.
		dest := filepath.Join(outDir, file)
		if !filepath.IsLocal(file) || !isSubPath(outDir, dest) {
			fmt.Fprintf(logw, "Skipped %s (output path %q is not inside --out)\n", urlPath, file)
			continue
		}

		links, unsafe := exportInternalLinks(string(body))
		for _, raw := range unsafe {
			if !seenUnsafe[raw] {
				seenUnsafe[raw] = true
				fmt.Fprintf(logw, "Skipped link %q on %s (not a safe URL path)\n", raw, urlPath)
			}
		}
		for _, link := range links {
			if seen[link] || isExportAsset(link, staticDir) {
				continue
			}
			seen[link] = true
			fromLink[link] = true
			pending = append(pending, link)
		}

		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(dest, []byte(rewriteExportHTML(string(body), base)), 0o644); err != nil {
			return nil, err
		}
		pages = append(pages, urlPath)
		fmt.Fprintf(logw, "Exported %s -> %s\n", urlPath, dest)
	}
	return pages, nil
}

// exportProjectInfo returns the parameter-free routes of the root .gox file
// and the absolute static assets directory ("" when there is none).
func exportProjectInfo(projectDir, rootGox string) ([]string, string, error) {
	data, err := os.ReadFile(rootGox)
	if err != nil {
		return nil, "", err
	}
	astFile, err := parser.Parse(string(data))
	if err != nil {
		return nil, "", fmt.Errorf("vex parse %s: %w", rootGox, err)
	}
	staticDir := filepath.Join(projectDir, "public")
	if astFile.App != nil && astFile.App.Static != "" {
		staticDir = filepath.Clean(filepath.Join(projectDir, filepath.FromSlash(astFile.App.Static)))
	}
	if info, err := os.Stat(staticDir); err != nil || !info.IsDir() {
		staticDir = ""
	}
	var seeds []string
	for _, rb := range astFile.Routes {
		seeds = appendExportRoutes(seeds, "", rb.Entries)
	}
	return seeds, staticDir, nil
}

func appendExportRoutes(seeds []string, prefix string, entries []parser.RouteEntry) []string {
	for _, e := range entries {
		switch e.Kind {
		case parser.RouteGroup:
			seeds = appendExportRoutes(seeds, joinExportPattern(prefix, e.Pattern), e.Children)
		case parser.RouteTarget:
			p := joinExportPattern(prefix, e.Pattern)
			if !strings.ContainsAny(p, "{}") {
				seeds = append(seeds, p)
			}
		}
	}
	return seeds
}

// joinExportPattern joins route patterns the same way the Vex route compiler does.
func joinExportPattern(prefix, pattern string) string {
	p := strings.TrimRight(strings.TrimSpace(prefix), "/")
	c := strings.TrimSpace(pattern)
	if c == "" || c == "/" {
		if p == "" {
			return "/"
		}
		return p
	}
	if !strings.HasPrefix(c, "/") {
		c = "/" + c
	}
	if p != "" && !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return p + c
}

var exportAnchorRE = regexp.MustCompile(`<a\s+[^>]*href="(/[^"/#?][^"#?]*|/)[#?"]`)

// exportInternalLinks returns the decoded, cleaned root-relative paths that
// the anchors of a page point to, and separately the raw hrefs that cannot be
// mapped to a safe path (see exportCleanPath).
func exportInternalLinks(page string) (paths, unsafe []string) {
	for _, m := range exportAnchorRE.FindAllStringSubmatch(page, -1) {
		raw := html.UnescapeString(m[1])
		if p, ok := exportCleanPath(raw); ok {
			paths = append(paths, p)
		} else {
			unsafe = append(unsafe, raw)
		}
	}
	return paths, unsafe
}

// exportCleanPath percent-decodes a root-relative URL path and then cleans it,
// so encoded dot segments such as %2e%2e are resolved (as browsers do) before
// the path becomes a file name. Paths that do not decode, or that hold a
// backslash or NUL byte, are rejected.
func exportCleanPath(raw string) (string, bool) {
	p, err := url.PathUnescape(raw)
	if err != nil || strings.ContainsAny(p, "\\\x00") {
		return "", false
	}
	return path.Clean("/" + p), true
}

// isExportAsset reports whether a link points at a file in the static assets
// directory (copied as is) or at the GoVex runtime endpoints.
func isExportAsset(urlPath, staticDir string) bool {
	if strings.HasPrefix(urlPath, "/_gox/") {
		return true
	}
	if staticDir == "" || urlPath == "/" {
		return false
	}
	info, err := os.Stat(filepath.Join(staticDir, filepath.FromSlash(urlPath)))
	return err == nil && !info.IsDir()
}

// exportOutputFile maps a decoded URL path to its file relative to outDir.
func exportOutputFile(urlPath string) string {
	return filepath.Join(filepath.FromSlash(strings.Trim(urlPath, "/")), "index.html")
}

func normalizeExportBase(raw string) string {
	b := strings.TrimSpace(raw)
	if b == "" || b == "/" {
		return ""
	}
	if !strings.HasPrefix(b, "/") {
		b = "/" + b
	}
	return strings.TrimRight(b, "/")
}

func validateExportBase(base string) error {
	if strings.HasPrefix(base, "//") || strings.Contains(base, ":") || strings.ContainsAny(base, "\"'<>?# \t\r\n\\") {
		return fmt.Errorf("invalid --base %q: want a URL path such as /subpath", base)
	}
	return nil
}

// exportSrcsetRE matches a whole srcset attribute, with its leading whitespace,
// and not an attribute that merely ends in "srcset" such as data-srcset.
var exportSrcsetRE = regexp.MustCompile(`\ssrcset="[^"]*"`)

// exportPosterActionRE matches a root-relative poster or action attribute,
// anchored to an attribute boundary so formaction, data-action and data-poster
// are left alone. Group 1 is the attribute prefix, group 2 the first character
// after the slash.
var exportPosterActionRE = regexp.MustCompile(`(\s(?:poster|action)=")/([^/])`)

// exportSrcsetCandidateRE matches a root-relative image candidate at the start
// of a srcset value or after a comma, but not a protocol-relative "//" URL.
var exportSrcsetCandidateRE = regexp.MustCompile(`(?:^|,\s*)/(?:[^/]|$)`)

// exportStyleRE matches the CSS of a page: a <style> element or a style attribute.
var exportStyleRE = regexp.MustCompile(`(?s)<style[\s>].*?</style>|\sstyle="[^"]*"`)

// exportStyleURLRE matches the start of a root-relative url() in CSS. A quote in a
// style attribute is escaped.
var exportStyleURLRE = regexp.MustCompile(`(url\(\s*(?:["']|&#34;|&#39;|&quot;)?)/([^/])`)

// rewriteExportHTML swaps client.js for the static shim and, when base is
// set, prefixes root-relative href, src, content, poster, action, every
// srcset candidate and every url() in the page's CSS with it.
func rewriteExportHTML(page, base string) string {
	if strings.Contains(page, `<script src="/_gox/components.js"></script>`) {
		// client.js runs the components, and does not look for a server.
		page = strings.Replace(page, `<div id="gox-root"`, `<div id="gox-root" data-gox-static=""`, 1)
	} else {
		page = strings.ReplaceAll(page, `<script src="/_gox/client.js"></script>`, exportStaticShim)
	}
	if base == "" {
		return page
	}
	for _, attr := range []string{`href="/`, `src="/`, `content="/`} {
		// Preserve protocol-relative URLs like href="//example.com".
		protoPlaceholder := strings.TrimSuffix(attr, `/`) + `__PROTO_REL__`
		page = strings.ReplaceAll(page, attr+`/`, protoPlaceholder)
		page = strings.ReplaceAll(page, attr, strings.TrimSuffix(attr, `/`)+base+`/`)
		page = strings.ReplaceAll(page, protoPlaceholder, attr+`/`)
	}
	page = exportPosterActionRE.ReplaceAllStringFunc(page, func(m string) string {
		sm := exportPosterActionRE.FindStringSubmatch(m)
		return sm[1] + base + "/" + sm[2]
	})
	page = exportStyleRE.ReplaceAllStringFunc(page, func(css string) string {
		return exportStyleURLRE.ReplaceAllStringFunc(css, func(m string) string {
			sm := exportStyleURLRE.FindStringSubmatch(m)
			return sm[1] + base + "/" + sm[2]
		})
	})
	return exportSrcsetRE.ReplaceAllStringFunc(page, func(attr string) string {
		lead := attr[:1]
		attr = attr[1:]
		const open = `srcset="`
		value := attr[len(open) : len(attr)-1]
		value = exportSrcsetCandidateRE.ReplaceAllStringFunc(value, func(c string) string {
			// The candidate ends with "/" plus at most one character; insert
			// the base before that final slash.
			i := strings.LastIndex(c, "/")
			return c[:i] + base + c[i:]
		})
		return lead + open + value + `"`
	})
}

// checkExportOutDir refuses output directories whose replacement would delete
// the project, the working directory or the static assets being exported, and,
// unless force is set, directories that do not look like an earlier export.
func checkExportOutDir(outDir, projectDir, staticDir string, force bool) error {
	protected := []string{projectDir}
	if cwd, err := os.Getwd(); err == nil {
		protected = append(protected, cwd)
	}
	for _, p := range protected {
		if isSubPath(outDir, p) {
			return fmt.Errorf("--out %s would replace %s; choose a dedicated output directory", outDir, p)
		}
	}
	if staticDir != "" && isSubPath(staticDir, outDir) {
		return fmt.Errorf("--out %s is inside the static assets directory %s", outDir, staticDir)
	}
	if staticDir != "" && isSubPath(outDir, staticDir) {
		return fmt.Errorf("--out %s would replace the static assets directory %s; choose a dedicated output directory", outDir, staticDir)
	}
	if force {
		return nil
	}
	info, err := os.Lstat(outDir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("--out %s exists and is not a directory; pass --force to replace it", outDir)
	}
	entries, err := os.ReadDir(outDir)
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		return nil
	}
	if marker, err := os.Lstat(filepath.Join(outDir, ".nojekyll")); err == nil && marker.Mode().IsRegular() {
		return nil
	}
	return fmt.Errorf("--out %s is not empty and has no .nojekyll file from an earlier export; pass --force to replace it", outDir)
}

// isSubPath reports whether child is parent or lies inside it.
func isSubPath(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel))
}

func freeLoopbackAddr() (string, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", fmt.Errorf("find a free port: %w", err)
	}
	addr := l.Addr().String()
	if err := l.Close(); err != nil {
		return "", err
	}
	return addr, nil
}

// waitForExportServer waits until addr accepts connections. waitErr is read
// only after exited is closed.
func waitForExportServer(addr string, exited <-chan struct{}, waitErr func() error, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		select {
		case <-exited:
			err := waitErr()
			if err == nil {
				err = errors.New("exited")
			}
			return fmt.Errorf("app stopped before listening on %s: %w", addr, err)
		default:
		}
		conn, err := net.DialTimeout("tcp", addr, 100*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return nil
		}
		time.Sleep(25 * time.Millisecond)
	}
	return fmt.Errorf("app did not listen on %s within %s", addr, timeout)
}

func copyExportDir(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}

// lockedWriter serializes writes from Export and the app's output goroutines.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}
