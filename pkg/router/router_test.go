package router

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"
	"testing"

	goxrt "github.com/newoxanamerym/GoVex/pkg/runtime"
	"github.com/newoxanamerym/GoVex/pkg/styles"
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
