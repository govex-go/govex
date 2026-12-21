package server

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"

	goxrt "github.com/newoxanamerym/GoVex/pkg/runtime"
)

var gzipWriterPool = sync.Pool{New: func() any { return gzip.NewWriter(io.Discard) }}

// maxPooledRenderBufferSize caps the capacity of buffers kept in
// renderBufferPool. A buffer that grew past it while rendering an unusually
// large page is left to the garbage collector instead of pinning that memory
// for later, smaller renders (the same trade-off fmt makes for its printers).
const maxPooledRenderBufferSize = 64 << 10

// renderBufferPool holds the buffers that SSR and WebSocket patch renders
// write component HTML into.
var renderBufferPool = sync.Pool{New: func() any { return new(bytes.Buffer) }}

// getRenderBuffer returns an empty buffer from renderBufferPool.
func getRenderBuffer() *bytes.Buffer {
	buf := renderBufferPool.Get().(*bytes.Buffer)
	buf.Reset()
	return buf
}

// putRenderBuffer resets buf and returns it to renderBufferPool unless it has
// grown past maxPooledRenderBufferSize. The caller must not use buf, or any
// slice obtained from buf.Bytes(), afterwards.
func putRenderBuffer(buf *bytes.Buffer) {
	if buf == nil || buf.Cap() > maxPooledRenderBufferSize {
		return
	}
	buf.Reset()
	renderBufferPool.Put(buf)
}

// acceptsGzip reports whether the request's Accept-Encoding allows a gzip response.
// An explicit gzip (or x-gzip) entry wins over "*"; a q-value of 0 or an
// unparsable q-value refuses the coding.
func acceptsGzip(r *http.Request) bool {
	gzipQ, starQ := -1.0, -1.0
	for _, line := range r.Header.Values("Accept-Encoding") {
		for _, item := range strings.Split(line, ",") {
			coding, params, _ := strings.Cut(item, ";")
			coding = strings.ToLower(strings.TrimSpace(coding))
			q := 1.0
			for _, param := range strings.Split(params, ";") {
				name, value, ok := strings.Cut(param, "=")
				if ok && strings.EqualFold(strings.TrimSpace(name), "q") {
					parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
					if err != nil || !(parsed >= 0 && parsed <= 1) {
						parsed = 0
					}
					q = parsed
				}
			}
			switch coding {
			case "gzip", "x-gzip":
				gzipQ = q
			case "*":
				starQ = q
			}
		}
	}
	if gzipQ >= 0 {
		return gzipQ > 0
	}
	return starQ > 0
}

const (
	defaultBaseCSS        = "html,body{margin:0;padding:0}.gox-visually-hidden{position:absolute!important;top:0!important;left:0!important;width:1px!important;height:1px!important;padding:0!important;margin:-1px;overflow:hidden;clip:rect(0,0,0,0);clip-path:inset(50%);white-space:nowrap;border:0;contain:strict}"
	fadeViewTransitionCSS = `::view-transition-old(root){animation:gox-vt-fade-out 150ms cubic-bezier(.4,0,1,1) both}
::view-transition-new(root){animation:gox-vt-fade-in 210ms cubic-bezier(.22,1,.36,1) both}
@keyframes gox-vt-fade-out{from{opacity:1}to{opacity:0}}
@keyframes gox-vt-fade-in{from{opacity:0}to{opacity:1}}
@media (prefers-reduced-motion:reduce){::view-transition-old(root),::view-transition-new(root){animation:none}}`
	slideViewTransitionCSS = `::view-transition-old(root){animation:gox-vt-slide-out 170ms cubic-bezier(.4,0,1,1) both}
::view-transition-new(root){animation:gox-vt-slide-in 240ms cubic-bezier(.22,1,.36,1) both}
@keyframes gox-vt-slide-out{from{opacity:1;transform:translateX(0)}to{opacity:0;transform:translateX(-14px)}}
@keyframes gox-vt-slide-in{from{opacity:0;transform:translateX(14px)}to{opacity:1;transform:translateX(0)}}
@media (prefers-reduced-motion:reduce){::view-transition-old(root),::view-transition-new(root){animation:none}}`
)

func normalizeTransitionMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "fade":
		return "fade"
	case "slide":
		return "slide"
	default:
		return "none"
	}
}

func viewTransitionCSS(mode string) string {
	switch mode {
	case "fade":
		return fadeViewTransitionCSS
	case "slide":
		return slideViewTransitionCSS
	default:
		return ""
	}
}

func (a *App) formatTitle(pageTitle string) string {
	if pageTitle != "" {
		if a.TitleTemplate != "" && strings.Contains(a.TitleTemplate, "%s") {
			return strings.ReplaceAll(a.TitleTemplate, "%s", pageTitle)
		}
		return pageTitle
	}
	return a.Title
}

func (a *App) docLang() string {
	if strings.TrimSpace(a.Lang) == "" {
		return "en"
	}
	return a.Lang
}

func ssrDigest(htmlBody, dynCSS, docTitle, pageHead string) string {
	h := sha256.New()
	fmt.Fprintf(h, "%d\x00%s\x00%d\x00%s\x00%d\x00%s\x00%d\x00%s",
		len(htmlBody), htmlBody, len(dynCSS), dynCSS, len(docTitle), docTitle, len(pageHead), pageHead)
	sum := h.Sum(nil)
	return hex.EncodeToString(sum[:12])
}

const goxHeadMarker = "<!--gox-head-->"

// HeadHTML is configured after New. Parse it on first use and share the
// immutable tags across HTTP requests and WebSocket sessions.
func (a *App) baseHeadTags() []goxrt.HeadTag {
	if a.HeadHTML == "" {
		return nil
	}
	a.headMu.Lock()
	defer a.headMu.Unlock()
	if a.cachedHeadHTML != a.HeadHTML {
		a.cachedHeadTags = goxrt.ParseHeadTags(a.HeadHTML)
		a.cachedHeadHTML = a.HeadHTML
	}
	return a.cachedHeadTags
}

// mergedHeadTags replaces shared tags with matching page metadata.
func (a *App) mergedHeadTags(pageTags []goxrt.HeadTag) []goxrt.HeadTag {
	baseTags := a.baseHeadTags()
	if len(pageTags) == 0 {
		return baseTags
	}
	if len(baseTags) == 0 {
		return pageTags
	}
	overridden := make(map[string]bool, len(pageTags))
	for _, tag := range pageTags {
		if tag.Key != "" {
			overridden[tag.Key] = true
		}
	}
	merged := make([]goxrt.HeadTag, 0, len(baseTags)+len(pageTags))
	for _, tag := range baseTags {
		if tag.Key == "" || !overridden[tag.Key] {
			merged = append(merged, tag)
		}
	}
	return append(merged, pageTags...)
}

// Only SSR needs markers for client.js. The digest and patches use plain HTML.
func renderHead(tags []goxrt.HeadTag, marker string) string {
	var b strings.Builder
	for _, tag := range tags {
		if strings.TrimSpace(tag.HTML) == "" {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(marker)
		b.WriteString(tag.HTML)
	}
	return b.String()
}

func escapeStyleContent(css string) string {
	lower := strings.ToLower(css)
	idx := strings.Index(lower, "</style")
	if idx == -1 {
		return css
	}
	var b strings.Builder
	b.Grow(len(css) + 8)
	pos := 0
	for {
		b.WriteString(css[pos:idx])
		b.WriteString("<\\/style")
		pos = idx + len("</style")
		next := strings.Index(lower[pos:], "</style")
		if next == -1 {
			break
		}
		idx = pos + next
	}
	b.WriteString(css[pos:])
	return b.String()
}

func (a *App) handleIndex(w http.ResponseWriter, r *http.Request) {
	if a.tryServeStatic(w, r) {
		return
	}

	ctx := goxrt.NewContext()
	ctx.ReqCtx = r.Context()
	// SSR renders once: refuse background ctx.Update calls so they cannot race this
	// render. The WebSocket session mounts its own component instance afterwards.
	ctx.OnUpdate = func(func()) bool { return false }
	ctx.SetLocation(r.URL.Path, r.URL.RawQuery)
	ctx.InitViewportFromHeaders(r.UserAgent(), r.Header.Get("Sec-CH-UA-Mobile"))

	var comp goxrt.Component
	if a.Router != nil {
		match := a.Router.Match(r.URL.Path)
		if match.RedirectTo != "" {
			http.Redirect(w, r, match.RedirectTo, http.StatusFound)
			return
		}
		for _, g := range match.Guards {
			if redir, ok := g(r.Context()); !ok {
				if redir == "" {
					redir = "/"
				}
				http.Redirect(w, r, redir, http.StatusFound)
				return
			}
		}
		comp = a.Router.RootComponent(ctx)
	} else {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		comp = a.Factory(ctx)
	}

	ctx.BeginRender()
	body := getRenderBuffer()
	// Registered before the gzip writer's deferred Close, so body goes back to
	// the pool only after the page (which formats body.Bytes() synchronously)
	// has been written and flushed.
	defer putRenderBuffer(body)
	err := comp.Render(body)
	ctx.EndRender()
	if err != nil {
		log.Printf("gox render error: %v", err)
		msg := "internal server error"
		if a.DevMode {
			msg = "render error: " + err.Error()
		}
		http.Error(w, msg, http.StatusInternalServerError)
		return
	}
	dynCSS := ctx.CollectedCSS()
	docTitle := a.formatTitle(ctx.CurrentTitle())
	status := ctx.CurrentStatus()

	transitionMode := normalizeTransitionMode(a.Transitions)
	css := defaultBaseCSS
	if a.Router != nil {
		if vtCSS := viewTransitionCSS(transitionMode); vtCSS != "" {
			css += "\n" + vtCSS
		}
	}
	if a.Styles != "" {
		css += "\n" + a.Styles
	}
	if styled, ok := comp.(goxrt.StyledComponent); ok {
		if compCSS := styled.Styles(); compCSS != "" {
			if css != "" {
				css += "\n"
			}
			css += compCSS
		}
	}

	rootAttr := ""
	if a.DevMode {
		rootAttr += ` data-gox-dev="1"`
	}
	if a.Router != nil && (transitionMode == "fade" || transitionMode == "slide") {
		rootAttr += fmt.Sprintf(` data-gox-transitions=%q`, transitionMode)
	}
	// client.js keeps this current (connecting, connected, reconnecting); starting it in the
	// SSR markup lets CSS such as an offline banner key off it before any JS runs.
	rootAttr += ` data-gox-state="connecting"`
	if ctx.UsesViewport() {
		rootAttr += ` data-gox-viewport="1"`
	}

	tags := a.mergedHeadTags(ctx.CurrentHeadTags())
	pageHead := renderHead(tags, "")
	digest := ssrDigest(strings.ToValidUTF8(body.String(), "\uFFFD"), dynCSS, docTitle, pageHead)

	extraHead := ""
	if strings.TrimSpace(pageHead) != "" {
		extraHead = "\n  " + renderHead(tags, goxHeadMarker)
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Add("Vary", "Accept-Encoding")
	var out io.Writer = w
	if acceptsGzip(r) && w.Header().Get("Content-Encoding") == "" {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Del("Content-Length")
		zw := gzipWriterPool.Get().(*gzip.Writer)
		zw.Reset(w)
		defer func() {
			_ = zw.Close()
			zw.Reset(io.Discard)
			gzipWriterPool.Put(zw)
		}()
		out = zw
	}
	w.WriteHeader(status)
	components := ""
	if goxrt.ClientScript() != "" {
		components = `<script src="/_gox/components.js"></script>` + "\n  "
	}
	fmt.Fprintf(out, `<!DOCTYPE html>
<html lang="%s">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1" />
  <title>%s</title>%s
  <style>%s</style>
  <style id="gox-dynamic-styles">%s</style>
  <meta name="gox-ssr" content="%s" />
</head>
<body>
  <div id="gox-root"%s>%s</div>
  <div id="gox-route-live-region" class="gox-visually-hidden" role="status" aria-live="polite" aria-atomic="true"></div>
  %s<script src="/_gox/client.js"></script>
</body>
</html>`, html.EscapeString(a.docLang()), html.EscapeString(docTitle), extraHead, escapeStyleContent(css), escapeStyleContent(dynCSS), digest, rootAttr, body.Bytes(), components)
}
