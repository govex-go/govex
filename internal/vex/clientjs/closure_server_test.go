package clientjs_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/newoxanamerym/GoVex/internal/parser"
	"github.com/newoxanamerym/GoVex/internal/vex"
	"github.com/newoxanamerym/GoVex/internal/vex/clientjs"
)

// A local closure that calls a server func becomes async; its callers must await it
// inside handlers, and must not call it during render.
func TestLocalClosureServerCallPropagatesAsync(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	repo, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	write("go.mod", fmt.Sprintf("module closuretest\n\ngo 1.24\n\nrequire github.com/newoxanamerym/GoVex v0.0.0\nreplace github.com/newoxanamerym/GoVex => %s\n", repo))

	goxSrc := `mod app

server func Echo(msg string) (string, error) {
	return "echo:" + msg, nil
}

export component HandlerPage() {
	state text = "hi"
	helper := func() {
		res, err := Echo(text)
		if err == nil {
			text = res
		}
	}
	click := func() { helper() }
	return (<button type="button" onClick={click}>{text}</button>)
}

export component RenderPage() {
	state text = "hi"
	helper := func() {
		res, err := Echo(text)
		if err == nil {
			text = res
		}
	}
	helper()
	return (<p>{text}</p>)
}
`
	f, err := parser.Parse(goxSrc)
	if err != nil {
		t.Fatal(err)
	}
	goCode, err := vex.Compile(f, vex.Options{Format: true})
	if err != nil {
		t.Fatal(err)
	}
	write("app_gox.go", string(goCode))

	pkgs, err := clientjs.TranslateDir(dir, dir, append(os.Environ(), "GOWORK=off"))
	if err != nil {
		t.Fatalf("TranslateDir: %v", err)
	}
	if len(pkgs) != 1 {
		t.Fatalf("expected 1 package, got %d", len(pkgs))
	}
	byName := map[string]clientjs.Component{}
	for _, c := range pkgs[0].Components {
		byName[c.Name] = c
	}

	handler := byName["NewHandlerPage"]
	if handler.JS == "" || len(handler.Reasons) > 0 {
		t.Fatalf("expected NewHandlerPage translated cleanly, got Reasons=%v", handler.Reasons)
	}
	for _, want := range []string{"let click = async () =>", "await helper("} {
		if !strings.Contains(handler.JS, want) {
			t.Errorf("expected %q in NewHandlerPage JS:\n%s", want, handler.JS)
		}
	}

	render := byName["NewRenderPage"]
	if render.JS != "" || len(render.Reasons) == 0 {
		t.Fatalf("expected NewRenderPage to stay on server when an async closure runs during render, got JS=%q Reasons=%v", render.JS, render.Reasons)
	}
}
