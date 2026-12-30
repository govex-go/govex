package router

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"
	"testing"

	goxrt "github.com/govex-go/govex/pkg/runtime"
	"github.com/govex-go/govex/pkg/styles"
)

type testViewComp struct {
	fn func(w io.Writer) error
}

func (c *testViewComp) Render(w io.Writer) error { return c.fn(w) }

type styledViewComp struct {
	fn  func(w io.Writer) error
	css string
}

func (c *styledViewComp) Render(w io.Writer) error { return c.fn(w) }
func (c *styledViewComp) Styles() string           { return c.css }

func TestRadixTreeMatchingAndPrecedence(t *testing.T) {
	tree := NewTree()

	mk := func(label string) PageFactory {
		return func(_ *goxrt.Context, _ *Nav, _ Params) (goxrt.Component, bool) {
			return &testViewComp{fn: func(w io.Writer) error {
				_, err := io.WriteString(w, label)
				return err
			}}, true
		}
	}

	if err := tree.Add("/", mk("home")); err != nil {
		t.Fatal(err)
	}
	if err := tree.Add("/projects/new", mk("project-new")); err != nil {
		t.Fatal(err)
	}
	if err := tree.Add("/projects/{id}", mk("project-detail")); err != nil {
		t.Fatal(err)
	}
	if err := tree.Add("/projects/{id}/edit", mk("project-edit")); err != nil {
		t.Fatal(err)
	}
	if err := tree.Add("/docs/{path...}", mk("docs")); err != nil {
		t.Fatal(err)
	}
	if err := tree.Redirect("/home", "/"); err != nil {
		t.Fatal(err)
	}

	// Conflicting parameter names at the same level must error
	if err := tree.Add("/projects/{slug}", mk("conflict")); err == nil {
		t.Fatalf("expected conflict error for /projects/{slug} vs /projects/{id}")
	}
	// Duplicate static route must error
	if err := tree.Add("/projects/new", mk("dup")); err == nil {
		t.Fatalf("expected duplicate route error for /projects/new")
	}

	// Static takes precedence over {id}
	if m := tree.Match("/projects/new/"); !m.Matched || m.Pattern != "/projects/new" {
		t.Fatalf("expected static /projects/new match, got %+v", m)
	}

	// Parameter extraction
	if m := tree.Match("/projects/field-notes?tab=overview"); !m.Matched || m.Params["id"] != "field-notes" {
		t.Fatalf("expected id=field-notes, got %+v", m)
	}

	// Deep parameterized route
	if m := tree.Match("/projects/42/edit"); !m.Matched || m.Params["id"] != "42" {
		t.Fatalf("expected /projects/{id}/edit match with id=42, got %+v", m)
	}

	// Catch-all wildcard
	if m := tree.Match("/docs/routing/radix-tree"); !m.Matched || m.Params["path"] != "routing/radix-tree" {
		t.Fatalf("expected path=routing/radix-tree, got %+v", m)
	}

	// Redirect
	if m := tree.Match("/home"); !m.Matched || m.RedirectTo != "/" {
		t.Fatalf("expected redirect to /, got %+v", m)
	}

	// Miss
	if m := tree.Match("/does-not-exist"); m.Matched {
		t.Fatalf("expected miss for /does-not-exist, got %+v", m)
	}
}

func TestMountLayoutsGuardsPersistentStateAndTitle(t *testing.T) {
	main := NewTree()
	admin := NewTree()

	type authKey struct{}
	requireAdmin := func(ctx context.Context) (string, bool) {
		if ok, _ := ctx.Value(authKey{}).(bool); !ok {
			return "/denied", false
		}
		return "", true
	}

	var mainLayoutMounts int
	mainLayout := LayoutEntry{
		Key: "Main",
		Factory: func(ctx *goxrt.Context) goxrt.Component {
			mainLayoutMounts++
			n := mainLayoutMounts
			return &testViewComp{fn: func(w io.Writer) error {
				if _, err := fmt.Fprintf(w, "<shell data-mounts=\"%d\">", n); err != nil {
					return err
				}
				if err := NewOutlet(ctx).Render(w); err != nil {
					return err
				}
				_, err := io.WriteString(w, "</shell>")
				return err
			}}
		},
	}

	var adminLayoutMounts int
	adminLayout := LayoutEntry{
		Key: "AdminShell",
		Factory: func(ctx *goxrt.Context) goxrt.Component {
			adminLayoutMounts++
			Use(ctx).SetTitle("Admin Layout")
			return &testViewComp{fn: func(w io.Writer) error {
				if _, err := io.WriteString(w, "<aside>"); err != nil {
					return err
				}
				if err := NewOutlet(ctx).Render(w); err != nil {
					return err
				}
				_, err := io.WriteString(w, "</aside>")
				return err
			}}
		},
	}

	_ = admin.Add("/", func(ctx *goxrt.Context, nav *Nav, _ Params) (goxrt.Component, bool) {
		nav.SetTitle("Admin Dashboard")
		return &styledViewComp{
			css: ".admin-card{padding:8px}",
			fn: func(w io.Writer) error {
				_, err := io.WriteString(w, "<p>dash</p>")
				return err
			},
		}, true
	})
	_ = admin.Add("/users/{id}", func(_ *goxrt.Context, nav *Nav, p Params) (goxrt.Component, bool) {
		if p["id"] == "bad" {
			return nil, false
		}
		nav.SetTitle("User " + p["id"])
		return &testViewComp{fn: func(w io.Writer) error {
			_, err := fmt.Fprintf(w, "<p>user:%s</p>", p["id"])
			return err
		}}, true
	})

	_ = main.Add("/denied", func(_ *goxrt.Context, nav *Nav, _ Params) (goxrt.Component, bool) {
		nav.SetTitle("Denied")
		return &testViewComp{fn: func(w io.Writer) error {
			_, err := io.WriteString(w, "<p>denied</p>")
			return err
		}}, true
	}, WithLayouts(mainLayout))

	if err := main.Mount("/admin", admin, WithLayouts(mainLayout, adminLayout), WithGuards(requireAdmin)); err != nil {
		t.Fatal(err)
	}
	main.NotFound(func(_ *goxrt.Context, nav *Nav, _ Params) (goxrt.Component, bool) {
		nav.SetTitle("Missing")
		return &testViewComp{fn: func(w io.Writer) error {
			_, err := io.WriteString(w, "<p>404</p>")
			return err
		}}, true
	}, mainLayout)

	// 1. Blocked by guard when ReqCtx has no admin flag -> redirects to /denied
	ctx := goxrt.NewContext()
	ctx.SetLocation("/admin", "")
	root := main.RootComponent(ctx)

	render := func() string {
		ctx.BeginRender()
		var buf bytes.Buffer
		if err := root.Render(&buf); err != nil {
			t.Fatal(err)
		}
		ctx.EndRender()
		return buf.String()
	}

	if out := render(); !strings.Contains(out, "<p>denied</p>") || ctx.CurrentTitle() != "Denied" {
		t.Fatalf("expected guard redirect to /denied with title Denied, got html=%s title=%q", out, ctx.CurrentTitle())
	}

	// 2. Authorized access renders nested layouts, child page wins SetTitle over AdminShell, CSS collected
	ctx.ReqCtx = context.WithValue(context.Background(), authKey{}, true)
	Use(ctx).Go("/admin")
	out := render()
	if out != `<shell data-mounts="1"><aside><p>dash</p></aside></shell>` {
		t.Fatalf("unexpected nested layout HTML: %s", out)
	}
	if ctx.CurrentTitle() != "Admin Dashboard" {
		t.Fatalf("expected child SetTitle to override parent layout, got %q", ctx.CurrentTitle())
	}
	if !strings.Contains(ctx.CollectedCSS(), ".admin-card{padding:8px}") {
		t.Fatalf("expected styled component CSS collected, got %q", ctx.CollectedCSS())
	}

	// 3. Navigate within same layout: layout mount counts stay 1 (state preserved!)
	Use(ctx).Go("/admin/users/7")
	out = render()
	if out != `<shell data-mounts="1"><aside><p>user:7</p></aside></shell>` {
		t.Fatalf("expected persistent layouts across navigation, got %s", out)
	}

	// 4. Invalid param triggers 404 fallback
	Use(ctx).Go("/admin/users/bad")
	out = render()
	if !strings.Contains(out, "<p>404</p>") || ctx.CurrentStatus() != 404 {
		t.Fatalf("expected 404 fallback on invalid param, got status=%d html=%s", ctx.CurrentStatus(), out)
	}
}

func TestLinkActiveRequiresRoutePath(t *testing.T) {
	ctx := goxrt.NewContext()
	ctx.SetLocation("/", "")
	for _, tc := range []struct {
		to, target string
		active     bool
	}{
		{"#section", "", false},
		{"?tab=2", "", false},
		{"https://example.org", "", false},
		{"/", "_blank", false},
		{"/?tab=2#section", "", true},
	} {
		for _, exact := range []bool{false, true} {
			var buf bytes.Buffer
			props := LinkProps{To: tc.to, Target: tc.target, Exact: exact, ActiveClass: "selected", ActiveStyle: styles.Style{Color: "#fff"}}
			if err := NewLink(ctx, props, nil).Render(&buf); err != nil {
				t.Fatal(err)
			}
			html := buf.String()
			for _, marker := range []string{`aria-current="page"`, "selected", "style="} {
				if strings.Contains(html, marker) != tc.active {
					t.Errorf("exact=%v: expected %q present=%v in %s", exact, marker, tc.active, html)
				}
			}
		}
	}
}

func TestNavQueryKeepsValidPairsAroundInvalidEscape(t *testing.T) {
	ctx := goxrt.NewContext()
	ctx.SetLocation("/search", "tag=one&broken=%zz&tag=two&view=grid")
	nav := Use(ctx)

	if got := nav.Query("view"); got != "grid" {
		t.Fatalf("Query(view) = %q, want grid", got)
	}
	values := nav.QueryValues()
	if got := values["tag"]; len(got) != 2 || got[0] != "one" || got[1] != "two" {
		t.Fatalf("tag values = %q, want [one two]", got)
	}
	if values.Has("broken") {
		t.Fatal("malformed pair was retained")
	}
}

func TestNavLinkAndOutlet(t *testing.T) {
	ctx := goxrt.NewContext()
	ctx.SetLocation("/projects/42", "tab=settings")
	nav := Use(ctx)

	if nav.Query("tab") != "settings" {
		t.Fatalf("Query(tab) = %q, want settings", nav.Query("tab"))
	}
	if !nav.IsActive("/projects") || nav.IsActive("/") || nav.IsActive("/about") {
		t.Fatalf("unexpected IsActive results on /projects/42")
	}

	linkStyle := styles.Style{Color: "#444"}
	activeStyle := styles.Style{Color: "#fff", Bg: "#111"}

	ctx.BeginRender()
	var buf bytes.Buffer
	err := NewLink(ctx, LinkProps{
		To:          "/projects",
		Class:       "nav-item",
		ActiveClass: "is-active",
		Style:       linkStyle,
		ActiveStyle: activeStyle,
	}, func(w io.Writer) error {
		_, err := io.WriteString(w, "Projects")
		return err
	}).Render(&buf)
	ctx.EndRender()
	if err != nil {
		t.Fatal(err)
	}
	got := buf.String()
	if !strings.Contains(got, `href="/projects"`) || !strings.Contains(got, `data-gox-link="1"`) || !strings.Contains(got, `aria-current="page"`) || !strings.Contains(got, "is-active") {
		t.Fatalf("unexpected active internal link HTML: %s", got)
	}

	// External link must not attach data-gox-link
	buf.Reset()
	if err := NewLink(ctx, LinkProps{To: "https://golang.org"}, func(w io.Writer) error {
		_, err := io.WriteString(w, "Go")
		return err
	}).Render(&buf); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "data-gox-link") {
		t.Fatalf("external link must not have data-gox-link: %s", buf.String())
	}

	// NoFocus opts an internal link's SPA navigation out of client.js focus
	// movement (data-gox-no-focus="1"); it is never emitted for external
	// links, which do not navigate in-page at all.
	buf.Reset()
	if err := NewLink(ctx, LinkProps{To: "/about", NoFocus: true}, func(w io.Writer) error {
		_, err := io.WriteString(w, "About")
		return err
	}).Render(&buf); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), `data-gox-no-focus="1"`) {
		t.Fatalf("expected data-gox-no-focus on NoFocus internal link: %s", buf.String())
	}
	buf.Reset()
	if err := NewLink(ctx, LinkProps{To: "https://golang.org", NoFocus: true}, func(w io.Writer) error {
		_, err := io.WriteString(w, "Go")
		return err
	}).Render(&buf); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "data-gox-no-focus") {
		t.Fatalf("external NoFocus link must not have data-gox-no-focus: %s", buf.String())
	}
}

func TestNavIsExactAndFragments(t *testing.T) {
	ctx := goxrt.NewContext()
	ctx.Navigate("/projects/123?tab=log#top", false)
	nav := Use(ctx)
	if nav.Path() != "/projects/123" || nav.Query("tab") != "log" {
		t.Fatalf("fragment leaked into the location: %q %q", nav.Path(), nav.Query("tab"))
	}
	if !nav.IsActive("/projects") || nav.IsExact("/projects") || !nav.IsExact("/projects/123#end") {
		t.Fatal("IsExact must match the path only, and never subpaths")
	}

	for _, exact := range []bool{false, true} {
		var b strings.Builder
		if err := NewLink(ctx, LinkProps{To: "/projects", Exact: exact}, nil).Render(&b); err != nil {
			t.Fatal(err)
		}
		if active := strings.Contains(b.String(), `aria-current="page"`); active == exact {
			t.Errorf("exact=%t: active=%t", exact, active)
		}
	}
}

func TestNavigationWithSeparatorsInParams(t *testing.T) {
	tree := NewTree()
	mounts := 0
	err := tree.Add("/{a}/{b}", func(_ *goxrt.Context, nav *Nav, p Params) (goxrt.Component, bool) {
		mounts++
		nav.SetTitle(p["b"])
		return &testViewComp{fn: func(w io.Writer) error {
			_, err := io.WriteString(w, p["b"])
			return err
		}}, true
	})
	if err != nil {
		t.Fatal(err)
	}
	// Both parameter sets used to serialize as a=x&b=y&b=z.
	h, err := MountTestRouter(tree, "/x/y&b=z", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Navigate("/x&b=y/z"); err != nil {
		t.Fatal(err)
	}
	if h.RenderedHTML() != "z" || h.Title() != "z" {
		t.Fatalf("stale page after navigation: html=%q title=%q", h.RenderedHTML(), h.Title())
	}
	if err := h.Render(); err != nil {
		t.Fatal(err)
	}
	if mounts != 2 {
		t.Fatalf("expected one mount per parameter set, got %d", mounts)
	}
}

func TestLayoutKeepAlivePreservesLRUAndPurgesOnExit(t *testing.T) {
	tree := NewTree()
	mounts := map[string]int{}

	mainLayout := LayoutEntry{
		Key:       "Main",
		KeepAlive: 2,
		Factory: func(ctx *goxrt.Context) goxrt.Component {
			mounts["Main"]++
			return &testViewComp{fn: func(w io.Writer) error {
				return NewOutlet(ctx).Render(w)
			}}
		},
	}
	addPage := func(pattern, name string, opts ...RouteOption) {
		if err := tree.Add(pattern, func(ctx *goxrt.Context, nav *Nav, _ Params) (goxrt.Component, bool) {
			mounts[name]++
			n := mounts[name]
			nav.SetTitle("Title " + name)
			return &testViewComp{fn: func(w io.Writer) error {
				_, err := fmt.Fprintf(w, "%s#%d", name, n)
				return err
			}}, true
		}, opts...); err != nil {
			t.Fatal(err)
		}
	}
	addPage("/login", "Login")
	addPage("/a", "A", WithLayouts(mainLayout))
	addPage("/b", "B", WithLayouts(mainLayout))
	addPage("/c", "C", WithLayouts(mainLayout))

	h, err := MountTestRouter(tree, "/a", nil)
	if err != nil {
		t.Fatal(err)
	}
	if h.RenderedHTML() != "A#1" {
		t.Fatalf("initial /a = %q, want A#1", h.RenderedHTML())
	}

	// Visit /b then return to /a: A must still be instance #1.
	if err := h.Navigate("/b"); err != nil {
		t.Fatal(err)
	}
	if h.RenderedHTML() != "B#1" {
		t.Fatalf("/b = %q, want B#1", h.RenderedHTML())
	}
	if err := h.Navigate("/a"); err != nil {
		t.Fatal(err)
	}
	if h.RenderedHTML() != "A#1" {
		t.Fatalf("return to /a = %q, want preserved A#1", h.RenderedHTML())
	}
	if h.Title() != "Title A" {
		t.Fatalf("return to /a title = %q, want %q", h.Title(), "Title A")
	}

	// Visit /c: LRU cap is 2, so /b (least recently used) is evicted while /a and /c stay alive.
	if err := h.Navigate("/c"); err != nil {
		t.Fatal(err)
	}
	if h.RenderedHTML() != "C#1" {
		t.Fatalf("/c = %q, want C#1", h.RenderedHTML())
	}
	if err := h.Navigate("/a"); err != nil {
		t.Fatal(err)
	}
	if h.RenderedHTML() != "A#1" {
		t.Fatalf("return to /a after /c = %q, want preserved A#1", h.RenderedHTML())
	}
	if err := h.Navigate("/b"); err != nil {
		t.Fatal(err)
	}
	if h.RenderedHTML() != "B#2" {
		t.Fatalf("return to evicted /b = %q, want remounted B#2", h.RenderedHTML())
	}

	// Leave Main layout to /login: Main and all kept pages must be purged immediately.
	if err := h.Navigate("/login"); err != nil {
		t.Fatal(err)
	}
	if h.RenderedHTML() != "Login#1" {
		t.Fatalf("/login = %q, want Login#1", h.RenderedHTML())
	}
	if err := h.Navigate("/a"); err != nil {
		t.Fatal(err)
	}
	if h.RenderedHTML() != "A#2" || mounts["Main"] != 2 {
		t.Fatalf("after exiting Main, /a=%q Main mounts=%d, want A#2 and 2", h.RenderedHTML(), mounts["Main"])
	}
}

func TestKeepAliveRestoresPageHeadBeforeRender(t *testing.T) {
	tree := NewTree()
	layout := LayoutEntry{
		Key: "Main", KeepAlive: 2,
		Factory: func(ctx *goxrt.Context) goxrt.Component {
			ctx.SetMeta("layout", "mounted")
			return &testViewComp{fn: func(w io.Writer) error {
				return NewOutlet(ctx).Render(w)
			}}
		},
	}
	mounts := map[string]int{}
	err := tree.Add("/{id}", func(ctx *goxrt.Context, nav *Nav, p Params) (goxrt.Component, bool) {
		id := p["id"]
		mounts[id]++
		if mounts[id] == 1 {
			nav.SetTitle(id)
			nav.SetMeta("description", id)
			nav.SetProperty("og:title", id)
			nav.SetCanonical("https://example.com/" + id)
			ctx.SetHeadHTML(`<link rel="alternate" href="/feed">`)
		}
		return &testViewComp{fn: func(w io.Writer) error {
			if value := nav.Query("override"); value != "" {
				nav.SetTitle(value)
				nav.SetMeta("description", value)
			}
			return nil
		}}, true
	}, WithLayouts(layout))
	if err != nil {
		t.Fatal(err)
	}
	h, err := MountTestRouter(tree, "/a", nil)
	if err != nil {
		t.Fatal(err)
	}
	check := func(title, head string) {
		t.Helper()
		if h.Title() != title || h.HeadHTML() != head {
			t.Fatalf("%s: title = %q, head = %q, want %q and %q", h.Path(), h.Title(), h.HeadHTML(), title, head)
		}
	}
	visit := func(path string) {
		t.Helper()
		if err := h.Navigate(path); err != nil {
			t.Fatal(err)
		}
	}
	head := func(id, description string) string {
		return fmt.Sprintf(`<meta name="description" content="%s" />
<meta property="og:title" content="%s" />
<link rel="canonical" href="https://example.com/%s" />
<link rel="alternate" href="/feed">`, description, id, id)
	}
	check("a", head("a", "a")+"\n"+`<meta name="layout" content="mounted" />`)
	visit("/b")
	check("b", head("b", "b"))
	visit("/a")
	check("a", head("a", "a"))
	visit("/a?override=updated")
	check("updated", head("a", "updated"))
	visit("/b")
	visit("/a")
	check("a", head("a", "a"))

	// Evict /b, then remount it without metadata.
	visit("/c")
	visit("/b")
	check("", "")
}
