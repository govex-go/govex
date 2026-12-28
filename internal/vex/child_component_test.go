package vex

import (
	"strings"
	"testing"
)

func TestChildComponentGetsContext(t *testing.T) {
	src := `mod app

import "govex/runtime"

component Child(%s *runtime.Context, title string) {
	return <p>{title}{%s.CurrentPath()}</p>
}

export component App() {
	return <div><Child title="Hi" /></div>
}
`
	for _, name := range []string{"ctx", "c"} {
		code, err := CompileSource(strings.ReplaceAll(src, "%s", name), DefaultOptions())
		if err != nil {
			t.Fatalf("parameter %s: %v", name, err)
		}
		if !strings.Contains(string(code), `newChild(ctx, ctx, "Hi")`) {
			t.Errorf("parameter %s: the context is not passed on:\n%s", name, code)
		}
		if strings.Contains(string(code), "ctx *goxrt.Context, ctx ") {
			t.Errorf("parameter %s: two parameters are called ctx:\n%s", name, code)
		}
	}
}

func TestContentInsideComponentIsAnError(t *testing.T) {
	compile := func(inside string) error {
		_, err := CompileSource(`mod app

component Card(title string) {
	return <p>{title}</p>
}

export component App() {
	state n = 1
	return (
		<div>
			<Card title="Hi">`+inside+`</Card>
		</div>
	)
}
`, DefaultOptions())
		return err
	}
	for _, inside := range []string{"<p>body</p>", "text", "{n}", "@go(if n > 0 { <p>body</p> })"} {
		err := compile(inside)
		if err == nil || !strings.Contains(err.Error(), "E034") || !strings.Contains(err.Error(), `"Card"`) || !strings.Contains(err.Error(), ":11") {
			t.Errorf("content %q: want E034 for Card on line 11, got %v", inside, err)
		}
	}
	for _, inside := range []string{"", "\n\t\t\t"} {
		if err := compile(inside); err != nil {
			t.Errorf("content %q: %v", inside, err)
		}
	}
}

func TestComponentChildrenSlotCompilation(t *testing.T) {
	src := `mod app

import "govex/runtime"

export component Card(title string, children runtime.Children = nil) {
	return (
		<div class="card">
			<h2>{title}</h2>
			<div class="body">{children}</div>
		</div>
	)
}

export component App() {
	state n = 1
	return (
		<div>
			<Card title="Filled"><p>Count: {n}</p></Card>
			<Card title="Empty" />
		</div>
	)
}
`
	code, err := CompileSource(src, DefaultOptions())
	if err != nil {
		t.Fatalf("CompileSource failed: %v", err)
	}
	s := string(code)
	for _, want := range []string{
		"func (c *CardComponent) SetChildren(ch goxrt.Children)",
		"goxrt.RenderChildren(__w, children)",
		"ctx.RenderChildWithChildren(__w, ",
		"goxrt.PropsSig(\"Filled\")",
		"goxrt.PropsSig(\"Empty\")",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("compiled output missing %q:\n%s", want, s)
		}
	}
}
