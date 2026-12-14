package router

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	goxrt "github.com/newoxanamerym/GoVex/pkg/runtime"
)

func TestRedirectLoopErrorAndExternalRedirect(t *testing.T) {
	// A cycle of route redirects must surface as an error, not a silent 404.
	loop := NewTree()
	if err := loop.Redirect("/a", "/b"); err != nil {
		t.Fatal(err)
	}
	if err := loop.Redirect("/b", "/a"); err != nil {
		t.Fatal(err)
	}
	ctx := goxrt.NewContext()
	ctx.SetLocation("/a", "")
	var buf bytes.Buffer
	ctx.BeginRender()
	err := loop.RootComponent(ctx).Render(&buf)
	ctx.EndRender()
	if err == nil || !strings.Contains(err.Error(), "redirect loop") {
		t.Fatalf("expected redirect loop error, got err=%v status=%d", err, ctx.CurrentStatus())
	}

	// An external https redirect must leave the router: no 404, no rewritten
	// path, and OnNavigate receives the full URL.
	ext := NewTree()
	if err := ext.Redirect("/login-ext", "https://example.com/login"); err != nil {
		t.Fatal(err)
	}
	ctx = goxrt.NewContext()
	ctx.SetLocation("/login-ext", "")
	var navigated string
	ctx.OnNavigate = func(target string, _ bool) { navigated = target }
	buf.Reset()
	ctx.BeginRender()
	err = ext.RootComponent(ctx).Render(&buf)
	ctx.EndRender()
	if err != nil {
		t.Fatalf("expected external redirect to return cleanly, got err=%v", err)
	}
	if navigated != "https://example.com/login" {
		t.Fatalf("expected OnNavigate with external URL, got %q", navigated)
	}
	if ctx.CurrentStatus() == 404 || ctx.CurrentPath() != "/login-ext" {
		t.Fatalf("expected external redirect to skip 404 and keep path, got status=%d path=%q", ctx.CurrentStatus(), ctx.CurrentPath())
	}

	// A guard that sends the visitor to an external https URL takes the same
	// path as a route Redirect: no 404, path kept, OnNavigate gets the full URL.
	guarded := NewTree()
	page := func(_ *goxrt.Context, _ *Nav, _ Params) (goxrt.Component, bool) {
		return &testViewComp{fn: func(w io.Writer) error {
			_, err := io.WriteString(w, "private")
			return err
		}}, true
	}
	guard := func(_ context.Context) (string, bool) { return "https://example.com/sso", false }
	if err := guarded.Add("/private", page, WithGuards(guard)); err != nil {
		t.Fatal(err)
	}
	ctx = goxrt.NewContext()
	ctx.SetLocation("/private", "")
	navigated = ""
	ctx.OnNavigate = func(target string, _ bool) { navigated = target }
	buf.Reset()
	ctx.BeginRender()
	err = guarded.RootComponent(ctx).Render(&buf)
	ctx.EndRender()
	if err != nil {
		t.Fatalf("expected external guard redirect to return cleanly, got err=%v", err)
	}
	if navigated != "https://example.com/sso" {
		t.Fatalf("expected OnNavigate with external guard URL, got %q", navigated)
	}
	if ctx.CurrentStatus() == 404 || ctx.CurrentPath() != "/private" {
		t.Fatalf("expected external guard redirect to skip 404 and keep path, got status=%d path=%q", ctx.CurrentStatus(), ctx.CurrentPath())
	}
	if strings.Contains(buf.String(), "private") {
		t.Fatalf("expected guarded page not to render, got %q", buf.String())
	}
}
