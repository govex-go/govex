package vex

import (
	"strings"
	"testing"
)

func TestUploadAttributesCodegen(t *testing.T) {
	src := `mod pages

import "govex/runtime"

export component Uploader() {
	handleFiles := func(files []runtime.UploadFile) {}
	onDone := func() {}
	return (
		<main onDropFiles={handleFiles}>
			<input type="file" aria-label="auto" onUpload={(files) => handleFiles(files)} />
			<input type="file" aria-label="custom" upload:to="/upload" upload:onDone={onDone} />
		</main>
	)
}
`
	code, err := CompileSource(src, DefaultOptions())
	if err != nil {
		t.Fatalf("CompileSource failed: %v", err)
	}
	out := string(code)
	for _, want := range []string{
		`ctx.RegisterUploadHandler(__evtID_1, handleFiles)`,
		`data-gox-on-dropfiles`,
		`ctx.RegisterUploadHandler(__evtID_2, func(files []goxrt.UploadFile) { handleFiles(files) })`,
		`data-gox-on-upload`,
		`goxrt.WriteAttr(w, "data-gox-upload-to", "/upload")`,
		`data-gox-on-upload-done`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("expected %q in generated Go:\n%s", want, out)
		}
	}
}
