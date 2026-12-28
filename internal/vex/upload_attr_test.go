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
	state uploadErr = ""
	state pct = 0
	return (
		<main onDropFiles={handleFiles}>
			<input type="file" aria-label="auto" onUpload={(files) => handleFiles(files)} upload:maxSize={10 << 20} upload:onError={(msg string) => uploadErr = msg} upload:onProgress={(p int, loaded int64, total int64) => pct = p} />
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
		`goxrt.WriteAttr(__w, "data-gox-upload-to", "/upload")`,
		`data-gox-on-upload-done`,
		`data-gox-upload-max-bytes`,
		`data-gox-on-upload-error`,
		`data-gox-on-upload-progress`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("expected %q in generated Go:\n%s", want, out)
		}
	}
}
