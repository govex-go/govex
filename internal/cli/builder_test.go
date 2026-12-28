package cli

import (
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuilderIncrementalAndProdBuild(t *testing.T) {
	dir := t.TempDir()
	coreDir := filepath.Join(dir, "core")
	if err := os.MkdirAll(coreDir, 0o755); err != nil {
		t.Fatal(err)
	}
	appSrc := `mod app

import "govex/styles"

export component App() {
    titleStyle := styles.Style{Color: styles.Colors.Blue600}
    return <h1 style={titleStyle}>Hello</h1>
}
`
	if err := os.WriteFile(filepath.Join(coreDir, "App.gox"), []byte(appSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	b, err := NewBuilder(dir)
	if err != nil {
		t.Fatalf("NewBuilder: %v", err)
	}

	// First pass compiles core/App.gox
	compiled, skipped, _, err := b.CompileGox()
	if err != nil {
		t.Fatalf("CompileGox pass 1: %v", err)
	}
	if compiled != 1 || skipped != 0 {
		t.Fatalf("pass 1: compiled=%d skipped=%d, want 1/0", compiled, skipped)
	}

	// Second pass skips unchanged core/App.gox via SHA-256 hash cache
	compiled, skipped, _, err = b.CompileGox()
	if err != nil {
		t.Fatalf("CompileGox pass 2: %v", err)
	}
	if compiled != 0 || skipped != 1 {
		t.Fatalf("pass 2: compiled=%d skipped=%d, want 0/1", compiled, skipped)
	}

	// Full production single-binary build
	outBin := filepath.Join(t.TempDir(), "hello-prod")
	stats, err := b.Build(outBin, false)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	info, err := os.Stat(stats.OutputPath)
	if err != nil || info.Size() == 0 {
		t.Fatalf("expected non-empty output binary at %s, err=%v", stats.OutputPath, err)
	}
}

func TestBuilderDiagnosticBuildPreservesDevNull(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "diagnostics")
	if _, err := InitProject(InitOptions{Dir: dir, Template: "minimal"}); err != nil {
		t.Fatal(err)
	}
	b, err := NewBuilder(dir)
	if err != nil {
		t.Fatal(err)
	}
	b.ForceEmbeddedSDK = true

	stats, err := b.Build(os.DevNull, true)
	if err != nil {
		t.Fatalf("diagnostic build: %v", err)
	}
	if stats.OutputPath != os.DevNull {
		t.Fatalf("OutputPath = %q, want %q", stats.OutputPath, os.DevNull)
	}
}

func TestCompileGoxRebuildsImporters(t *testing.T) {
	const header = `mod ui
export component Header(first string, last string) {
    return <h1>{first}{last}</h1>
}`
	dir := writeExportFiles(t, t.TempDir(), map[string]string{
		"_mod.gox":          `map { ui -> "./ui/" }`,
		"ui/Header.gox":     header,
		"static/Banner.gox": "mod banner\nexport component Banner() { return <div>Banner</div> }",
		"pages/Page.gox": `mod pages
from "ui" use { Header }
export component Page() {
    return <div><Header first="A" last="B" /></div>
}`,
	})
	b, err := NewBuilder(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := b.CompileGox(); err != nil {
		t.Fatal(err)
	}
	writeExportFiles(t, dir, map[string]string{"ui/Header.gox": strings.ReplaceAll(header, "h1", "h2")})
	if compiled, skipped, _, err := b.CompileGox(); err != nil || compiled != 1 || skipped != 2 {
		t.Fatalf("body edit: compiled %d, skipped %d, err %v", compiled, skipped, err)
	}
	writeExportFiles(t, dir, map[string]string{"ui/Header.gox": strings.Replace(header, "first string, last string", "last string, first string", 1)})
	if compiled, skipped, _, err := b.CompileGox(); err != nil || compiled != 2 || skipped != 1 {
		t.Fatalf("signature edit: compiled %d, skipped %d, err %v", compiled, skipped, err)
	}
	if got := readExported(t, b.GenDir, "pages/page_gox.go"); !strings.Contains(got, `ui.NewHeader(ctx, "B", "A")`) {
		t.Fatalf("caller did not use the updated parameter order:\n%s", got)
	}
	writeExportFiles(t, dir, map[string]string{"ui/Header.gox": strings.Replace(header, "export ", "", 1)})
	if _, _, _, err := b.CompileGox(); err == nil || !strings.Contains(err.Error(), "E031") {
		t.Fatalf("expected unexported component diagnostic, got %v", err)
	}
	writeExportFiles(t, dir, map[string]string{"ui/Header.gox": header})
	if _, _, _, err := b.CompileGox(); err != nil {
		t.Fatal(err)
	}
	if got := readExported(t, b.GenDir, "pages/page_gox.go"); !strings.Contains(got, `ui.NewHeader(ctx, "A", "B")`) {
		t.Fatalf("stale caller after retry:\n%s", got)
	}
}

func TestCompileGoxRemovesOrphanedOutput(t *testing.T) {
	dir := writeExportFiles(t, t.TempDir(), map[string]string{
		"ui/Old.gox": "mod ui\nexport component Header() { return <h1>Hello</h1> }\n",
	})
	b, err := NewBuilder(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := b.CompileGox(); err != nil {
		t.Fatal(err)
	}
	readExported(t, b.GenDir, "ui/old_gox.go")
	writeExportFiles(t, b.GenDir, map[string]string{"ui/manual_gox.go": "package ui\n"})
	if err := os.Rename(filepath.Join(dir, "ui/Old.gox"), filepath.Join(dir, "ui/New.gox")); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := b.CompileGox(); err != nil {
		t.Fatal(err)
	}
	readExported(t, b.GenDir, "ui/new_gox.go")
	readExported(t, b.GenDir, "ui/manual_gox.go")
	if _, err := os.Stat(filepath.Join(b.GenDir, "ui/old_gox.go")); !os.IsNotExist(err) {
		t.Fatalf("orphaned output still present: %v", err)
	}
	if err := os.Remove(filepath.Join(dir, "ui/New.gox")); err != nil {
		t.Fatal(err)
	}
	b, err = NewBuilder(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := b.CompileGox(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(b.GenDir, "ui/new_gox.go")); !os.IsNotExist(err) {
		t.Fatalf("orphaned output after restart: %v", err)
	}
	readExported(t, b.GenDir, "ui/manual_gox.go")
}

func TestZeroBoilerplateCoreAppBuild(t *testing.T) {
	dir := t.TempDir()
	coreDir := filepath.Join(dir, "core")
	if err := os.MkdirAll(coreDir, 0o755); err != nil {
		t.Fatal(err)
	}

	appSrc := `mod app

import ("fmt")

export component App() {
    msg := fmt.Sprintf("hello %s", "gox")
    return (
        <div class="main">
            <h1>{msg}</h1>
        </div>
    )
}
`
	if err := os.WriteFile(filepath.Join(coreDir, "App.gox"), []byte(appSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	b, err := NewBuilder(dir)
	if err != nil {
		t.Fatalf("NewBuilder: %v", err)
	}
	if b.HasCustomMain {
		t.Fatalf("expected HasCustomMain=false")
	}

	outBin := filepath.Join(dir, "dist", "app")
	stats, err := b.Build(outBin, false)
	if err != nil {
		t.Fatalf("zero-boilerplate Build failed: %v", err)
	}
	if _, err := os.Stat(stats.OutputPath); err != nil {
		t.Fatalf("missing output binary: %v", err)
	}
	// Ensure no `gen/` folder polluted the project root!
	if _, err := os.Stat(filepath.Join(dir, "gen")); !os.IsNotExist(err) {
		t.Fatalf("expected NO root gen/ folder; generated files must live inside .gox/")
	}
}

func TestProjectWithOptionalUserGoMod(t *testing.T) {
	dir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, "core"), 0o755)
	_ = os.MkdirAll(filepath.Join(dir, "services"), 0o755)

	// User's root go.mod
	_ = os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module mytestapp\n\ngo 1.24\n"), 0o644)

	// User's pure Go backend package
	_ = os.WriteFile(filepath.Join(dir, "services", "greeter.go"), []byte(`package services

func Greeting() string { return "Hello from Go backend!" }
`), 0o644)

	// User's core/App.gox importing their own Go package
	_ = os.WriteFile(filepath.Join(dir, "core", "App.gox"), []byte(`mod app

import (
    "mytestapp/services"
)

export component App() {
    msg := services.Greeting()
    return (
        <div><h1>{msg}</h1></div>
    )
}
`), 0o644)

	b, err := NewBuilder(dir)
	if err != nil {
		t.Fatalf("NewBuilder: %v", err)
	}
	outBin := filepath.Join(dir, "dist", "mytestapp")
	if _, err := b.Build(outBin, false); err != nil {
		t.Fatalf("Build with user go.mod failed: %v", err)
	}
	if _, err := os.Stat(outBin); err != nil {
		t.Fatalf("missing built binary: %v", err)
	}
}

func TestRenderErrorOverlayHTML(t *testing.T) {
	htmlOut := RenderErrorOverlayHTML("Go Build Error", "core/App.gox:7: undefined: <script>bad</script>")
	if !strings.Contains(htmlOut, "Go Build Error") {
		t.Fatalf("overlay missing stage title")
	}
	if strings.Contains(htmlOut, "<script>bad</script>") {
		t.Fatalf("overlay did not escape HTML in error message")
	}
	if !strings.Contains(htmlOut, "/_gox/dev-status") {
		t.Fatalf("overlay missing auto-reload polling script")
	}
}

func TestBuildCustomMainWithGovexStyles(t *testing.T) {
	t.Setenv("GOWORK", "auto")
	dir := t.TempDir()
	for name, src := range map[string]string{
		"go.mod":  "module demo\n\ngo 1.22\n",
		"main.go": "package main\n\nfunc main() { _ = badge }\n",
		"theme.go": `package main

import "govex/styles"

var badge = styles.Style{Color: styles.Colors.Blue600}
`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	b, err := NewBuilder(dir)
	if err != nil {
		t.Fatal(err)
	}
	b.ForceEmbeddedSDK = true
	if _, err := b.Build(filepath.Join("dist", "app"), false); err != nil {
		t.Fatalf("custom main build failed: %v", err)
	}
}

func TestEmbeddedSDKStandaloneBuild(t *testing.T) {
	dir := t.TempDir()
	coreDir := filepath.Join(dir, "core")
	_ = os.MkdirAll(coreDir, 0o755)

	src := `mod App

import (
    "fmt"
    "govex/styles"
)

@style(
    .main { padding: 1rem; }
)

export component App() {
    msg := fmt.Sprintf("Hello %s", "Portable GoX")
    st := styles.Style{Bg: styles.Colors.Blue600, Color: styles.Colors.White, BelowMd: &styles.Style{Padding: "8px"}}
    return (
        <div style={st} class="main"><h1>{msg}</h1></div>
    )
}
`
	if err := os.WriteFile(filepath.Join(coreDir, "App.gox"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	b, err := NewBuilder(dir)
	if err != nil {
		t.Fatalf("NewBuilder: %v", err)
	}
	b.ForceEmbeddedSDK = true

	outBin := filepath.Join(dir, "dist", "portable-app")
	if _, err := b.Build(outBin, false); err != nil {
		t.Fatalf("standalone embedded SDK Build failed: %v", err)
	}

	goModBytes, err := os.ReadFile(filepath.Join(b.AutoDir, "go.mod"))
	if err != nil {
		t.Fatalf("read .gox/_auto/go.mod: %v", err)
	}
	goModStr := string(goModBytes)
	if !strings.Contains(goModStr, "replace github.com/govex-go/govex => ../_sdk") {
		t.Fatalf("expected ../_sdk replace in .gox/_auto/go.mod, got:\n%s", goModStr)
	}
	if _, err := os.Stat(outBin); err != nil {
		t.Fatalf("missing standalone output binary: %v", err)
	}
}

func TestStrictRootAppEntrypoint(t *testing.T) {
	t.Run("rejects App.gox without App component", func(t *testing.T) {
		dir := t.TempDir()
		_ = os.MkdirAll(filepath.Join(dir, "core"), 0o755)
		_ = os.WriteFile(filepath.Join(dir, "core", "App.gox"), []byte(`mod app
export component HelloApp() { return <h1>Hi</h1> }
`), 0o644)

		b, err := NewBuilder(dir)
		if err != nil {
			t.Fatal(err)
		}
		_, err = b.Build(filepath.Join(dir, "dist", "app"), false)
		if err == nil || !strings.Contains(err.Error(), "export component App()") {
			t.Fatalf("expected error requiring export component App(), got: %v", err)
		}
	})

	t.Run("rejects unexported App component", func(t *testing.T) {
		dir := t.TempDir()
		_ = os.MkdirAll(filepath.Join(dir, "core"), 0o755)
		_ = os.WriteFile(filepath.Join(dir, "core", "App.gox"), []byte(`mod app
component App() { return <h1>Hi</h1> }
`), 0o644)

		b, err := NewBuilder(dir)
		if err != nil {
			t.Fatal(err)
		}
		_, err = b.Build(filepath.Join(dir, "dist", "app"), false)
		if err == nil || !strings.Contains(err.Error(), "must be exported") {
			t.Fatalf("expected error requiring exported App(), got: %v", err)
		}
	})

	t.Run("rejects _mod.gox root not named App.gox", func(t *testing.T) {
		dir := t.TempDir()
		_ = os.MkdirAll(filepath.Join(dir, "core"), 0o755)
		_ = os.WriteFile(filepath.Join(dir, "_mod.gox"), []byte(`map { root -> "./core/Main.gox" }`), 0o644)
		_ = os.WriteFile(filepath.Join(dir, "core", "Main.gox"), []byte(`mod app
export component App() { return <h1>Hi</h1> }
`), 0o644)

		b, err := NewBuilder(dir)
		if err != nil {
			t.Fatal(err)
		}
		_, err = b.Build(filepath.Join(dir, "dist", "app"), false)
		if err == nil || !strings.Contains(err.Error(), "App.gox") {
			t.Fatalf("expected error requiring App.gox filename, got: %v", err)
		}
	})

	t.Run("accepts App.gox with helper plus export component App", func(t *testing.T) {
		dir := t.TempDir()
		_ = os.MkdirAll(filepath.Join(dir, "core"), 0o755)
		_ = os.WriteFile(filepath.Join(dir, "core", "App.gox"), []byte(`mod app
component Helper() { return <span>ok</span> }
export component App() { return <div><Helper /></div> }
`), 0o644)

		b, err := NewBuilder(dir)
		if err != nil {
			t.Fatal(err)
		}
		outBin := filepath.Join(dir, "dist", "app")
		if _, err := b.Build(outBin, false); err != nil {
			t.Fatalf("expected build to succeed, got: %v", err)
		}
	})
}

func TestEnsureGoModVersion(t *testing.T) {
	for _, tt := range []struct {
		name    string
		rootMod string
		want    string
	}{
		{name: "no root module", want: "1.22"},
		{name: "minimum version", rootMod: "module example.com/app\n\ngo 1.22\n", want: "1.22"},
		{name: "newer version", rootMod: "module example.com/app\n\ngo\t1.24.2 // project minimum\n", want: "1.24.2"},
		{name: "older version", rootMod: "module example.com/app\n\ngo 1.21\n", want: "1.22"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.rootMod != "" {
				if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(tt.rootMod), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			b, err := NewBuilder(dir)
			if err != nil {
				t.Fatal(err)
			}
			b.ForceEmbeddedSDK = true
			if err := b.EnsureGoMod(); err != nil {
				t.Fatal(err)
			}
			for _, mod := range []struct {
				dir     string
				path    string
				version string
			}{
				{b.AutoDir, "go.mod", tt.want},
				{b.WorkDir, filepath.Join("_sdk", "go.mod"), "1.22"},
			} {
				got, err := os.ReadFile(filepath.Join(mod.dir, mod.path))
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(string(got), "\ngo "+mod.version+"\n") {
					t.Errorf("%s: expected go %s, got:\n%s", mod.path, mod.version, got)
				}
			}
		})
	}
}

func TestValidateGoFilesRejectsVirtualAlias(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module demo\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stylesDir := filepath.Join(dir, "core", "styles")
	if err := os.MkdirAll(stylesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stylesDir, "app.go"), []byte(`package runtime

import "govex/runtime"

var _ = runtime.HTML("ok")
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "core", "App.gox"), []byte(`mod app

export component App() { return <div>ok</div> }
`), 0o644); err != nil {
		t.Fatal(err)
	}

	b, err := NewBuilder(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, err = b.Build(filepath.Join(dir, "dist", "app"), false)
	if err == nil {
		t.Fatalf("expected E006 error for virtual import in .go file")
	}
	msg := err.Error()
	for _, want := range []string{"E006", "github.com/govex-go/govex/pkg/runtime", "goxruntime"} {
		if !strings.Contains(msg, want) {
			t.Errorf("expected %q in error:\n%s", want, msg)
		}
	}
}

func TestLegacyGoxStylesRejectedInGoAndGox(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module demo\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stylesDir := filepath.Join(dir, "core", "styles")
	if err := os.MkdirAll(stylesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stylesDir, "app.go"), []byte(`package styles

import "gox/styles"

var Page = styles.Style{MinHeight: "100vh"}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "core", "App.gox"), []byte(`mod app

export component App() { return <div>ok</div> }
`), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := NewBuilder(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Build(filepath.Join(dir, "dist", "app"), false); err == nil || !strings.Contains(err.Error(), "E006") || !strings.Contains(err.Error(), `"govex/styles"`) {
		t.Fatalf("expected E006 migration error for gox/styles in .go, got: %v", err)
	}
}

func TestGovexStylesAliasParity(t *testing.T) {
	fset := token.NewFileSet()
	alias, err := parser.ParseFile(fset, "govex/styles/styles.go", govexStylesAliasSource, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	exports := make(map[string]token.Token)
	visitStyleExports(alias, func(name string, kind token.Token) {
		exports[name] = kind
	})

	pkg, err := build.ImportDir(filepath.Join("..", "..", "pkg", "styles"), 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range pkg.GoFiles {
		file, err := parser.ParseFile(fset, filepath.Join(pkg.Dir, name), nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		visitStyleExports(file, func(name string, kind token.Token) {
			if exports[name] != kind {
				t.Errorf("govexStylesAliasSource is missing %s %s from pkg/styles", kind, name)
			}
		})
	}
}

func visitStyleExports(file *ast.File, visit func(string, token.Token)) {
	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			// Type aliases already carry their methods.
			if d.Recv == nil && d.Name.IsExported() {
				visit(d.Name.Name, token.FUNC)
			}
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch s := spec.(type) {
				case *ast.TypeSpec:
					if s.Name.IsExported() {
						visit(s.Name.Name, d.Tok)
					}
				case *ast.ValueSpec:
					for _, name := range s.Names {
						if name.IsExported() {
							visit(name.Name, d.Tok)
						}
					}
				}
			}
		}
	}
}

func TestNativeGovexStylesInGoAndGoxFiles(t *testing.T) {
	dir := t.TempDir()
	// Resolve symlinks (e.g. /var -> /private/var on macOS) so the explicit
	// GOWORK path and the child `go` process's canonical cwd agree; otherwise
	// `go vet ./...` fails with "directory prefix . does not contain modules
	// listed in go.work".
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module demo\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stylesDir := filepath.Join(dir, "core", "styles")
	if err := os.MkdirAll(stylesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stylesDir, "app.go"), []byte(`package styles

import goxstyles "govex/styles"

var AngleProperty goxstyles.CSSProperty = goxstyles.DefineProperty("--vx-angle", "<angle>", "0deg", false)
var ThemeDefs = []goxstyles.Theme{
	goxstyles.DefineRootVars(map[string]string{"--vx-primary": "#2563eb"}),
	goxstyles.DefineTheme("ocean", map[string]string{"--vx-primary": "#0284c7"}),
}
var Primary = goxstyles.Var("vx-primary", "#2563eb")
var ThemeCSS = goxstyles.CompileThemes(ThemeDefs...)
var Classes = goxstyles.Cx("page", goxstyles.If(true, "active"), goxstyles.IfElse(false, "light", "dark"))

var Page = goxstyles.Style{
	MinHeight: "100vh",
	Padding:   goxstyles.Px(16),
	Property:  &AngleProperty,
	ThemeDefs: ThemeDefs,
}.Merge(goxstyles.MaxW("60rem")).
	Merge(goxstyles.BorderTop("1px solid red")).
	Merge(goxstyles.BorderBottom("2px solid blue")).
	Merge(goxstyles.Glass(Primary, "8px")).
	Merge(goxstyles.TextGlow("2px", "white"))
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stylesDir, "app_test.go"), []byte(`package styles

import (
	"strings"
	"testing"
)

func TestPageStyle(t *testing.T) {
	if !strings.Contains(Page.CSS(), "padding:16px;") {
		t.Fatalf("unexpected CSS: %s", Page.CSS())
	}
}

func TestThemeAndHelpers(t *testing.T) {
	if got := AngleProperty.CSS(); got != "@property --vx-angle{syntax:\"<angle>\";inherits:false;initial-value:0deg;}\n" {
		t.Fatalf("unexpected property: %s", got)
	}
	wantCSS := ":root{--vx-primary:#2563eb;}\n[data-theme=\"ocean\"]{--vx-primary:#0284c7;}\n"
	if ThemeCSS != wantCSS {
		t.Fatalf("unexpected theme CSS: %s", ThemeCSS)
	}
	if Classes != "page active dark" {
		t.Fatalf("unexpected classes: %s", Classes)
	}
	if Page.MaxWidth != "60rem" || Page.BorderTop != "1px solid red" || Page.BorderBottom != "2px solid blue" ||
		Page.Bg != "var(--vx-primary, #2563eb)" || Page.BackdropFilter != "blur(8px)" || Page.TextShadow != "0 0 2px white" {
		t.Fatalf("unexpected page style: %s", Page.CSS())
	}
}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "core", "App.gox"), []byte(`mod app

import "demo/core/styles"
import gstyles "govex/styles"

export component App() {
	badge := gstyles.Style{Color: gstyles.Colors.Blue600}
	return <main style={styles.Page}><span style={badge}>Hello</span></main>
}
`), 0o644); err != nil {
		t.Fatal(err)
	}

	b, err := NewBuilder(dir)
	if err != nil {
		t.Fatal(err)
	}
	b.ForceEmbeddedSDK = true
	if _, err := b.Build(filepath.Join(dir, "dist", "app"), false); err != nil {
		t.Fatalf("govex build failed: %v", err)
	}

	// Resolve symlinks (e.g. macOS $TMPDIR /var -> /private/var) before passing
	// GOWORK/cmd.Dir to the go tool: it compares the physical cwd (getcwd)
	// against the literal GOWORK path and fails with "directory prefix .
	// does not contain modules listed in go.work" when they differ only by
	// a symlink component.
	resolvedDir := dir
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		resolvedDir = resolved
	}
	for _, args := range [][]string{{"vet", "./..."}, {"test", "-count=1", "./..."}} {
		cmd := exec.Command("go", args...)
		cmd.Dir = resolvedDir
		cmd.Env = append(os.Environ(), "GOWORK="+filepath.Join(resolvedDir, "go.work"))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go %v failed: %v\n%s", args, err, out)
		}
	}
}

func TestGoPackageImportingStylesWorksWithGoTooling(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module demo\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stylesDir := filepath.Join(dir, "core", "styles")
	if err := os.MkdirAll(stylesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stylesDir, "app.go"), []byte(`package styles

import goxstyles "github.com/govex-go/govex/pkg/styles"

var Page = goxstyles.Style{
	MinHeight: "100vh",
	Padding:   goxstyles.Px(16),
}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stylesDir, "app_test.go"), []byte(`package styles

import (
	"strings"
	"testing"
)

func TestPageStyle(t *testing.T) {
	if !strings.Contains(Page.CSS(), "padding:16px;") {
		t.Fatalf("unexpected CSS: %s", Page.CSS())
	}
}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "core", "App.gox"), []byte(`mod app

import "demo/core/styles"

export component App() {
	return <main style={styles.Page}>Hello</main>
}
`), 0o644); err != nil {
		t.Fatal(err)
	}

	b, err := NewBuilder(dir)
	if err != nil {
		t.Fatal(err)
	}
	b.ForceEmbeddedSDK = true
	outBin := filepath.Join(dir, "dist", "app")
	if _, err := b.Build(outBin, false); err != nil {
		t.Fatalf("govex build failed: %v", err)
	}

	goWork, err := os.ReadFile(filepath.Join(dir, "go.work"))
	if err != nil {
		t.Fatalf("expected managed go.work to be created: %v", err)
	}
	if !strings.Contains(string(goWork), "./.gox/_sdk") {
		t.Fatalf("expected go.work to reference ./.gox/_sdk, got:\n%s", string(goWork))
	}

	// Standard Go tooling (go vet & go test) must succeed cleanly from project root
	for _, args := range [][]string{{"vet", "./..."}, {"test", "./..."}} {
		cmd := exec.Command("go", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go %v failed from project root: %v\n%s", args, err, string(out))
		}
	}

	// Verify user-authored go.work is preserved untouched
	customWork := "go 1.22\n\nuse .\n"
	if err := os.WriteFile(filepath.Join(dir, "go.work"), []byte(customWork), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := b.EnsureGoMod(); err != nil {
		t.Fatal(err)
	}
	gotWork, _ := os.ReadFile(filepath.Join(dir, "go.work"))
	if string(gotWork) != customWork {
		t.Errorf("expected custom go.work preserved untouched, got:\n%s", string(gotWork))
	}
}

func TestAutoDirGoBuildIgnoresRootGoWork(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module demo\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stylesDir := filepath.Join(dir, "core", "styles")
	if err := os.MkdirAll(stylesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stylesDir, "app.go"), []byte(`package styles

import goxstyles "github.com/govex-go/govex/pkg/styles"

var Page = goxstyles.Style{Padding: goxstyles.Px(16)}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "core", "App.gox"), []byte(`mod app

import "demo/core/styles"

export component App() {
	return <main style={styles.Page}>Hello</main>
}
`), 0o644); err != nil {
		t.Fatal(err)
	}

	b, err := NewBuilder(dir)
	if err != nil {
		t.Fatal(err)
	}
	b.ForceEmbeddedSDK = true
	if _, err := b.Build(filepath.Join(dir, "dist", "app"), false); err != nil {
		t.Fatalf("govex build failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "go.work")); err != nil {
		t.Fatalf("expected managed root go.work to be created: %v", err)
	}

	// Plain `go build ./...` inside the generated module must not be blocked by the root go.work.
	cmd := exec.Command("go", "build", "./...")
	cmd.Dir = filepath.Join(dir, ".gox", "_auto")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build ./... inside .gox/_auto failed: %v\n%s", err, out)
	}
}

func TestEmbeddedSDKFlowStandaloneBuild(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "core", "store"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module flowdemo\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "_mod.gox"), []byte("map {\n\troot -> \"./core/App.gox\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "core", "store", "cart.go"), []byte(`package store

import "github.com/govex-go/govex/pkg/flow"

type CartState struct {
	Items []string
}

type CartActions struct {
	Add    func(item string)
	Update func(item string)
}

var Cart = flow.DefineWithActions("cart", CartState{}, func(ctrl flow.Controller[CartState]) CartActions {
	return CartActions{
		Add: func(item string) {
			ctrl.Mutate(func(s *CartState) { s.Items = append(s.Items, item) })
		},
		Update: func(item string) {
			ctrl.Mutate(func(s *CartState) {
				if len(s.Items) > 0 {
					s.Items[0] = item
				}
			})
		},
	}
})

var CartCount = flow.Derived(Cart, func(s CartState) int {
	return len(s.Items)
})
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "core", "App.gox"), []byte(`mod app

import "flowdemo/core/store"

export component App() {
	flow cart = store.Cart
	derived flow count = store.CartCount

	return (
		<main>
			<span>Count: {count}</span>
			<button type="button" onClick={() => cart.Actions.Add("item")}>Add</button>
			<button type="button" onClick={() => cart.Ctrl.Reset()}>Reset</button>
		</main>
	)
}
`), 0o644); err != nil {
		t.Fatal(err)
	}

	b, err := NewBuilder(dir)
	if err != nil {
		t.Fatal(err)
	}
	b.ForceEmbeddedSDK = true
	outBin := filepath.Join(dir, "dist", "flowdemo")
	if _, err := b.Build(outBin, false); err != nil {
		t.Fatalf("standalone embedded SDK build with pkg/flow failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(b.WorkDir, "_sdk", "pkg", "flow", "flow.go")); err != nil {
		t.Fatalf("expected extracted embedded SDK flow.go: %v", err)
	}
}

func TestGeneratedMainHonorsPortEnv(t *testing.T) {
	dir := t.TempDir()
	coreDir := filepath.Join(dir, "core")
	if err := os.MkdirAll(coreDir, 0o755); err != nil {
		t.Fatal(err)
	}
	appSrc := "mod app\n\nexport component App() {\n    return <h1>Hello</h1>\n}\n"
	if err := os.WriteFile(filepath.Join(coreDir, "App.gox"), []byte(appSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	b, err := NewBuilder(dir)
	if err != nil {
		t.Fatalf("NewBuilder: %v", err)
	}

	outBin := filepath.Join(t.TempDir(), "app")
	if _, err := b.Build(outBin, false); err != nil {
		t.Fatalf("Build: %v", err)
	}

	mainGo, err := os.ReadFile(filepath.Join(b.AutoDir, "main.go"))
	if err != nil {
		t.Fatalf("read generated main.go: %v", err)
	}
	content := string(mainGo)

	if !strings.Contains(content, `os.Getenv("PORT")`) {
		t.Error("generated main.go does not read PORT env var")
	}
	if strings.Contains(content, `":3000"`) {
		t.Error("generated main.go still hardcodes :3000 instead of reading PORT")
	}
	if !strings.Contains(content, `"os"`) {
		t.Error("generated main.go is missing the os import")
	}
}

func TestRouterGeneratedMainHonorsPortEnv(t *testing.T) {
	dir := t.TempDir()
	appSrc := `mod __app__

routes {
    "/" -> Home
}

component Home() {
    return <h1>Home</h1>
}
`
	if err := os.WriteFile(filepath.Join(dir, "_app.gox"), []byte(appSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	b, err := NewBuilder(dir)
	if err != nil {
		t.Fatalf("NewBuilder: %v", err)
	}

	outBin := filepath.Join(t.TempDir(), "app")
	if _, err := b.Build(outBin, false); err != nil {
		t.Fatalf("Build: %v", err)
	}

	mainGo, err := os.ReadFile(filepath.Join(b.AutoDir, "main.go"))
	if err != nil {
		t.Fatalf("read generated main.go: %v", err)
	}
	content := string(mainGo)

	if !strings.Contains(content, `os.Getenv("PORT")`) {
		t.Error("router-generated main.go does not read PORT env var")
	}
	if strings.Contains(content, `":3000"`) {
		t.Error("router-generated main.go still hardcodes :3000")
	}
}

func TestBuilderDefaultPortCustom(t *testing.T) {
	t.Run("standard app", func(t *testing.T) {
		dir := t.TempDir()
		appSrc := `mod __app__

export component App() {
    return <h1>CustomPort</h1>
}
`
		if err := os.WriteFile(filepath.Join(dir, "App.gox"), []byte(appSrc), 0o644); err != nil {
			t.Fatal(err)
		}

		b, err := NewBuilder(dir)
		if err != nil {
			t.Fatalf("NewBuilder: %v", err)
		}
		b.DefaultPort = 8080

		outBin := filepath.Join(t.TempDir(), "app")
		if _, err := b.Build(outBin, false); err != nil {
			t.Fatalf("Build: %v", err)
		}

		mainGo, err := os.ReadFile(filepath.Join(b.AutoDir, "main.go"))
		if err != nil {
			t.Fatalf("read generated main.go: %v", err)
		}
		content := string(mainGo)
		if !strings.Contains(content, `port = "8080"`) {
			t.Errorf("expected default port \"8080\" in generated main.go, got:\n%s", content)
		}
		if strings.Contains(content, `port = "3000"`) {
			t.Errorf("unexpected fallback port \"3000\" in generated main.go")
		}
	})

	t.Run("router app", func(t *testing.T) {
		dir := t.TempDir()
		appSrc := `mod __app__

routes {
    "/" -> Home
}

component Home() {
    return <h1>Home</h1>
}
`
		if err := os.WriteFile(filepath.Join(dir, "_app.gox"), []byte(appSrc), 0o644); err != nil {
			t.Fatal(err)
		}

		b, err := NewBuilder(dir)
		if err != nil {
			t.Fatalf("NewBuilder: %v", err)
		}
		b.DefaultPort = 9090

		outBin := filepath.Join(t.TempDir(), "app")
		if _, err := b.Build(outBin, false); err != nil {
			t.Fatalf("Build: %v", err)
		}

		mainGo, err := os.ReadFile(filepath.Join(b.AutoDir, "main.go"))
		if err != nil {
			t.Fatalf("read generated main.go: %v", err)
		}
		content := string(mainGo)
		if !strings.Contains(content, `port = "9090"`) {
			t.Errorf("expected default port \"9090\" in router-generated main.go, got:\n%s", content)
		}
		if strings.Contains(content, `port = "3000"`) {
			t.Errorf("unexpected fallback port \"3000\" in router-generated main.go")
		}
	})
}

func TestCustomMainKeepsGenInsideDotGox(t *testing.T) {
	dir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, "internal", "greeter"), 0o755)
	_ = os.MkdirAll(filepath.Join(dir, "core"), 0o755)
	_ = os.MkdirAll(filepath.Join(dir, ".gox"), 0o755)

	// Simulate a legacy .gox/go.mod from an older GoVex version to verify cleanup.
	if err := os.WriteFile(filepath.Join(dir, ".gox", "go.mod"), []byte("module __gox_internal__\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module customapp\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "internal", "greeter", "greeter.go"), []byte("package greeter\n\nfunc Hello() string { return \"hello internal\" }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "core", "App.gox"), []byte(`mod core

import "customapp/internal/greeter"

export component App() {
	return <p>{greeter.Hello()}</p>
}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(`package main

import (
	"fmt"
	corepkg "customapp/.gox/gen/core"
	goxrt "github.com/govex-go/govex/pkg/runtime"
	"github.com/govex-go/govex/pkg/server"
)

func main() {
	_ = fmt.Sprintf("%T", server.New("custom", func(ctx *goxrt.Context) goxrt.Component {
		return corepkg.NewApp(ctx)
	}))
}
`), 0o644); err != nil {
		t.Fatal(err)
	}

	b, err := NewBuilder(dir)
	if err != nil {
		t.Fatalf("NewBuilder: %v", err)
	}
	if !b.HasCustomMain {
		t.Fatalf("expected HasCustomMain=true")
	}
	if b.GenDir != filepath.Join(dir, ".gox", "gen") {
		t.Fatalf("expected GenDir inside .gox/gen, got %s", b.GenDir)
	}
	outBin := filepath.Join(t.TempDir(), "customapp")
	if _, err := b.Build(outBin, false); err != nil {
		t.Fatalf("Build with custom main failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "gen")); !os.IsNotExist(err) {
		t.Fatalf("expected NO root gen/ folder for custom main")
	}
	if _, err := os.Stat(filepath.Join(dir, ".gox", "go.mod")); !os.IsNotExist(err) {
		t.Fatalf("expected legacy .gox/go.mod to be removed")
	}
	if _, err := os.Stat(outBin); err != nil {
		t.Fatalf("missing built binary: %v", err)
	}
}

func TestRemapGoBuildErrorsToGox(t *testing.T) {
	dir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, "core"), 0o755)
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module remapapp\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "core", "App.gox"), []byte(`mod __app__

type theme struct{}

export component App() {
	t := theme{}
	return <div class={t.MissingField}>hi</div>
}
`), 0o644); err != nil {
		t.Fatal(err)
	}

	b, err := NewBuilder(dir)
	if err != nil {
		t.Fatalf("NewBuilder: %v", err)
	}
	_, err = b.Build(filepath.Join(t.TempDir(), "app"), false)
	if err == nil {
		t.Fatal("expected go build error for t.MissingField")
	}
	msg := err.Error()
	if !strings.Contains(msg, "core/App.gox:7:") {
		t.Fatalf("expected error to point to core/App.gox:7:, got:\n%s", msg)
	}
	if strings.Contains(msg, "_gox.go:") {
		t.Fatalf("expected generated *_gox.go path to be remapped, got:\n%s", msg)
	}
}

func TestRemapGoBuildErrorsInsideJSXExpressions(t *testing.T) {
	dir := writeExportFiles(t, t.TempDir(), map[string]string{
		"go.mod": "module remapjsx\n\ngo 1.24\n",
		"core/App.gox": `mod __app__

component Btn(label string, onClick func()) {
	return <button type="button" onClick={onClick}>{label}</button>
}

export component App() {
	n := 0
	return (
		<div>
			<input type="text" aria-label="name" onInput={(v string) => n += 1} />
			<Btn label="ok" onClick={(x int) => n += x} />
			<p>{missingExpr}</p>
			<Btn
				label={missingLabel}
				onClick={(y int) => n += y}
			/>
			<div
				class={missingClass}
				style={missingStyle}
			/>
			@go(
				if missingCond {
					<span>ok</span>
				}
			)
		</div>
	)
}
`,
	})

	b, err := NewBuilder(dir)
	if err != nil {
		t.Fatalf("NewBuilder: %v", err)
	}
	_, err = b.Build(filepath.Join(t.TempDir(), "app"), false)
	if err == nil {
		t.Fatal("expected go build error for JSX expressions")
	}
	msg := err.Error()
	for _, want := range []string{
		"core/App.gox:11:",
		"core/App.gox:12:",
		"core/App.gox:13:",
		"core/App.gox:15:",
		"core/App.gox:16:",
		"core/App.gox:19:",
		"core/App.gox:20:",
		"core/App.gox:23:",
	} {
		if !strings.Contains(msg, want) {
			t.Fatalf("expected error to contain %s, got:\n%s", want, msg)
		}
	}
	if strings.Contains(msg, "core/App.gox:1:") || strings.Contains(msg, "_gox.go:") {
		t.Fatalf("unexpected fallback or unmapped path in:\n%s", msg)
	}
	if _, err = b.Build(filepath.Join(t.TempDir(), "app"), false); err == nil || !strings.Contains(err.Error(), "core/App.gox:11:") {
		t.Fatalf("expected cached rebuild to preserve core/App.gox:11:, got: %v", err)
	}
}

func TestResolveDefaultGoVersion(t *testing.T) {
	cases := []struct {
		name       string
		runtimeVer string
		minVer     string
		want       string
	}{
		{name: "newer toolchain", runtimeVer: "go1.26.0", minVer: "1.22", want: "1.26"},
		{name: "older toolchain clamped to min", runtimeVer: "go1.21.5", minVer: "1.22", want: "1.22"},
		{name: "fullstack min above runtime", runtimeVer: "go1.23.0", minVer: "1.24", want: "1.24"},
		{name: "devel toolchain falls back to min", runtimeVer: "devel go1.26-abc", minVer: "1.22", want: "1.22"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := resolveDefaultGoVersion(tc.runtimeVer, tc.minVer); got != tc.want {
				t.Fatalf("resolveDefaultGoVersion(%q, %q) = %q, want %q", tc.runtimeVer, tc.minVer, got, tc.want)
			}
		})
	}
}

func TestUpdateManagedGoWorkVersion(t *testing.T) {
	managed := managedGoWorkHeader + "\ngo 1.22\n\nuse (\n\t.\n\t./.gox/_sdk\n\t./.gox/_govex\n)\n"
	got, changed := updateManagedGoWorkVersion(managed, "1.24.2")
	if !changed {
		t.Fatal("expected managed go.work to be updated")
	}
	want := managedGoWorkHeader + "\ngo 1.24.2\n\nuse (\n\t.\n\t./.gox/_sdk\n\t./.gox/_govex\n)\n"
	if got != want {
		t.Fatalf("updated go.work mismatch:\ngot:\n%s\nwant:\n%s", got, want)
	}

	newer := managedGoWorkHeader + "\ngo 1.25\n\nuse .\n"
	if got, changed := updateManagedGoWorkVersion(newer, "1.24"); changed || got != newer {
		t.Fatalf("expected no downgrade, changed=%v got:\n%s", changed, got)
	}

	userAuthored := "go 1.22\n\nuse .\n"
	if got, changed := updateManagedGoWorkVersion(userAuthored, "1.24"); changed || got != userAuthored {
		t.Fatalf("expected user-authored go.work untouched, changed=%v got:\n%s", changed, got)
	}
}

func TestBuilderCheckRefreshesManagedGoWork(t *testing.T) {
	appSrc := "mod app\n\nexport component App() {\n\treturn <h1>Hi</h1>\n}\n"

	t.Run("bumps existing managed root and auto go.work", func(t *testing.T) {
		dir := writeExportFiles(t, t.TempDir(), map[string]string{
			"go.mod":             "module example.com/app\n\ngo 1.24\n",
			"core/App.gox":       appSrc,
			"go.work":            managedGoWorkHeader + "\ngo 1.22\n\nuse (\n\t.\n\t./.gox/_sdk\n\t./.gox/_govex\n)\n",
			".gox/_auto/go.work": managedGoWorkHeader + "\ngo 1.22\n\nuse .\n",
		})
		b, err := NewBuilder(dir)
		if err != nil {
			t.Fatalf("NewBuilder: %v", err)
		}
		if _, err := b.Check(); err != nil {
			t.Fatalf("Check: %v", err)
		}
		for _, rel := range []string{"go.work", ".gox/_auto/go.work"} {
			gotBytes, err := os.ReadFile(filepath.Join(dir, rel))
			if err != nil {
				t.Fatalf("read %s: %v", rel, err)
			}
			got := string(gotBytes)
			if !strings.Contains(got, "\ngo 1.24\n") {
				t.Fatalf("expected %s to be bumped to go 1.24, got:\n%s", rel, got)
			}
		}
	})

	t.Run("leaves user-authored go.work untouched", func(t *testing.T) {
		userWork := "go 1.22\n\nuse .\n"
		dir := writeExportFiles(t, t.TempDir(), map[string]string{
			"go.mod":       "module example.com/app\n\ngo 1.24\n",
			"core/App.gox": appSrc,
			"go.work":      userWork,
		})
		b, err := NewBuilder(dir)
		if err != nil {
			t.Fatalf("NewBuilder: %v", err)
		}
		if _, err := b.Check(); err != nil {
			t.Fatalf("Check: %v", err)
		}
		gotBytes, err := os.ReadFile(filepath.Join(dir, "go.work"))
		if err != nil {
			t.Fatalf("read go.work: %v", err)
		}
		if string(gotBytes) != userWork {
			t.Fatalf("user-authored go.work modified:\ngot:\n%s\nwant:\n%s", string(gotBytes), userWork)
		}
	})

	t.Run("does not create go.work when absent", func(t *testing.T) {
		dir := writeExportFiles(t, t.TempDir(), map[string]string{
			"go.mod":       "module example.com/app\n\ngo 1.24\n",
			"core/App.gox": appSrc,
		})
		b, err := NewBuilder(dir)
		if err != nil {
			t.Fatalf("NewBuilder: %v", err)
		}
		if _, err := b.Check(); err != nil {
			t.Fatalf("Check: %v", err)
		}
		if _, err := os.Stat(filepath.Join(dir, "go.work")); !os.IsNotExist(err) {
			t.Fatalf("expected go.work to remain absent, stat err=%v", err)
		}
		if _, err := os.Stat(filepath.Join(dir, ".gox/_auto/go.work")); !os.IsNotExist(err) {
			t.Fatalf("expected .gox/_auto/go.work to remain absent, stat err=%v", err)
		}
	})
}

func TestInitProjectAlignsGoModVersion(t *testing.T) {
	cases := []struct {
		template string
		wantVer  string
		relPath  string
	}{
		{template: "minimal", wantVer: defaultGoVersion(sdkMinGoVersion), relPath: "go.mod"},
		{template: "app", wantVer: defaultGoVersion(sdkMinGoVersion), relPath: "go.mod"},
		{template: "flow", wantVer: defaultGoVersion(sdkMinGoVersion), relPath: "go.mod"},
		{template: "fullstack", wantVer: defaultGoVersion("1.24"), relPath: "go.mod"},
		{template: "ext", wantVer: defaultGoVersion(sdkMinGoVersion), relPath: "go.mod"},
		{template: "ext", wantVer: defaultGoVersion(sdkMinGoVersion), relPath: "examples/playground/go.mod"},
	}
	for _, tc := range cases {
		t.Run(tc.template+"/"+tc.relPath, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "proj")
			if _, err := InitProject(InitOptions{Dir: dir, Template: tc.template}); err != nil {
				t.Fatalf("InitProject(%q): %v", tc.template, err)
			}
			gotBytes, err := os.ReadFile(filepath.Join(dir, tc.relPath))
			if err != nil {
				t.Fatalf("read %s: %v", tc.relPath, err)
			}
			wantLine := "\ngo " + tc.wantVer + "\n"
			if !strings.Contains(string(gotBytes), wantLine) {
				t.Fatalf("expected %s for template %q to contain %q, got:\n%s", tc.relPath, tc.template, wantLine, string(gotBytes))
			}
		})
	}
}
