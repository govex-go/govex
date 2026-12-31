package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunCompileResolvesRootModFileForNestedFiles(t *testing.T) {
	dir := t.TempDir()
	coreDir := filepath.Join(dir, "core")
	uiDir := filepath.Join(coreDir, "components")
	if err := os.MkdirAll(uiDir, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, "_mod.gox"), []byte(`map {
	root -> "./core/App.gox"
	ui   -> "./core/components/"
}
`), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(uiDir, "Header.gox"), []byte(`mod ui

export component Header(title string) {
	return <header>{title}</header>
}
`), 0o644); err != nil {
		t.Fatal(err)
	}

	appFile := filepath.Join(coreDir, "App.gox")
	if err := os.WriteFile(appFile, []byte(`mod app

from "ui" use { Header }

export component App() {
	return <Header title="GoVex" />
}
`), 0o644); err != nil {
		t.Fatal(err)
	}

	// Run from project root with nested relative path `core/App.gox`
	prevWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(prevWD) }()

	outDir := filepath.Join(dir, "out")
	if err := runCompile(filepath.Join("core", "App.gox"), outDir, false); err != nil {
		t.Fatalf("runCompile nested file failed: %v", err)
	}

	genPath := filepath.Join(outDir, "app", "app_gox.go")
	genBytes, err := os.ReadFile(genPath)
	if err != nil {
		t.Fatalf("expected generated file at %s: %v", genPath, err)
	}
	code := string(genBytes)
	if !strings.Contains(code, `ui "__gox_internal__/gen/ui"`) || !strings.Contains(code, `ui.NewHeader(ctx, "GoVex")`) {
		t.Fatalf("expected resolved ui.NewHeader import and call, got:\n%s", code)
	}

	// Also verify stdout compilation works from inside a nested directory
	if err := os.Chdir(coreDir); err != nil {
		t.Fatal(err)
	}
	if err := runCompile("App.gox", "", true); err != nil {
		t.Fatalf("runCompile --stdout from nested dir failed: %v", err)
	}
}

func TestRunCompileStandaloneWithoutModFile(t *testing.T) {
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "App.gox")
	if err := os.WriteFile(srcPath, []byte(`mod app

export component App() {
	return <h1>Standalone</h1>
}
`), 0o644); err != nil {
		t.Fatal(err)
	}

	outDir := filepath.Join(dir, "out")
	if err := runCompile(srcPath, outDir, false); err != nil {
		t.Fatalf("runCompile standalone failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(outDir, "app", "app_gox.go")); err != nil {
		t.Fatalf("expected standalone generated file: %v", err)
	}
}

func TestRunCheckExamplesHaveNoAccessibilityWarnings(t *testing.T) {
	for _, example := range []string{"hello", "taskboard"} {
		t.Run(example, func(t *testing.T) {
			outputPath := filepath.Join(t.TempDir(), "check-output.txt")
			output, err := os.Create(outputPath)
			if err != nil {
				t.Fatal(err)
			}
			defer output.Close()

			stdout := os.Stdout
			defer func() { os.Stdout = stdout }()
			os.Stdout = output
			if err := runCheck([]string{filepath.Join("..", "..", "examples", example)}); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(outputPath)
			if err != nil {
				t.Fatal(err)
			}
			if text := string(data); strings.Contains(text, "W035") || strings.Contains(text, "W037") {
				t.Fatalf("unexpected accessibility warnings:\n%s", text)
			}
		})
	}
}

func TestRunCheckProject(t *testing.T) {
	dir := t.TempDir()
	write := func(name, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// check must not invoke the Go toolchain or write generated output.
	t.Setenv("PATH", t.TempDir())
	write("App.gox", "mod app\nexport component App() { return <h1>Hello</h1> }")
	if err := runCheck([]string{dir}); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("unexpected project contents after check: %v, %v", entries, err)
	}

	write("_mod.gox", "map {\n  root -> \"./missing.gox\"\n}")
	if err := runCheck([]string{dir}); err == nil || !strings.Contains(err.Error(), "E020") {
		t.Fatalf("expected an alias diagnostic, got %v", err)
	}
	write("_mod.gox", "map {\n  root -> \"./App.gox\"\n}")
	write("App.gox", "mod app\ncomponent App() { return <h1>Hello</h1> }")
	if err := runCheck([]string{dir}); err == nil || !strings.Contains(err.Error(), "must be exported") {
		t.Fatalf("expected an entrypoint error, got %v", err)
	}
	write("A.gox", "mod a\nfrom \"unknown\" use { Missing }")
	write("B.gox", "mod b\nfrom \"unknown\" use { Missing }")
	if err := runCheck([]string{dir}); err == nil || !strings.Contains(err.Error(), "A.gox") ||
		!strings.Contains(err.Error(), "B.gox") || !strings.Contains(err.Error(), "E001") {
		t.Fatalf("expected diagnostics from both sources, got %v", err)
	}
}

func TestParseBuildArgsPort(t *testing.T) {
	dir, out, port, clientJS, allowLocalExt, err := parseBuildArgs([]string{"website", "-o", "bin/app", "--port", "8080", "--client-js"})
	if err != nil {
		t.Fatalf("parseBuildArgs failed: %v", err)
	}
	if dir != "website" || out != "bin/app" || port != 8080 || !clientJS || allowLocalExt {
		t.Fatalf("unexpected parsed args: dir=%q out=%q port=%d clientJS=%v allowLocalExt=%v", dir, out, port, clientJS, allowLocalExt)
	}

	_, _, port2, _, _, err := parseBuildArgs([]string{"-p=4040"})
	if err != nil || port2 != 4040 {
		t.Fatalf("expected -p=4040 to parse port 4040, got port=%d err=%v", port2, err)
	}

	_, _, portDefault, clientJSDefault, _, err := parseBuildArgs(nil)
	if err != nil || portDefault != 3000 || clientJSDefault {
		t.Fatalf("expected default port 3000, got port=%d err=%v", portDefault, err)
	}

	for _, bad := range [][]string{
		{"--port"},
		{"--port", "0"},
		{"--port", "70000"},
		{"--port=abc"},
		{"--unknown"},
	} {
		if _, _, _, _, _, err := parseBuildArgs(bad); err == nil {
			t.Errorf("expected error for args %v, got nil", bad)
		}
	}
}

func TestParseDevArgs(t *testing.T) {
	cfg, err := parseDevArgs([]string{"website", "--port", "8080", "--client-js", "--preview", "examples/playground.gox"})
	if err != nil {
		t.Fatalf("parseDevArgs failed: %v", err)
	}
	if cfg.dir != "website" || cfg.port != 8080 || !cfg.clientJS || cfg.allowLocalExt || cfg.previewFile != "examples/playground.gox" {
		t.Fatalf("unexpected parsed args: %+v", cfg)
	}

	cfg2, err := parseDevArgs([]string{"-p=4040", "--preview=app.gox"})
	if err != nil || cfg2.port != 4040 || cfg2.previewFile != "app.gox" {
		t.Fatalf("expected -p=4040 --preview=app.gox, got %+v err=%v", cfg2, err)
	}

	cfgDef, err := parseDevArgs(nil)
	if err != nil || cfgDef.port != 3000 || cfgDef.clientJS || cfgDef.previewFile != "" {
		t.Fatalf("expected defaults port=3000 clientJS=false, got %+v err=%v", cfgDef, err)
	}

	for _, bad := range [][]string{
		{"--port"},
		{"--port", "0"},
		{"--port", "70000"},
		{"--port=abc"},
		{"--preview"},
		{"--preview="},
		{"--unknown"},
	} {
		if _, err := parseDevArgs(bad); err == nil {
			t.Errorf("expected error for args %v, got nil", bad)
		}
	}
}

func TestRunCheckTypecheckFlags(t *testing.T) {
	dir := t.TempDir()
	app := filepath.Join(dir, "App.gox")
	if err := os.WriteFile(app, []byte("mod app\nexport component App() { return <p>{missingName}</p> }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := runCheck([]string{dir}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".gox")); !os.IsNotExist(err) {
		t.Fatal("plain check wrote generated files")
	}
	for _, args := range [][]string{{"--typecheck", dir}, {dir, "-t"}} {
		err := runCheck(args)
		if err == nil || !strings.Contains(err.Error(), "App.gox:2:") || !strings.Contains(err.Error(), "missingName") {
			t.Fatalf("check %v: expected mapped Go error, got %v", args, err)
		}
	}
	if err := os.WriteFile(app, []byte("mod app\nexport component App() { return <p>Hello</p> }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := runCheck([]string{dir, "-t", "--refresh-cache"}); err != nil {
		t.Fatalf("valid project: %v", err)
	}
}
