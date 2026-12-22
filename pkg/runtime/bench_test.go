package runtime

import (
	"bytes"
	"io"
	"testing"
)

type benchInlineStyle struct {
	css string
}

func (s benchInlineStyle) String() string { return s.css }
func (s benchInlineStyle) HasRules() bool { return false }
func (s benchInlineStyle) CompileClass() (string, string) {
	return "", ""
}

type benchRuleStyle struct {
	cls string
	css string
}

func (s benchRuleStyle) String() string { return "" }
func (s benchRuleStyle) HasRules() bool { return true }
func (s benchRuleStyle) CompileClass() (string, string) {
	return s.cls, s.css
}

type benchComponent struct{}

func (benchComponent) Render(w io.Writer) error { return nil }

type plainWriter struct {
	w io.Writer
}

func (p plainWriter) Write(b []byte) (int, error) {
	return p.w.Write(b)
}

func BenchmarkBeginRender(b *testing.B) {
	ctx := NewContext()
	chain := []Component{benchComponent{}, benchComponent{}}
	setter := func(string) {}

	// Warm up one pass so maps/slices are populated like a live session.
	ctx.BeginRender()
	ctx.RegisterBinder("email", setter)
	ctx.withScope("form", func() {
		ctx.RegisterBinder("name", setter)
	})
	ctx.RegisterStyle("vx-1", ".vx-1{color:red}")
	ctx.RegisterStyle("vx-2", ".vx-2{padding:8px}")
	ctx.SetMeta("description", "hello")
	ctx.ClientEffect("console.log(1)")
	ctx.SetOutletChain(chain)
	_ = ctx.RenderOutlet(io.Discard)
	_ = ctx.RenderOutlet(io.Discard)
	ctx.EndRender()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ctx.BeginRender()
		ctx.RegisterBinder("email", setter)
		ctx.withScope("form", func() {
			ctx.RegisterBinder("name", setter)
		})
		ctx.RegisterStyle("vx-1", ".vx-1{color:red}")
		ctx.RegisterStyle("vx-2", ".vx-2{padding:8px}")
		ctx.SetMeta("description", "hello")
		ctx.ClientEffect("console.log(1)")
		ctx.SetOutletChain(chain)
		_ = ctx.RenderOutlet(io.Discard)
		_ = ctx.RenderOutlet(io.Discard)
		ctx.EndRender()
	}
}

func BenchmarkValueToStringTypes(b *testing.B) {
	styleVal := any(benchInlineStyle{css: "color:red;padding:8px"})
	var nilStyle *benchInlineStyle
	nilPtrVal := any(nilStyle)

	b.Run("String", func(b *testing.B) {
		v := any("btn btn-primary")
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			_ = valueToString(v)
		}
	})
	b.Run("Int", func(b *testing.B) {
		v := any(42)
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			_ = valueToString(v)
		}
	})
	b.Run("NonPtrStringer", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			_ = valueToString(styleVal)
		}
	})
	b.Run("NilPtr", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			_ = valueToString(nilPtrVal)
		}
	})
}

func BenchmarkWriteClassAndStyleModes(b *testing.B) {
	ctx := NewContext()
	inlineStyle := any(benchInlineStyle{css: "color:red;padding:8px"})
	ruleStyle := any(benchRuleStyle{cls: "vx-btn", css: ".vx-btn:hover{color:blue}"})
	var nilStyle *benchInlineStyle
	nilStyleVal := any(nilStyle)

	b.Run("InlineStringer", func(b *testing.B) {
		var buf bytes.Buffer
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			buf.Reset()
			_ = WriteClassAndStyle(&buf, ctx, "card", inlineStyle)
		}
	})
	b.Run("RuleStyle", func(b *testing.B) {
		var buf bytes.Buffer
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			buf.Reset()
			_ = WriteClassAndStyle(&buf, ctx, "btn", ruleStyle)
		}
	})
	b.Run("RawStrings", func(b *testing.B) {
		var buf bytes.Buffer
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			buf.Reset()
			_ = WriteClassAndStyle(&buf, ctx, "card", "color:red;padding:8px")
		}
	})
	b.Run("NilStyle", func(b *testing.B) {
		var buf bytes.Buffer
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			buf.Reset()
			_ = WriteClassAndStyle(&buf, ctx, "card", nilStyleVal)
		}
	})
}

func BenchmarkWriteAttr(b *testing.B) {
	b.Run("String", func(b *testing.B) {
		var buf bytes.Buffer
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			buf.Reset()
			_ = WriteAttr(&buf, "class", "btn btn-primary")
		}
	})
	b.Run("EscapedString", func(b *testing.B) {
		var buf bytes.Buffer
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			buf.Reset()
			_ = WriteAttr(&buf, "title", `a < b & "c"`)
		}
	})
	b.Run("Int", func(b *testing.B) {
		var buf bytes.Buffer
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			buf.Reset()
			_ = WriteAttr(&buf, "tabindex", 42)
		}
	})
	b.Run("BoolTrue", func(b *testing.B) {
		var buf bytes.Buffer
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			buf.Reset()
			_ = WriteAttr(&buf, "disabled", true)
		}
	})
	b.Run("BoolFalse", func(b *testing.B) {
		var buf bytes.Buffer
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			buf.Reset()
			_ = WriteAttr(&buf, "disabled", false)
		}
	})
	b.Run("URL", func(b *testing.B) {
		var buf bytes.Buffer
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			buf.Reset()
			_ = WriteAttr(&buf, "href", "https://example.com/docs?a=1&b=2")
		}
	})
	b.Run("PlainWriter", func(b *testing.B) {
		pw := plainWriter{w: io.Discard}
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			_ = WriteAttr(pw, "class", "btn btn-primary")
		}
	})
}

func BenchmarkPropsSig(b *testing.B) {
	b.Run("Primitives", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			_ = PropsSig("user", 42, true, int64(99), 3.14)
		}
	})
	b.Run("Strings", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			_ = PropsSig("abc", "def", "ghi")
		}
	})
}
