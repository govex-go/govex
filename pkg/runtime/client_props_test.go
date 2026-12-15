package runtime

import (
	"fmt"
	"io"
	"math"
	"strings"
	"testing"
)

func TestClientProps(t *testing.T) {
	type label string
	for _, tc := range []struct {
		vals []any
		want string
		ok   bool
	}{
		{[]any{"<b> & \"x\"", 3, int64(-4), 1.5, true}, `["<b> & \"x\"",3,-4,1.5,true]`, true},
		{[]any{label("named")}, `["named"]`, true},
		{[]any{1<<53 - 1}, `[9007199254740991]`, true},
		{[]any{1 << 53}, "", false},
		{[]any{int64(-1 << 53)}, "", false},
		{[]any{math.Inf(1)}, "", false},
		{[]any{math.NaN()}, "", false},
		{[]any{"\xff"}, "", false},
		{[]any{[]string{"a"}}, "", false},
		{[]any{NewContext()}, "", false},
		{[]any{}, `[]`, true},
	} {
		got, ok := clientProps(tc.vals)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("clientProps(%#v) = %s, %v; want %s, %v", tc.vals, got, ok, tc.want, tc.ok)
		}
	}
}

type clientPropsChild struct{ label string }

func (c *clientPropsChild) Render(w io.Writer) error {
	_, err := fmt.Fprintf(w, "<b>%s</b>", c.label)
	return err
}

func TestRenderChildProps(t *testing.T) {
	RegisterClientProps((*clientPropsChild)(nil), "ui.PropsChild", "function () {}", "const $rt = {};")
	ctx := NewContext()
	made := 0
	render := func(val any) string {
		var b strings.Builder
		err := ctx.RenderChildProps(&b, "k", PropsSig(val), func() (Component, []any) {
			made++
			return &clientPropsChild{fmt.Sprint(val)}, []any{val}
		})
		if err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	first := render("a&b")
	if !strings.Contains(first, `data-gox-client="ui.PropsChild.`) || !strings.Contains(first, `data-gox-client-props="[&#34;a&amp;b&#34;]"`) {
		t.Errorf("first render: %s", first)
	}
	if again := render("a&b"); again != first || made != 1 {
		t.Errorf("same values should reuse the instance and its values: made %d\n%s\n%s", made, first, again)
	}
	if next := render("c"); !strings.Contains(next, `data-gox-client-props="[&#34;c&#34;]"`) || made != 2 {
		t.Errorf("new values: made %d, %s", made, next)
	}
	// JavaScript cannot hold this number, so the server keeps running the instance.
	if big := render(1 << 60); strings.Contains(big, "data-gox-client") {
		t.Errorf("a number past 2^53 should stay on the server: %s", big)
	}
	if again := render(1 << 60); strings.Contains(again, "data-gox-client") || made != 3 {
		t.Errorf("reused instance should stay on the server: made %d, %s", made, again)
	}

	// Registered without RegisterClientProps, a component rendered by RenderChild has no
	// values to send.
	var b strings.Builder
	if err := ctx.RenderChild(&b, "plain", "", func() Component { return &clientPropsChild{"x"} }); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(b.String(), "data-gox-client") {
		t.Errorf("RenderChild without values should render on the server: %s", b.String())
	}
}
