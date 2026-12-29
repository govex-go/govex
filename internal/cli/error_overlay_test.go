package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const overlayHome = "mod pages\n\nexport component Home() {\n\tstate count = 0\n\n\treturn (\n\t\t<p>{cuont} <b>cuonted</b></p>\n\t)\n}\n"

func overlayProject(t *testing.T) (dir, home string) {
	t.Helper()
	dir = filepath.Join(t.TempDir(), "app")
	home = filepath.Join(dir, "core", "pages", "Home.gox")
	if err := os.MkdirAll(filepath.Dir(home), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(home, []byte(overlayHome), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "..", "secret.go"), []byte("package secret\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir, home
}

func TestBuildProblem(t *testing.T) {
	dir, home := overlayProject(t)
	for _, tc := range []struct {
		name, stage, message string
		want, hint           string
		line                 int
	}{
		{"go", "Go Build Error", "go build failed:\n# x/gen/pages\r\ncore/pages/Home.gox:7:9: undefined: cuont\ncore/pages/Home.gox:9:1: other", "undefined: cuont", "", 7},
		{"go without a column", "Go Build Error", "go build failed:\ncore/pages/Home.gox:4: declared and not used: count", "declared and not used: count", "", 4},
		{"parse", "Vex Parse Error", "vex parse " + home + ": line 7: mismatched closing tag </h2>, expected </h1>", "mismatched closing tag </h2>, expected </h1>", "", 7},
		{"compile", "Vex Compile Error", "vex compile " + home + ": Home.gox:7  E038 bare text is not rendered\n                   wrap it in an element", "bare text is not rendered", "wrap it in an element", 7},
		{"outside the project", "Go Build Error", "go build failed:\n../secret.go:1:1: bad", "bad", "", 0},
		{"missing file", "Go Build Error", "go build failed:\ncore/None.gox:1:1: bad", "bad", "", 0},
		{"line past the end", "Go Build Error", "go build failed:\ncore/pages/Home.gox:99:1: bad", "bad", "", 0},
		{"no place", "Build Error", "dev-server exited before listening on 127.0.0.1:1", "dev-server exited before listening on 127.0.0.1:1", "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newBuildProblem(dir, tc.stage, tc.message)
			if p.Message != tc.want || p.Hint != tc.hint || p.Line != tc.line {
				t.Fatalf("got message %q, hint %q, line %d", p.Message, p.Hint, p.Line)
			}
			if tc.line == 0 {
				if p.File != "" || p.Code != nil {
					t.Fatalf("shows code of %q", p.File)
				}
				return
			}
			if p.File != "core/pages/Home.gox" {
				t.Errorf("file %q", p.File)
			}
			bad := 0
			for _, l := range p.Code {
				if l.Bad {
					bad = l.N
				}
			}
			if bad != tc.line {
				t.Errorf("marks line %d, want %d", bad, tc.line)
			}
		})
	}
}

func TestRenderErrorOverlayHTML(t *testing.T) {
	dir, _ := overlayProject(t)
	page := RenderErrorOverlayHTML(dir, "Go Build Error", "core/pages/Home.gox:7: undefined: cuont")
	for _, want := range []string{
		"Go could not build this app", `<li aria-current="true"><i>7</i>`, "&lt;p&gt;{<mark>cuont</mark>} &lt;b&gt;cuonted", "/_gox/dev-status",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("page is missing %q", want)
		}
	}
	page = RenderErrorOverlayHTML(dir, "Go Build Error", "core/App.gox:7: undefined: <script>bad</script>")
	if strings.Contains(page, "<script>bad") {
		t.Error("the message is not escaped")
	}
}
