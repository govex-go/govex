package vex

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

func TestStringFuncPropForwardsInputValue(t *testing.T) {
	opts := DefaultOptions()
	opts.SourceFile = "Input.gox"

	src := `mod app

export component Input(onInput func(string) = nil, onChange func(string) = nil) {
	return <input type="text" aria-label="Text" onInput={onInput} onChange={onChange} />
}
`
	outBytes, err := CompileSource(src, opts)
	if err != nil {
		t.Fatalf("CompileSource failed: %v", err)
	}
	code := string(outBytes)

	if _, parseErr := parser.ParseFile(token.NewFileSet(), "", code, 0); parseErr != nil {
		t.Fatalf("compiled Go output failed go/parser.ParseFile: %v\n%s", parseErr, code)
	}

	for _, name := range []string{"onInput", "onChange"} {
		if strings.Contains(code, name+"()") {
			t.Fatalf("func(string) prop %s emitted a zero-argument call %q; want the input value forwarded:\n%s", name, name+"()", code)
		}
		for _, want := range []string{"if " + name + " != nil {", name + "(__v)"} {
			if !strings.Contains(code, want) {
				t.Fatalf("func(string) prop %s: want %q forwarding the input value, in compiled code:\n%s", name, want, code)
			}
		}
	}
}
