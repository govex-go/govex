package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInitProjectAppTemplate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "my-app")
	res, err := InitProject(InitOptions{Dir: dir})
	if err != nil {
		t.Fatalf("InitProject(app) failed: %v", err)
	}
	if res.Template != "app" || res.Module != "my-app" {
		t.Fatalf("unexpected InitResult metadata: %+v", res)
	}

	expectedFiles := []string{
		".gitignore",
		"go.mod",
		"_mod.gox",
		"_app.gox",
		"public/favicon.svg",
		"core/theme/styles.go",
		"core/layouts/Main.gox",
		"core/components/Counter.gox",
		"core/pages/Home.gox",
		"core/pages/About.gox",
		"core/pages/NotFound.gox",
		"AGENTS.md",
	}
	if len(res.Files) != len(expectedFiles) {
		t.Fatalf("expected %d files, got %d: %v", len(expectedFiles), len(res.Files), res.Files)
	}
	for _, rel := range expectedFiles {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(rel))); err != nil {
			t.Fatalf("expected file %s: %v", rel, err)
		}
	}

	goModBytes, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(goModBytes), "module my-app\n") {
		t.Fatalf("expected module my-app in go.mod, got:\n%s", string(goModBytes))
	}

	appGoxBytes, err := os.ReadFile(filepath.Join(dir, "_app.gox"))
	if err != nil {
		t.Fatal(err)
	}
	appGox := string(appGoxBytes)
	if !strings.Contains(appGox, `title         = "My App"`) || !strings.Contains(appGox, `transitions   = "none"`) {
		t.Fatalf("unexpected _app.gox contents:\n%s", appGox)
	}

	b, err := NewBuilder(dir)
	if err != nil {
		t.Fatalf("NewBuilder failed: %v", err)
	}
	checked, err := b.Check()
	if err != nil {
		t.Fatalf("b.Check() on app template failed: %v", err)
	}
	if checked != 6 {
		t.Fatalf("expected 6 checked .gox files, got %d", checked)
	}

	b.ForceEmbeddedSDK = true
	outBin := filepath.Join(dir, "dist", "my-app")
	stats, err := b.Build(outBin, false)
	if err != nil {
		t.Fatalf("b.Build(ForceEmbeddedSDK=true) on app template failed: %v", err)
	}
	if stats.GoxCompiled != 6 {
		t.Fatalf("expected 6 compiled .gox files, got %d", stats.GoxCompiled)
	}
	if _, err := os.Stat(filepath.Join(b.AutoDir, "_static", "favicon.svg")); err != nil {
		t.Fatalf("expected staged static asset .gox/_static/favicon.svg: %v", err)
	}
	if _, err := os.Stat(outBin); err != nil {
		t.Fatalf("expected output binary at %s: %v", outBin, err)
	}
}

func TestInitProjectMinimalTemplate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "mini-site")
	res, err := InitProject(InitOptions{Dir: dir, Template: "minimal"})
	if err != nil {
		t.Fatalf("InitProject(minimal) failed: %v", err)
	}
	if res.Template != "minimal" || res.Module != "mini-site" {
		t.Fatalf("unexpected InitResult metadata: %+v", res)
	}

	expectedFiles := []string{
		".gitignore",
		"go.mod",
		"_mod.gox",
		"core/App.gox",
		"core/styles/app.css",
		"AGENTS.md",
	}
	if len(res.Files) != len(expectedFiles) {
		t.Fatalf("expected %d files, got %d: %v", len(expectedFiles), len(res.Files), res.Files)
	}
	for _, rel := range expectedFiles {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(rel))); err != nil {
			t.Fatalf("expected file %s: %v", rel, err)
		}
	}

	b, err := NewBuilder(dir)
	if err != nil {
		t.Fatalf("NewBuilder failed: %v", err)
	}
	checked, err := b.Check()
	if err != nil {
		t.Fatalf("b.Check() on minimal template failed: %v", err)
	}
	if checked != 1 {
		t.Fatalf("expected 1 checked .gox file, got %d", checked)
	}

	b.ForceEmbeddedSDK = true
	outBin := filepath.Join(dir, "dist", "mini-site")
	stats, err := b.Build(outBin, false)
	if err != nil {
		t.Fatalf("b.Build(ForceEmbeddedSDK=true) on minimal template failed: %v", err)
	}
	if stats.GoxCompiled != 1 {
		t.Fatalf("expected 1 compiled .gox file, got %d", stats.GoxCompiled)
	}
	if _, err := os.Stat(outBin); err != nil {
		t.Fatalf("expected output binary at %s: %v", outBin, err)
	}
}

func TestInitProjectOverwriteProtectionAndErrors(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "safe-app")
	if _, err := InitProject(InitOptions{Dir: dir}); err != nil {
		t.Fatalf("initial InitProject failed: %v", err)
	}

	customMod := "// keep me\nmap { root -> \"./_app.gox\" }\n"
	if err := os.WriteFile(filepath.Join(dir, "_mod.gox"), []byte(customMod), 0o644); err != nil {
		t.Fatal(err)
	}
	customApp := "// custom _app.gox\n"
	if err := os.WriteFile(filepath.Join(dir, "_app.gox"), []byte(customApp), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := InitProject(InitOptions{Dir: dir}); err == nil || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("expected overwrite protection error mentioning --force, got: %v", err)
	}
	gotMod, _ := os.ReadFile(filepath.Join(dir, "_mod.gox"))
	gotApp, _ := os.ReadFile(filepath.Join(dir, "_app.gox"))
	if string(gotMod) != customMod || string(gotApp) != customApp {
		t.Fatalf("existing files were modified despite overwrite refusal")
	}

	// Cross-template sentinel check: existing core/App.gox blocks app template without --force
	crossDir := filepath.Join(t.TempDir(), "cross-app")
	if err := os.MkdirAll(filepath.Join(crossDir, "core"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(crossDir, "core", "App.gox"), []byte("mod app\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := InitProject(InitOptions{Dir: crossDir}); err == nil || !strings.Contains(err.Error(), "core/App.gox") {
		t.Fatalf("expected cross-template refusal mentioning core/App.gox, got: %v", err)
	}
	if _, err := os.Stat(filepath.Join(crossDir, "_app.gox")); !os.IsNotExist(err) {
		t.Fatalf("expected _app.gox not to be created when InitProject refuses to overwrite")
	}

	// Force overwrites cleanly
	if _, err := InitProject(InitOptions{Dir: dir, Force: true}); err != nil {
		t.Fatalf("InitProject(Force=true) failed: %v", err)
	}
	afterMod, _ := os.ReadFile(filepath.Join(dir, "_mod.gox"))
	if string(afterMod) == customMod {
		t.Fatalf("expected _mod.gox to be overwritten with Force=true")
	}

	// Unknown template
	if _, err := InitProject(InitOptions{Dir: filepath.Join(t.TempDir(), "bad-tmpl"), Template: "unknown"}); err == nil ||
		!strings.Contains(err.Error(), "app") || !strings.Contains(err.Error(), "minimal") {
		t.Fatalf("expected unknown template error listing valid options, got: %v", err)
	}

	// Target path is an existing file
	regularFile := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(regularFile, []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := InitProject(InitOptions{Dir: regularFile}); err == nil || !strings.Contains(err.Error(), "not a directory") {
		t.Fatalf("expected not-a-directory error, got: %v", err)
	}
}

func TestInitProjectFlowTemplate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "flow-app")
	res, err := InitProject(InitOptions{Dir: dir, Template: "flow"})
	if err != nil {
		t.Fatalf("InitProject(flow) failed: %v", err)
	}
	if res.Template != "flow" || res.Module != "flow-app" {
		t.Fatalf("unexpected InitResult metadata: %+v", res)
	}

	expectedFiles := []string{
		".gitignore",
		"go.mod",
		"_mod.gox",
		"_app.gox",
		"public/favicon.svg",
		"core/store/tasks.go",
		"core/theme/styles.go",
		"core/layouts/Main.gox",
		"core/pages/Home.gox",
		"core/pages/About.gox",
		"core/pages/NotFound.gox",
		"AGENTS.md",
	}
	if len(res.Files) != len(expectedFiles) {
		t.Fatalf("expected %d files, got %d: %v", len(expectedFiles), len(res.Files), res.Files)
	}
	for _, rel := range expectedFiles {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(rel))); err != nil {
			t.Fatalf("expected file %s: %v", rel, err)
		}
	}

	homeBytes, err := os.ReadFile(filepath.Join(dir, "core", "pages", "Home.gox"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(homeBytes), "{{MOD}}") || !strings.Contains(string(homeBytes), `"flow-app/core/store"`) {
		t.Fatalf("expected module placeholder substituted in Home.gox:\n%s", string(homeBytes))
	}
	if !strings.Contains(string(homeBytes), "onKeyDown") || !strings.Contains(string(homeBytes), `draft = ""`) {
		t.Fatalf("expected Enter submit and draft reset in Home.gox:\n%s", string(homeBytes))
	}

	b, err := NewBuilder(dir)
	if err != nil {
		t.Fatalf("NewBuilder failed: %v", err)
	}
	// Check prints lint warnings to stdout; capture them so the test can
	// assert the starter is warning-free, not just error-free.
	outFile, err := os.Create(filepath.Join(t.TempDir(), "check-out"))
	if err != nil {
		t.Fatal(err)
	}
	oldStdout := os.Stdout
	os.Stdout = outFile
	checked, checkErr := b.Check()
	os.Stdout = oldStdout
	outFile.Close()
	if checkErr != nil {
		t.Fatalf("b.Check() on flow template failed: %v", checkErr)
	}
	checkOut, err := os.ReadFile(outFile.Name())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(checkOut), "⚠") {
		t.Fatalf("expected zero warnings from b.Check() on flow template, got:\n%s", string(checkOut))
	}
	if checked != 5 {
		t.Fatalf("expected 5 checked .gox files, got %d", checked)
	}

	b.ForceEmbeddedSDK = true
	outBin := filepath.Join(dir, "dist", "flow-app")
	stats, err := b.Build(outBin, false)
	if err != nil {
		t.Fatalf("b.Build(ForceEmbeddedSDK=true) on flow template failed: %v", err)
	}
	if stats.GoxCompiled != 5 {
		t.Fatalf("expected 5 compiled .gox files, got %d", stats.GoxCompiled)
	}
	if _, err := os.Stat(outBin); err != nil {
		t.Fatalf("expected output binary at %s: %v", outBin, err)
	}
}

func TestInitProjectFullstackTemplate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "my-fullstack")
	res, err := InitProject(InitOptions{
		Dir:      dir,
		Template: "fullstack",
	})
	if err != nil {
		t.Fatalf("InitProject(fullstack) failed: %v", err)
	}
	if res.Template != "fullstack" {
		t.Fatalf("expected template fullstack, got %q", res.Template)
	}

	for _, rel := range []string{
		"main.go",
		"server/services/status.go",
		"server/api/routes.go",
		"core/store/status.go",
		"core/components/StatusCard.gox",
	} {
		if _, err := os.Stat(filepath.Join(dir, rel)); err != nil {
			t.Fatalf("expected scaffolded file %s: %v", rel, err)
		}
	}

	b, err := NewBuilder(dir)
	if err != nil {
		t.Fatalf("NewBuilder: %v", err)
	}
	if !b.HasCustomMain {
		t.Fatalf("expected HasCustomMain=true for fullstack template")
	}
	checked, err := b.Check()
	if err != nil {
		t.Fatalf("b.Check on fullstack template failed: %v", err)
	}
	if checked != 5 {
		t.Fatalf("expected 5 checked .gox files, got %d", checked)
	}

	b.ForceEmbeddedSDK = true
	outBin := filepath.Join(dir, "dist", "fullstack-app")
	stats, err := b.Build(outBin, false)
	if err != nil {
		t.Fatalf("b.Build(ForceEmbeddedSDK=true) on fullstack template failed: %v", err)
	}
	if stats.GoxCompiled != 5 {
		t.Fatalf("expected 5 compiled .gox files, got %d", stats.GoxCompiled)
	}
	if _, err := os.Stat(outBin); err != nil {
		t.Fatalf("expected output binary at %s: %v", outBin, err)
	}
}

func TestInitProjectExtTemplate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "my-ui")
	res, err := InitProject(InitOptions{
		Dir:      dir,
		Template: "ext",
	})
	if err != nil {
		t.Fatalf("InitProject(ext) failed: %v", err)
	}
	if res.Template != "ext" {
		t.Fatalf("expected template ext, got %q", res.Template)
	}
	for _, rel := range []string{"_mod.gox", "entry.gox", "components/Button.gox", "examples/playground/_mod.gox", "examples/playground/App.gox", "README.md", "go.mod"} {
		if _, err := os.Stat(filepath.Join(dir, rel)); err != nil {
			t.Fatalf("missing %s: %v", rel, err)
		}
	}

	b, err := NewBuilder(dir)
	if err != nil {
		t.Fatalf("NewBuilder: %v", err)
	}
	if _, err := b.Check(); err != nil {
		t.Fatalf("b.Check on ext template failed: %v", err)
	}

	bPlayground, err := NewBuilder(filepath.Join(dir, "examples", "playground"))
	if err != nil {
		t.Fatalf("NewBuilder playground: %v", err)
	}
	if _, err := bPlayground.Check(); err != nil {
		t.Fatalf("bPlayground.Check on ext template playground failed: %v", err)
	}
}
