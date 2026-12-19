package clientjs_test

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/newoxanamerym/GoVex/internal/parser"
	"github.com/newoxanamerym/GoVex/internal/vex"
	"github.com/newoxanamerym/GoVex/internal/vex/clientjs"
)

// Two packages that share the Go package name ui must not share component keys.
func TestSamePackageNameDifferentImportPaths(t *testing.T) {
	dir := t.TempDir()
	repo, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "go.mod"), fmt.Sprintf("module coll\n\ngo 1.24\n\nrequire github.com/newoxanamerym/GoVex v0.0.0\nreplace github.com/newoxanamerym/GoVex => %s\n", repo))
	compile := func(rel, src string) {
		t.Helper()
		f, err := parser.Parse(src)
		if err != nil {
			t.Fatal(err)
		}
		code, err := vex.Compile(f, vex.Options{Format: true})
		if err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(dir, rel), string(code))
	}
	// a/ui.Label runs in the browser.
	compile("a/label_gox.go", `mod ui

export component Label(text string) {
	return (<b>{text}</b>)
}
`)
	// b/ui.Label stays on the server, so b/ui.Card, which renders it, must too.
	compile("b/card_gox.go", `mod ui

var secretKey = "top-secret"

component Label(text string) {
	return (<p>{secretKey}{text}</p>)
}

export component Card() {
	return (<div><Label text="hi" /></div>)
}
`)
	pkgs, err := clientjs.TranslateDir(dir, dir, env())
	if err != nil {
		t.Fatalf("TranslateDir: %v", err)
	}
	var a, b *clientjs.Package
	for i := range pkgs {
		switch pkgs[i].ImportPath {
		case "coll/a":
			a = &pkgs[i]
		case "coll/b":
			b = &pkgs[i]
		}
	}
	if a == nil || b == nil {
		t.Fatalf("expected packages coll/a and coll/b, got %+v", pkgs)
	}
	for _, c := range b.Components {
		if c.Name != "NewCard" {
			continue
		}
		if c.JS != "" {
			t.Errorf("b/ui.Card renders the server-only b/ui.Label but was translated; Children=%v Reasons=%v", c.Children, c.Reasons)
		}
		if want := "uses server-only child component coll/b.Label"; !strings.Contains(strings.Join(c.Reasons, "\n"), want) {
			t.Errorf("b/ui.Card reasons = %v, want %q", c.Reasons, want)
		}
	}

	// The registrations of a/ui.Label and b/ui.Label must use different keys.
	var keys []string
	for _, p := range []*clientjs.Package{a, b} {
		for _, c := range p.Components {
			if strings.EqualFold(strings.TrimPrefix(strings.TrimPrefix(c.Name, "New"), "new"), "Label") {
				c.JS = "function " + c.Name + "() {}"
				reg := clientjs.Register(*p, c, "// header")
				key := ""
				for _, line := range strings.Split(reg, "\n") {
					if strings.HasSuffix(strings.TrimSpace(line), `.Label",`) {
						key = strings.TrimSpace(line)
					}
				}
				keys = append(keys, key)
			}
		}
	}
	if len(keys) != 2 {
		t.Fatalf("expected two Label components, got %d", len(keys))
	}
	if keys[0] != `"coll/a.Label",` || keys[1] != `"coll/b.Label",` {
		t.Errorf("registrations do not key by import path: %s, %s", keys[0], keys[1])
	}
}
