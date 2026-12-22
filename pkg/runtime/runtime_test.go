package runtime

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
)

type stubComp struct {
	id int
}

func (s *stubComp) Render(w io.Writer) error { return nil }

func TestChildReconciliationAndPruning(t *testing.T) {
	ctx := NewContext()
	created := 0

	factory := func() Component {
		created++
		return &stubComp{id: created}
	}

	// Render 1: mounts child A and child B
	ctx.BeginRender()
	a1 := ctx.MountChild("Badge:1", PropsSig("En cours", false), factory)
	b1 := ctx.MountChild("Badge:2", PropsSig("Terminée", true), factory)
	ctx.EndRender()

	if created != 2 || ctx.ChildCount() != 2 {
		t.Fatalf("after render 1: created=%d count=%d, want 2/2", created, ctx.ChildCount())
	}

	// Render 2: same props for A -> reused; changed props for B -> recreated
	ctx.BeginRender()
	a2 := ctx.MountChild("Badge:1", PropsSig("En cours", false), factory)
	b2 := ctx.MountChild("Badge:2", PropsSig("En cours", false), factory)
	ctx.EndRender()

	if a1 != a2 {
		t.Errorf("expected child A to be reused when props unchanged")
	}
	if b1 == b2 {
		t.Errorf("expected child B to be recreated when props changed")
	}
	if created != 3 || ctx.ChildCount() != 2 {
		t.Fatalf("after render 2: created=%d count=%d, want 3/2", created, ctx.ChildCount())
	}

	// Render 3: only A rendered -> B is pruned automatically from RAM
	ctx.BeginRender()
	_ = ctx.MountChild("Badge:1", PropsSig("En cours", false), factory)
	ctx.EndRender()

	if ctx.ChildCount() != 1 {
		t.Fatalf("after render 3: count=%d, want 1 (child B should be pruned)", ctx.ChildCount())
	}
}

type mockBridge struct {
	val any
}

func (m mockBridge) ExecJS(code string, vars map[string]any)              {}
func (m mockBridge) EvalJS(code string, vars map[string]any) (any, error) { return m.val, nil }

func TestEvalJSSafeTypeCoercion(t *testing.T) {
	ctx := NewContext()
	ctx.Bridge = mockBridge{val: float64(42)}

	if got := EvalJS[int](ctx, "1+41", nil); got != 42 {
		t.Errorf("EvalJS[int] from float64 = %d, want 42", got)
	}
	// Wrong type must safely return zero value without panicking
	if got := EvalJS[string](ctx, "42", nil); got != "" {
		t.Errorf("EvalJS[string] from float64 = %q, want empty string", got)
	}
}

type mockRuleStyle struct {
	hasRules bool
	cls      string
	css      string
	inline   string
}

func (m mockRuleStyle) HasRules() bool                 { return m.hasRules }
func (m mockRuleStyle) CompileClass() (string, string) { return m.cls, m.css }
func (m mockRuleStyle) String() string                 { return m.inline }

func TestWriteClassAndStyleResponsiveAndPlain(t *testing.T) {
	ctx := NewContext()
	ctx.BeginRender()

	var respBuf bytes.Buffer
	rs := mockRuleStyle{
		hasRules: true,
		cls:      "gx-1234abcd",
		css:      ".gx-1234abcd{padding:12px;}\n@media (min-width: 768px){.gx-1234abcd{padding:24px;}}\n",
		inline:   "padding:12px;",
	}
	if err := WriteClassAndStyle(&respBuf, ctx, "card", rs); err != nil {
		t.Fatalf("WriteClassAndStyle responsive failed: %v", err)
	}
	gotResp := respBuf.String()
	if gotResp != ` class="card gx-1234abcd"` {
		t.Errorf("got %q, want ` class=\"card gx-1234abcd\"`", gotResp)
	}
	if !strings.Contains(ctx.CollectedCSS(), "@media (min-width: 768px)") {
		t.Errorf("expected CollectedCSS() to contain media rule, got %q", ctx.CollectedCSS())
	}

	var plainBuf bytes.Buffer
	plain := mockRuleStyle{
		hasRules: false,
		inline:   "color:#111827;",
	}
	if err := WriteClassAndStyle(&plainBuf, ctx, "badge", plain); err != nil {
		t.Fatalf("WriteClassAndStyle plain failed: %v", err)
	}
	if got := plainBuf.String(); got != ` class="badge" style="color:#111827;"` {
		t.Errorf("plain got %q", got)
	}

	var nilPtr *mockRuleStyle
	var nilBuf bytes.Buffer
	if err := WriteClassAndStyle(&nilBuf, ctx, "empty", nilPtr); err != nil {
		t.Fatalf("WriteClassAndStyle nil ptr failed: %v", err)
	}
	if got := nilBuf.String(); got != ` class="empty"` {
		t.Errorf("nil ptr got %q", got)
	}

	// Next render pass resets CollectedCSS
	ctx.BeginRender()
	if ctx.CollectedCSS() != "" {
		t.Errorf("expected empty CollectedCSS after BeginRender, got %q", ctx.CollectedCSS())
	}
}

func TestHandlerPruningOnBeginRender(t *testing.T) {
	ctx := NewContext()

	// Render 1 registers 3 handlers
	ctx.BeginRender()
	ctx.RegisterHandler("evt_1", func(_ []any) {})
	ctx.RegisterHandler("evt_2", func(_ []any) {})
	ctx.RegisterHandler("evt_3", func(_ []any) {})
	ctx.EndRender()

	if ctx.HandlerCount() != 3 {
		t.Fatalf("after render 1: HandlerCount = %d, want 3", ctx.HandlerCount())
	}

	// Render 2 registers only evt_1 -> evt_2 and evt_3 must be pruned
	ctx.BeginRender()
	ctx.RegisterHandler("evt_1", func(_ []any) {})
	ctx.EndRender()

	if ctx.HandlerCount() != 1 {
		t.Fatalf("after render 2: HandlerCount = %d, want 1", ctx.HandlerCount())
	}
	if ctx.Dispatch("evt_2", nil) {
		t.Errorf("expected pruned handler evt_2 to return false on Dispatch")
	}
	if !ctx.Dispatch("evt_1", nil) {
		t.Errorf("expected active handler evt_1 to return true on Dispatch")
	}
}

func TestBinderPruningOnBeginRender(t *testing.T) {
	ctx := NewContext()
	var name, secret string
	render := func(showSecret bool) {
		ctx.BeginRender()
		ctx.RegisterBinder("name", func(v string) { name = v })
		if showSecret {
			ctx.RegisterBinder("secret", func(v string) { secret = v })
		}
		ctx.EndRender()
	}

	// Render 1 shows both inputs, so both accept client values.
	render(true)
	if !ctx.SetBind("secret", "typed") || secret != "typed" {
		t.Fatalf("expected rendered binder secret to accept input, got %q", secret)
	}

	// Render 2 hides the secret input (e.g. a false @go(if ...) branch): its binder must be pruned.
	render(false)
	if ctx.SetBind("secret", "crafted") || secret != "typed" {
		t.Fatalf("expected binder not rendered in the last pass to be rejected, got %q", secret)
	}
	if !ctx.SetBind("name", "Ada") || name != "Ada" {
		t.Fatalf("expected binder re-registered in the last pass to stay active, got %q", name)
	}

	// Render 3 shows it again.
	render(true)
	if !ctx.SetBind("secret", "again") || secret != "again" {
		t.Fatalf("expected binder to be active again once rendered, got %q", secret)
	}
}

func TestNextEventIDUniqueAcrossTreeAndResetsOnBeginRender(t *testing.T) {
	ctx := NewContext()
	ctx.BeginRender()
	id1 := ctx.NextEventID()
	id2 := ctx.NextEventID()
	id3 := ctx.NextEventID()
	if id1 != "evt_1" || id2 != "evt_2" || id3 != "evt_3" {
		t.Fatalf("expected sequential unique IDs evt_1..evt_3, got %q, %q, %q", id1, id2, id3)
	}

	var childHit, parentHit bool
	ctx.RegisterHandler(id1, func(_ []any) { childHit = true })
	ctx.RegisterHandler(id2, func(_ []any) { parentHit = true })
	ctx.EndRender()

	if !ctx.Dispatch(id1, nil) || !childHit || parentHit {
		t.Fatalf("expected dispatching child %s to hit only childHit", id1)
	}
	if !ctx.Dispatch(id2, nil) || !parentHit {
		t.Fatalf("expected dispatching parent %s to hit parentHit", id2)
	}

	ctx.BeginRender()
	if resetID := ctx.NextEventID(); resetID != "evt_1" {
		t.Fatalf("expected NextEventID to reset on BeginRender, got %q", resetID)
	}
	if ctx.Dispatch(id1, nil) {
		t.Fatalf("expected stale handler %s to be cleared on BeginRender", id1)
	}
}

type mockAtRuleStyle struct {
	mockRuleStyle
	keys  []string
	rules []string
}

func (m mockAtRuleStyle) CompileAtRules() ([]string, []string) {
	return m.keys, m.rules
}

type mockConditionalAtRuleStyle struct {
	mockAtRuleStyle
	calls int
}

func (m *mockConditionalAtRuleStyle) CompileAtRulesIfMissing(has func(key string) bool) ([]string, []string) {
	var keys, rules []string
	for i, k := range m.keys {
		if has != nil && has(k) {
			continue
		}
		m.calls++
		keys = append(keys, k)
		rules = append(rules, m.rules[i])
	}
	return keys, rules
}

func TestWriteClassAndStyleSkipsRegisteredAtRules(t *testing.T) {
	ctx := NewContext()
	ctx.BeginRender()

	s := &mockConditionalAtRuleStyle{
		mockAtRuleStyle: mockAtRuleStyle{
			mockRuleStyle: mockRuleStyle{hasRules: true, cls: "gx-33333333", css: ".gx-33333333{opacity:1;}\n"},
			keys:          []string{"@keyframes dm-spin"},
			rules:         []string{"@keyframes dm-spin{from{transform:rotate(0);}to{transform:rotate(360deg);}}\n"},
		},
	}

	var b1, b2 bytes.Buffer
	if err := WriteClassAndStyle(&b1, ctx, "", s); err != nil {
		t.Fatal(err)
	}
	if err := WriteClassAndStyle(&b2, ctx, "", s); err != nil {
		t.Fatal(err)
	}
	if s.calls != 1 {
		t.Fatalf("expected at-rule compilation once across two elements, got %d", s.calls)
	}
}

func TestWriteClassAndStyleKeyframesDeduplication(t *testing.T) {
	ctx := NewContext()
	ctx.BeginRender()

	kfRule := "@keyframes dm-rise{from{opacity:0;}to{opacity:1;}}\n"
	s1 := mockAtRuleStyle{
		mockRuleStyle: mockRuleStyle{
			hasRules: true,
			cls:      "gx-11111111",
			css:      ".gx-11111111{animation:dm-rise .4s both;}\n",
		},
		keys:  []string{"@keyframes dm-rise"},
		rules: []string{kfRule},
	}
	s2 := mockAtRuleStyle{
		mockRuleStyle: mockRuleStyle{
			hasRules: true,
			cls:      "gx-22222222",
			css:      ".gx-22222222{animation:dm-rise .8s both;}\n",
		},
		keys:  []string{"@keyframes dm-rise"},
		rules: []string{kfRule},
	}

	var b1, b2 bytes.Buffer
	if err := WriteClassAndStyle(&b1, ctx, "", s1); err != nil {
		t.Fatal(err)
	}
	if err := WriteClassAndStyle(&b2, ctx, "", s2); err != nil {
		t.Fatal(err)
	}

	collected := ctx.CollectedCSS()
	if got := strings.Count(collected, "@keyframes dm-rise"); got != 1 {
		t.Fatalf("expected @keyframes dm-rise emitted exactly once, got %d in:\n%s", got, collected)
	}

	// Keyframes-only style with no class rules must inject @keyframes without empty class attr
	var b3 bytes.Buffer
	s3 := mockAtRuleStyle{
		mockRuleStyle: mockRuleStyle{hasRules: true, inline: "color:red;"},
		keys:          []string{"@keyframes dm-pop"},
		rules:         []string{"@keyframes dm-pop{from{opacity:0;}to{opacity:1;}}\n"},
	}
	if err := WriteClassAndStyle(&b3, ctx, "", s3); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(b3.String(), "class=") {
		t.Errorf("unexpected empty class attr: %s", b3.String())
	}
	if !strings.Contains(ctx.CollectedCSS(), "@keyframes dm-pop") {
		t.Errorf("expected @keyframes dm-pop in CollectedCSS")
	}
}

func TestWriteAttrSanitizesURLs(t *testing.T) {
	cases := []struct {
		name string
		attr string
		val  string
		want string
	}{
		{name: "relative path allowed", attr: "href", val: "/projects/1?q=ok", want: ` href="/projects/1?q=ok"`},
		{name: "hash anchor allowed", attr: "href", val: "#section-2", want: ` href="#section-2"`},
		{name: "https allowed", attr: "href", val: "https://example.com/a?x=1", want: ` href="https://example.com/a?x=1"`},
		{name: "mailto allowed", attr: "href", val: "mailto:team@example.com", want: ` href="mailto:team@example.com"`},
		{name: "tel allowed", attr: "href", val: "tel:+15550100", want: ` href="tel:+15550100"`},
		{name: "raster data url allowed", attr: "src", val: "data:image/png;base64,AAA", want: ` src="data:image/png;base64,AAA"`},
		{name: "javascript blocked", attr: "href", val: "javascript:alert(1)", want: ` href=""`},
		{name: "obfuscated javascript blocked", attr: "HREF", val: "  \tJaVa\nScRiPt:alert(1)", want: ` HREF=""`},
		{name: "vbscript blocked", attr: "action", val: "vbscript:msgbox(1)", want: ` action=""`},
		{name: "data html blocked", attr: "src", val: "data:text/html,<script>alert(1)</script>", want: ` src=""`},
		{name: "data svg blocked", attr: "src", val: "data:image/svg+xml,<svg onload=alert(1)>", want: ` src=""`},
		{name: "formaction javascript blocked", attr: "formaction", val: "javascript:void(0)", want: ` formaction=""`},
		{name: "non-url attr preserved", attr: "title", val: "javascript:ok", want: ` title="javascript:ok"`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := WriteAttr(&buf, tc.attr, tc.val); err != nil {
				t.Fatal(err)
			}
			if got := buf.String(); got != tc.want {
				t.Fatalf("WriteAttr(%q, %q) = %q, want %q", tc.attr, tc.val, got, tc.want)
			}
		})
	}
}

func TestUpdateWithoutSessionRunsSynchronously(t *testing.T) {
	ctx := NewContext()
	ctx.ReqCtx = context.Background()
	dirty := 0
	ctx.OnDirty = func() { dirty++ }

	count := 0
	ok := ctx.Update(func() {
		count++
		ctx.MarkDirty()
		ctx.MarkDirty()
	})
	if !ok {
		t.Fatal("Update without a session returned false")
	}
	if count != 1 {
		t.Fatalf("fn ran %d times, want 1 (synchronously)", count)
	}
	if dirty != 1 {
		t.Fatalf("OnDirty called %d times, want 1", dirty)
	}

	reqCtx, cancel := context.WithCancel(context.Background())
	ctx.ReqCtx = reqCtx
	cancel()
	if ctx.Update(func() { count++ }) {
		t.Fatal("Update after ReqCtx cancellation returned true")
	}
	if count != 1 || dirty != 1 {
		t.Fatalf("after cancellation: count=%d dirty=%d, want fn not run and no OnDirty", count, dirty)
	}

	var nilCtx *Context
	if !nilCtx.Update(func() { count++ }) || count != 2 {
		t.Fatalf("nil Context Update: count=%d, want fn run once", count)
	}
}

func TestUpdateDelegatesToOnUpdate(t *testing.T) {
	ctx := NewContext()
	var queued []func()
	ctx.OnUpdate = func(fn func()) bool {
		queued = append(queued, fn)
		return true
	}
	ran := false
	if !ctx.Update(func() { ran = true }) {
		t.Fatal("Update returned false although OnUpdate accepted fn")
	}
	if ran || len(queued) != 1 {
		t.Fatalf("Update ran fn inline (ran=%v) or did not hand it to OnUpdate (queued=%d)", ran, len(queued))
	}
	queued[0]()
	if !ran {
		t.Fatal("queued fn is not the fn passed to Update")
	}

	ctx.OnUpdate = func(func()) bool { return false }
	if ctx.Update(func() {}) {
		t.Fatal("Update did not return OnUpdate's false")
	}
}

func TestQueuesUpdatesReportsSessionHook(t *testing.T) {
	var nilCtx *Context
	ctx := NewContext()
	if nilCtx.QueuesUpdates() || ctx.QueuesUpdates() {
		t.Fatal("QueuesUpdates is true without an OnUpdate hook")
	}
	ctx.OnUpdate = func(func()) bool { return false }
	if !ctx.QueuesUpdates() {
		t.Fatal("QueuesUpdates is false with an OnUpdate hook")
	}
}

func TestWriteAttrSanitizesAdditionalURLAttrsAndSrcset(t *testing.T) {
	for _, attr := range []string{"xlink:href", "poster", "data", "cite"} {
		var buf bytes.Buffer
		if err := WriteAttr(&buf, attr, "javascript:alert(1)"); err != nil {
			t.Fatal(err)
		}
		if got := buf.String(); got != " "+attr+`=""` {
			t.Fatalf("WriteAttr(%q, javascript:) = %q, want empty sanitized attr", attr, got)
		}
	}

	var srcsetBuf bytes.Buffer
	if err := WriteAttr(&srcsetBuf, "srcset", "/a.png 1x, javascript:alert(1) 2x, https://cdn.example.com/b.png 3x"); err != nil {
		t.Fatal(err)
	}
	wantSrcset := ` srcset="/a.png 1x, https://cdn.example.com/b.png 3x"`
	if got := srcsetBuf.String(); got != wantSrcset {
		t.Fatalf("WriteAttr(srcset) = %q, want %q", got, wantSrcset)
	}
}

func TestValueToStringAndWriteClassAndStyleAllocs(t *testing.T) {
	t.Run("valueToString common values", func(t *testing.T) {
		allocs := testing.AllocsPerRun(100, func() {
			if got := valueToString("btn primary"); got != "btn primary" {
				t.Fatalf("got %q", got)
			}
			if got := valueToString(42); got != "42" {
				t.Fatalf("got %q", got)
			}
			if got := valueToString(true); got != "true" {
				t.Fatalf("got %q", got)
			}
			if got := valueToString(nil); got != "" {
				t.Fatalf("got %q", got)
			}
		})
		if allocs != 0 {
			t.Fatalf("expected 0 allocs/op for valueToString common types, got %v", allocs)
		}
	})

	t.Run("WriteClassAndStyle plain string class and nil style", func(t *testing.T) {
		ctx := NewContext()
		var nilPtr *mockRuleStyle

		allocs := testing.AllocsPerRun(50, func() {
			var buf bytes.Buffer
			if err := WriteClassAndStyle(&buf, ctx, "card", nilPtr); err != nil {
				t.Fatalf("WriteClassAndStyle failed: %v", err)
			}
		})
		if allocs > 4 {
			t.Fatalf("expected low allocations in WriteClassAndStyle, got %v allocs/op", allocs)
		}
	})
}

func BenchmarkValueToString(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = valueToString("card primary")
		_ = valueToString(i)
		_ = valueToString(true)
	}
}

func BenchmarkWriteClassAndStyle(b *testing.B) {
	b.ReportAllocs()
	ctx := NewContext()
	rs := mockRuleStyle{
		hasRules: true,
		cls:      "gx-1234abcd",
		css:      ".gx-1234abcd{padding:12px;}\n",
		inline:   "padding:12px;",
	}
	for i := 0; i < b.N; i++ {
		ctx.BeginRender()
		var buf bytes.Buffer
		_ = WriteClassAndStyle(&buf, ctx, "card", rs)
	}
}

type funcComponent func(w io.Writer) error

func (f funcComponent) Render(w io.Writer) error { return f(w) }

func TestBeginRenderReusesBuffersAndPreservesSnapshots(t *testing.T) {
	ctx := &Context{} // also exercises zero-value Context
	ctx.BeginRender()

	h1Called := false
	ctx.RegisterHandler("evt_1", func([]any) { h1Called = true })
	snap1 := ctx.HandlersSnapshot()

	ctx.RegisterBinder("email", func(string) {})
	ctx.withScope("form", func() {
		ctx.RegisterBinder("name", func(string) {})
	})
	ctx.RegisterStyle("vx-1", ".vx-1{color:red}")
	ctx.SetMeta("description", "pass1")
	ctx.ClientEffect("console.log(1)")
	ctx.SetOutletChain([]Component{
		funcComponent(func(w io.Writer) error { _, err := io.WriteString(w, "A"); return err }),
		funcComponent(func(w io.Writer) error { _, err := io.WriteString(w, "B"); return err }),
	})

	var out1 bytes.Buffer
	if err := ctx.RenderOutlet(&out1); err != nil {
		t.Fatal(err)
	}
	if err := ctx.RenderOutlet(&out1); err != nil {
		t.Fatal(err)
	}
	if out1.String() != "AB" {
		t.Fatalf("pass 1 outlets: got %q, want %q", out1.String(), "AB")
	}
	head1 := ctx.CurrentHeadTags()
	fx1 := ctx.Effects()
	ctx.EndRender()

	// Second render pass should clear previous state while keeping snap1/head1/fx1 intact.
	ctx.BeginRender()
	if len(ctx.Binders) != 0 || len(ctx.binderScope) != 0 || len(ctx.styleRules) != 0 || len(ctx.styleOrder) != 0 {
		t.Fatalf("expected cleared binders/styles after BeginRender")
	}
	if len(ctx.CurrentHeadTags()) != 0 || len(ctx.Effects()) != 0 {
		t.Fatalf("expected cleared head/effects after BeginRender")
	}
	if cap(ctx.styleOrder) == 0 || cap(ctx.pageHead) == 0 || cap(ctx.effects) == 0 || cap(ctx.outletStack) == 0 {
		t.Fatalf("expected slice capacities to be preserved across BeginRender")
	}

	ctx.RegisterHandler("evt_2", func([]any) {})
	ctx.SetMeta("description", "pass2")
	ctx.ClientEffect("console.log(2)")
	ctx.SetOutletChain([]Component{
		funcComponent(func(w io.Writer) error { _, err := io.WriteString(w, "C"); return err }),
	})

	var out2 bytes.Buffer
	if err := ctx.RenderOutlet(&out2); err != nil {
		t.Fatal(err)
	}
	if err := ctx.RenderOutlet(&out2); err != nil {
		t.Fatal(err)
	}
	if out2.String() != "C" {
		t.Fatalf("pass 2 outlets: got %q, want %q", out2.String(), "C")
	}

	// Verify pass 1 snapshots were not mutated by pass 2.
	if _, ok := snap1["evt_2"]; ok {
		t.Fatalf("HandlersSnapshot mutated by subsequent render")
	}
	snap1["evt_1"](nil)
	if !h1Called {
		t.Fatalf("HandlersSnapshot lost pass 1 handler")
	}
	if len(head1) != 1 || !strings.Contains(head1[0].HTML, "pass1") {
		t.Fatalf("head snapshot mutated: %+v", head1)
	}
	if len(fx1) != 1 || fx1[0].Code != "console.log(1)" {
		t.Fatalf("effects snapshot mutated: %+v", fx1)
	}
}
