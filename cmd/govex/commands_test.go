package main

import (
	"encoding/json"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Capture the command's two output streams separately. Use files rather than
// pipes so a large generated source file cannot block waiting for a reader.
func invokeCLI(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	dir := t.TempDir()
	capture := func(name string) *os.File {
		t.Helper()
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		return f
	}
	stdout, stderr := capture("stdout"), capture("stderr")
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = stdout, stderr
	defer func() { os.Stdout, os.Stderr = oldOut, oldErr }()

	code := run(args)
	read := func(f *os.File) string {
		t.Helper()
		data, err := os.ReadFile(f.Name())
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	return code, read(stdout), read(stderr)
}

func TestCLIUsageAndVersion(t *testing.T) {
	for _, arg := range []string{"version", "-v", "--version"} {
		code, out, errOut := invokeCLI(t, arg)
		if code != 0 || out != "govex "+Version+"\n" || errOut != "" {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", arg, code, out, errOut)
		}
	}
	for _, arg := range []string{"help", "-h", "--help"} {
		code, out, errOut := invokeCLI(t, arg)
		if code != 0 || !strings.Contains(out, "govex init [dir]") || !strings.Contains(out, "govex parse <file.gox>") || !strings.Contains(out, "govex export [dir]") || errOut != "" {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", arg, code, out, errOut)
		}
	}
}

func TestCLIArgumentErrors(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.gox")
	for _, tc := range []struct {
		name           string
		args           []string
		stdout, stderr string
	}{
		{"no command", nil, "Usage:", ""},
		{"unknown command", []string{"bogus"}, "Usage:", `unknown command "bogus"`},
		{"parse without file", []string{"parse"}, "", "usage: govex parse"},
		{"compile without file", []string{"compile"}, "", "usage: govex compile"},
		{"parse missing path", []string{"parse", missing}, "", missing},
		{"compile missing path", []string{"compile", missing}, "", missing},
		{"export unknown flag", []string{"export", "--bogus"}, "", "usage: govex export"},
		{"export out without dir", []string{"export", "--out"}, "", "usage: govex export"},
		{"export base without path", []string{"export", "--base"}, "", "usage: govex export"},
		{"export two dirs", []string{"export", "a", "b"}, "", "usage: govex export"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, out, errOut := invokeCLI(t, tc.args...)
			if code == 0 || !strings.Contains(out, tc.stdout) || !strings.Contains(errOut, tc.stderr) {
				t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
			}
		})
	}
}

func TestCLIParseAndCompile(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "App.gox")
	if err := os.WriteFile(src, []byte("mod app\nexport component App() { return <h1>Hello</h1> }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	success := func(args ...string) string {
		t.Helper()
		code, out, errOut := invokeCLI(t, args...)
		if code != 0 || errOut != "" {
			t.Fatalf("%v: exit %d, stderr %q", args, code, errOut)
		}
		return out
	}
	out := success("parse", src)
	if !strings.Contains(out, "Module: app") || !strings.Contains(out, "App (exported=true") {
		t.Errorf("unexpected parse output: %s", out)
	}
	var ast struct {
		Module     string
		Components []struct{ Name string }
	}
	if err := json.Unmarshal([]byte(success("parse", src, "--json")), &ast); err != nil {
		t.Fatal(err)
	}
	if ast.Module != "app" || len(ast.Components) != 1 || ast.Components[0].Name != "App" {
		t.Errorf("unexpected JSON AST: %+v", ast)
	}

	gen := filepath.Join(dir, "generated")
	for _, tail := range [][]string{{"--out"}, {"--out", "--stdout"}, {"--out", "--out"}} {
		// Request stdout first: even if the invalid flags are accidentally
		// accepted, this test won't write output into the source checkout.
		args := append([]string{"compile", src, "--stdout"}, tail...)
		code, _, errOut := invokeCLI(t, args...)
		if code == 0 || !strings.Contains(errOut, "--out") {
			t.Errorf("%v: expected a missing directory error, got exit %d, stderr %q", args, code, errOut)
		}
	}
	source := success("compile", src, "--out", gen, "--stdout")
	if _, err := os.Stat(gen); !os.IsNotExist(err) {
		t.Fatalf("--stdout should not create the output directory: stat error %v", err)
	}
	file, err := parser.ParseFile(token.NewFileSet(), "", source, 0)
	if err != nil || file.Name.Name != "app" {
		t.Fatalf("--stdout did not produce Go source in package app: %v\n%s", err, source)
	}
	success("compile", src, "--out", gen)
	saved, err := os.ReadFile(filepath.Join(gen, "app", "app_gox.go"))
	if err != nil {
		t.Fatal(err)
	}
	if string(saved) != source {
		t.Error("--out and --stdout produced different Go source")
	}
}

func TestCLIInit(t *testing.T) {
	base := t.TempDir()
	appDir := filepath.Join(base, "demo-app")

	code, out, errOut := invokeCLI(t, "init", appDir)
	if code != 0 || errOut != "" {
		t.Fatalf("govex init %s failed: exit=%d stderr=%q", appDir, code, errOut)
	}
	if !strings.Contains(out, "_app.gox") || !strings.Contains(out, "govex dev") {
		t.Fatalf("unexpected init output:\n%s", out)
	}

	code, _, errOut = invokeCLI(t, "check", appDir)
	if code != 0 || errOut != "" {
		t.Fatalf("govex check %s failed: exit=%d stderr=%q", appDir, code, errOut)
	}

	// Refuse overwrite without --force
	code, _, errOut = invokeCLI(t, "init", appDir)
	if code == 0 || !strings.Contains(errOut, "--force") {
		t.Fatalf("expected second govex init without --force to fail, got exit=%d stderr=%q", code, errOut)
	}

	// --force succeeds
	code, _, errOut = invokeCLI(t, "init", appDir, "--force")
	if code != 0 || errOut != "" {
		t.Fatalf("govex init --force failed: exit=%d stderr=%q", code, errOut)
	}

	// --template minimal
	miniDir := filepath.Join(base, "mini-app")
	code, out, errOut = invokeCLI(t, "init", miniDir, "--template", "minimal")
	if code != 0 || errOut != "" || !strings.Contains(out, "core/styles/app.css") {
		t.Fatalf("govex init --template minimal failed: exit=%d out=%q err=%q", code, out, errOut)
	}
	code, _, errOut = invokeCLI(t, "check", miniDir)
	if code != 0 || errOut != "" {
		t.Fatalf("govex check %s failed: exit=%d stderr=%q", miniDir, code, errOut)
	}

	// --template flow, and -t flow
	flowDir := filepath.Join(base, "flow-app")
	code, out, errOut = invokeCLI(t, "init", flowDir, "--template", "flow")
	if code != 0 || errOut != "" || !strings.Contains(out, "core/store/tasks.go") {
		t.Fatalf("govex init --template flow failed: exit=%d out=%q err=%q", code, out, errOut)
	}
	code, out, errOut = invokeCLI(t, "check", flowDir)
	if code != 0 || errOut != "" || strings.Contains(out, "⚠") {
		t.Fatalf("govex check %s on flow template failed: exit=%d out=%q err=%q", flowDir, code, out, errOut)
	}
	flowShort := filepath.Join(base, "flow-short")
	code, _, errOut = invokeCLI(t, "init", flowShort, "-t", "flow")
	if code != 0 || errOut != "" {
		t.Fatalf("govex init -t flow failed: exit=%d stderr=%q", code, errOut)
	}

	// Argument validation errors
	for _, badArgs := range [][]string{
		{"init", "--bogus"},
		{"init", "--template"},
		{"init", "--template=unknown"},
		{"init", filepath.Join(base, "one"), filepath.Join(base, "two")},
	} {
		code, _, errOut = invokeCLI(t, badArgs...)
		if code == 0 || errOut == "" {
			t.Errorf("%v: expected non-zero exit with error message, got exit=%d stderr=%q", badArgs, code, errOut)
		}
	}
}

func TestCLIExport(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs a GoVex app")
	}
	base := t.TempDir()
	appDir := filepath.Join(base, "site")
	if code, _, errOut := invokeCLI(t, "init", appDir); code != 0 {
		t.Fatalf("govex init failed: exit=%d stderr=%q", code, errOut)
	}
	outDir := filepath.Join(base, "dist")
	code, out, errOut := invokeCLI(t, "export", appDir, "--out", outDir, "--base=/demo")
	if code != 0 {
		t.Fatalf("govex export failed: exit=%d stdout=%q stderr=%q", code, out, errOut)
	}
	if !strings.Contains(out, "Exported") {
		t.Errorf("unexpected export output:\n%s", out)
	}
	for _, rel := range []string{"index.html", "about/index.html", "404.html", "favicon.svg", ".nojekyll"} {
		if _, err := os.Stat(filepath.Join(outDir, filepath.FromSlash(rel))); err != nil {
			t.Errorf("missing %s: %v", rel, err)
		}
	}
	home, err := os.ReadFile(filepath.Join(outDir, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(home), `href="/demo/about"`) || !strings.Contains(string(home), `href="/demo/favicon.svg"`) {
		t.Errorf("index.html links were not rewritten for --base /demo:\n%s", home)
	}
}

func TestParseExportArgs(t *testing.T) {
	for _, tc := range []struct {
		args           []string
		dir, out, base string
		force          bool
	}{
		{nil, ".", "dist", "", false},
		{[]string{"site", "--out", "o", "--base", "/b"}, "site", "o", "/b", false},
		{[]string{"-o", "o"}, ".", "o", "", false},
		{[]string{"--out=o", "--base=/b"}, ".", "o", "/b", false},
		{[]string{"-o=o", "site", "--force"}, "site", "o", "", true},
	} {
		opts, err := parseExportArgs(tc.args)
		if err != nil {
			t.Errorf("parseExportArgs(%q): %v", tc.args, err)
			continue
		}
		if opts.ProjectDir != tc.dir || opts.OutDir != tc.out || opts.BasePath != tc.base || opts.Force != tc.force {
			t.Errorf("parseExportArgs(%q) = %+v", tc.args, opts)
		}
	}
	for _, args := range [][]string{{"-o="}, {"--out="}, {"--force=1"}, {"-f"}} {
		if _, err := parseExportArgs(args); err == nil || !strings.Contains(err.Error(), "usage: govex export") {
			t.Errorf("parseExportArgs(%q) error = %v, want a usage error", args, err)
		}
	}
}

func TestCliFmt(t *testing.T) {
	const input = "mod app\n\nexport component App() {\n\tlabel:=\"hello\"\n\treturn <main>{label}</main>\n}\n"
	want := strings.NewReplacer(
		`label:="hello"`, `label := "hello"`,
		"\treturn", "    return",
	).Replace(input)
	root := t.TempDir()
	app := filepath.Join(root, "App.gox")
	nested := filepath.Join(root, "nested", "Page.gox")
	cache := filepath.Join(root, ".gox", "generated.gox")
	readme := filepath.Join(root, "README.md")
	for _, path := range []string{app, nested, cache, readme} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(input), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	assertContents := func(path, want string) {
		t.Helper()
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != want {
			t.Fatalf("unexpected contents of %s:\ngot:\n%s\nwant:\n%s", path, got, want)
		}
	}
	if code, _, stderr := invokeCLI(t, "fmt", app, "--check"); code != 1 || stderr != app+": needs formatting\n" {
		t.Fatalf("check of unformatted file: exit=%d stderr=%q", code, stderr)
	}
	assertContents(app, input)
	if code, _, stderr := invokeCLI(t, "fmt", app); code != 0 {
		t.Fatalf("format single file: exit=%d stderr=%q", code, stderr)
	}
	assertContents(app, want)
	assertContents(nested, input)
	if code, _, stderr := invokeCLI(t, "fmt", "--check", root); code == 0 || !strings.Contains(stderr, "Page.gox") {
		t.Fatalf("check of unformatted directory: exit=%d stderr=%q", code, stderr)
	}
	assertContents(nested, input)
	if code, _, stderr := invokeCLI(t, "fmt", root); code != 0 {
		t.Fatalf("format directory: exit=%d stderr=%q", code, stderr)
	}
	assertContents(app, want)
	assertContents(nested, want)
	assertContents(cache, input)
	assertContents(readme, input)
	if code, stdout, stderr := invokeCLI(t, "fmt", root, "--check"); code != 0 || stdout != "" || stderr != "" {
		t.Fatalf("check formatted directory: exit=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if code, _, stderr := invokeCLI(t, "fmt", filepath.Join(root, "missing.gox"), "--check"); code != 1 || !strings.Contains(stderr, "Fmt Error") {
		t.Fatalf("check missing file: exit=%d stderr=%q", code, stderr)
	}
}
