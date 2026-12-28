package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/govex-go/govex/internal/modfile"
)

func TestBuilderCompilesEncapsulatedPackageAndBridgesGoMod(t *testing.T) {
	dir := t.TempDir()

	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/app\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "_mod.gox"), []byte("map {\n    root  -> \"./core/App.gox\"\n    toast -> \"./.gox/pkg/vex-toast-12345678@v0.1.0/\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "core"), 0o755); err != nil {
		t.Fatal(err)
	}
	appGox := `mod app

from "toast" use { Toast }
from "toast" use "toast.css"

export component App() {
    return (
        <main>
            <Toast title="Hello" />
        </main>
    )
}
`
	if err := os.WriteFile(filepath.Join(dir, "core", "App.gox"), []byte(appGox), 0o644); err != nil {
		t.Fatal(err)
	}

	pkgDir := filepath.Join(dir, ".gox", "pkg", "vex-toast-12345678@v0.1.0")
	if err := os.MkdirAll(filepath.Join(pkgDir, "src", "components"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(pkgDir, "src", "styles"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(pkgDir, "core", "fmtutil"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(pkgDir, "go.mod"), []byte("module github.com/acme/vex-toast\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "core", "fmtutil", "fmtutil.go"), []byte("package fmtutil\n\nfunc Prefix(s string) string { return \"[toast] \" + s }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pkgMod := `pkg {
    name  -> "vex-toast"
    entry -> "./index.gox"
}
map {
    components -> "./src/components/"
    css        -> "./src/styles/"
}
`
	if err := os.WriteFile(filepath.Join(pkgDir, "_mod.gox"), []byte(pkgMod), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "index.gox"), []byte("mod vex_toast\n\nfrom \"components\" export { Toast }\nfrom \"css\" export \"toast.css\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	toastGox := `mod components

import "github.com/acme/vex-toast/core/fmtutil"

export component Toast(title string) {
    return <div>{fmtutil.Prefix(title)}</div>
}
`
	if err := os.WriteFile(filepath.Join(pkgDir, "src", "components", "Toast.gox"), []byte(toastGox), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "src", "styles", "toast.css"), []byte(".toast { color: blue; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	b, err := NewBuilder(dir)
	if err != nil {
		t.Fatalf("NewBuilder failed: %v", err)
	}
	if _, err := b.Check(); err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if err := b.EnsureGoMod(); err != nil {
		t.Fatalf("EnsureGoMod failed: %v", err)
	}
	goModBytes, err := os.ReadFile(filepath.Join(b.AutoDir, "go.mod"))
	if err != nil {
		t.Fatalf("read .gox/_auto/go.mod failed: %v", err)
	}
	goModStr := string(goModBytes)
	if !strings.Contains(goModStr, "require github.com/acme/vex-toast") || !strings.Contains(goModStr, "replace github.com/acme/vex-toast =>") {
		t.Fatalf("expected .gox/_auto/go.mod to bridge extension go.mod, got:\n%s", goModStr)
	}
	if _, err := b.Build(filepath.Join(dir, "app-bin"), false); err != nil {
		t.Fatalf("Build failed: %v", err)
	}
}

func TestBuilderTreeShakesUnusedPackageModules(t *testing.T) {
	dir := t.TempDir()

	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/treeshake\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "_mod.gox"), []byte("map {\n    root  -> \"./core/App.gox\"\n    icons -> \"./.gox/pkg/govex-icons-12345678@v0.1.0/\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "core"), 0o755); err != nil {
		t.Fatal(err)
	}
	appGox := `mod app

from "icons" use { Check }

export component App() {
    return <Check />
}
`
	if err := os.WriteFile(filepath.Join(dir, "core", "App.gox"), []byte(appGox), 0o644); err != nil {
		t.Fatal(err)
	}

	pkgDir := filepath.Join(dir, ".gox", "pkg", "govex-icons-12345678@v0.1.0")
	for _, sub := range []string{"icons_check", "icons_unused"} {
		if err := os.MkdirAll(filepath.Join(pkgDir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	pkgMod := `pkg {
    name  -> "icons"
    entry -> "./index.gox"
}
map {
    icons_check  -> "./icons_check/"
    icons_unused -> "./icons_unused/"
}
`
	if err := os.WriteFile(filepath.Join(pkgDir, "_mod.gox"), []byte(pkgMod), 0o644); err != nil {
		t.Fatal(err)
	}
	indexGox := `mod icons

from "icons_check" export { Check }
from "icons_unused" export { Unused }
`
	if err := os.WriteFile(filepath.Join(pkgDir, "index.gox"), []byte(indexGox), 0o644); err != nil {
		t.Fatal(err)
	}
	checkGox := `mod icons_check

export component Check(size int = 24) {
    return <svg width={size}></svg>
}
`
	if err := os.WriteFile(filepath.Join(pkgDir, "icons_check", "Check.gox"), []byte(checkGox), 0o644); err != nil {
		t.Fatal(err)
	}
	unusedGox := `mod icons_unused

export component Unused(size int = 24) {
    return <svg width={size}></svg>
}
`
	if err := os.WriteFile(filepath.Join(pkgDir, "icons_unused", "Unused.gox"), []byte(unusedGox), 0o644); err != nil {
		t.Fatal(err)
	}

	b, err := NewBuilder(dir)
	if err != nil {
		t.Fatalf("NewBuilder failed: %v", err)
	}
	checked, err := b.Check()
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if checked != 3 {
		t.Fatalf("expected 3 checked files (App.gox, index.gox, Check.gox), got %d", checked)
	}
	stats, err := b.Build(filepath.Join(dir, "app-bin"), false)
	if err != nil {
		t.Fatalf("Build failed: %v", err)
	}
	if stats.GoxCompiled != 3 {
		t.Fatalf("expected 3 compiled .gox files (tree-shaken), got %d", stats.GoxCompiled)
	}
}

func TestBuilderTreeShakesSingleDirWildcardExport(t *testing.T) {
	dir := t.TempDir()

	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/iconsdemo\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "_mod.gox"), []byte("map {\n    root  -> \"./core/App.gox\"\n    icons -> \"./.gox/pkg/govex-icons-12345678@v0.1.0/\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "core"), 0o755); err != nil {
		t.Fatal(err)
	}
	appGox := `mod app

from "icons" use { Check }

export component App() {
    return <Check />
}
`
	if err := os.WriteFile(filepath.Join(dir, "core", "App.gox"), []byte(appGox), 0o644); err != nil {
		t.Fatal(err)
	}

	pkgDir := filepath.Join(dir, ".gox", "pkg", "govex-icons-12345678@v0.1.0")
	svgDir := filepath.Join(pkgDir, "src", "icons")
	if err := os.MkdirAll(svgDir, 0o755); err != nil {
		t.Fatal(err)
	}

	pkgMod := `pkg {
    name  -> "icons"
    entry -> "./index.gox"
}
map {
    svg -> "./src/icons/"
}
`
	if err := os.WriteFile(filepath.Join(pkgDir, "_mod.gox"), []byte(pkgMod), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "index.gox"), []byte("mod icons\n\nfrom \"svg\" export *\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(svgDir, "Check.gox"), []byte("mod svg\n\nexport component Check(size int = 24) {\n    return <svg width={size}></svg>\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(svgDir, "Unused.gox"), []byte("mod svg\n\nexport component Unused(size int = 24) {\n    return <svg width={size}></svg>\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	b, err := NewBuilder(dir)
	if err != nil {
		t.Fatalf("NewBuilder failed: %v", err)
	}
	checked, err := b.Check()
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if checked != 3 {
		t.Fatalf("expected 3 checked files (App.gox, index.gox, Check.gox), got %d", checked)
	}
	stats, err := b.Build(filepath.Join(dir, "app-bin"), false)
	if err != nil {
		t.Fatalf("Build failed: %v", err)
	}
	if stats.GoxCompiled != 3 {
		t.Fatalf("expected 3 compiled .gox files (file-level tree-shaken), got %d", stats.GoxCompiled)
	}
}

func TestEnsureGoModBlockClosingComment(t *testing.T) {
	t.Setenv("GOWORK", "off")
	for _, tc := range []struct {
		name  string
		block string
	}{
		{"require", "require (\n\texample.com/one v1.0.0\n) // first block\n"},
		{"replace", "replace (\n\texample.com/one => ../one\n) // first block\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			rootMod := filepath.Join(dir, "go.mod")
			src := "module example.com/app\n\ngo 1.22\n\n" + tc.block +
				"require example.com/two v1.0.0\nreplace example.com/two => ../example-dep\n" +
				"exclude example.com/unused v1.0.0\n"
			if err := os.WriteFile(rootMod, []byte(src), 0o644); err != nil {
				t.Fatal(err)
			}
			if out, err := exec.Command("go", "mod", "edit", "-json", rootMod).CombinedOutput(); err != nil {
				t.Fatalf("Go cannot parse the fixture: %v\n%s", err, out)
			}
			b, err := NewBuilder(dir)
			if err != nil {
				t.Fatal(err)
			}
			b.ForceEmbeddedSDK = true
			if err := b.EnsureGoMod(); err != nil {
				t.Fatal(err)
			}
			generatedMod := filepath.Join(b.AutoDir, "go.mod")
			if out, err := exec.Command("go", "mod", "edit", "-json", generatedMod).CombinedOutput(); err != nil {
				t.Fatalf("Go cannot parse the generated go.mod: %v\n%s", err, out)
			}
			got, err := os.ReadFile(generatedMod)
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{"example.com/two v1.0.0\n", "replace example.com/two => \"" + filepath.ToSlash(filepath.Join(dir, "../example-dep")) + "\"\n"} {
				if !strings.Contains(string(got), want) {
					t.Errorf("expected generated go.mod to contain %q, got:\n%s", want, got)
				}
			}
			if strings.Contains(string(got), "exclude example.com/unused") {
				t.Errorf("copied an unrelated exclude directive into generated go.mod:\n%s", got)
			}
		})
	}
}

func TestEnsureGoModPreservesRequireIndirectness(t *testing.T) {
	t.Setenv("GOWORK", "off")
	const path = "example.com/shared"
	readIndirect := func(t *testing.T, modFile string) bool {
		t.Helper()
		out, err := exec.Command("go", "mod", "edit", "-json", modFile).Output()
		if err != nil {
			t.Fatalf("parse %s: %v", modFile, err)
		}
		var mod struct {
			Require []struct {
				Path     string
				Indirect bool
			}
		}
		if err := json.Unmarshal(out, &mod); err != nil {
			t.Fatal(err)
		}
		for _, req := range mod.Require {
			if req.Path == path {
				return req.Indirect
			}
		}
		t.Fatalf("%s missing require for %s", modFile, path)
		return false
	}

	for _, tc := range []struct {
		name, comment string
		indirect      bool
	}{
		{"direct_with_comment", " // used directly but was indirect before", false},
		{"indirect_with_explanation", " // indirect; from the other module", true},
		{"indirect", " // indirect", true},
		{"direct", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			rootMod := filepath.Join(dir, "go.mod")
			src := "module example.com/app\n\ngo 1.22\n\nrequire " + path + " v1.0.0" + tc.comment + "\n"
			if err := os.WriteFile(rootMod, []byte(src), 0o644); err != nil {
				t.Fatal(err)
			}
			if got := readIndirect(t, rootMod); got != tc.indirect {
				t.Fatalf("Go read the input as Indirect=%v, want %v", got, tc.indirect)
			}
			b, err := NewBuilder(dir)
			if err != nil {
				t.Fatal(err)
			}
			b.ForceEmbeddedSDK = true
			if err := b.EnsureGoMod(); err != nil {
				t.Fatal(err)
			}
			if got := readIndirect(t, filepath.Join(b.AutoDir, "go.mod")); got != tc.indirect {
				t.Errorf("generated require has Indirect=%v, want %v", got, tc.indirect)
			}
		})
	}
}

func TestEnsureGoModPreservesMainModuleWithPlus(t *testing.T) {
	t.Setenv("GOWORK", "off")
	const module = "example.com/tool++"
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module "+module+"\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tool.go"), []byte("package tool\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "list", ".")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil || strings.TrimSpace(string(out)) != module {
		t.Fatalf("Go did not resolve the input module: %v\n%s", err, out)
	}
	b, err := NewBuilder(dir)
	if err != nil {
		t.Fatal(err)
	}
	b.ForceEmbeddedSDK = true
	if err := b.EnsureGoMod(); err != nil {
		t.Fatal(err)
	}
	modFile := filepath.Join(b.AutoDir, "go.mod")
	if out, err := exec.Command("go", "mod", "edit", "-json", modFile).CombinedOutput(); err != nil {
		t.Fatalf("Go cannot parse the generated module: %v\n%s", err, out)
	}
	data, err := os.ReadFile(modFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"require " + module + " ", "replace " + module + " => " + strconv.Quote(filepath.ToSlash(dir)) + "\n"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("generated go.mod missing %q", want)
		}
	}
}

func TestEnsureGoModResolvesLocalModules(t *testing.T) {
	t.Setenv("GOWORK", "off")
	for _, tc := range []struct {
		name    string
		module  string
		imports string
	}{
		{"relative replace", "example.com/app", "example.com/dep"},
		{"versioned root", "example.com/app/v2", "example.com/app/v2"},
		{"gopkg.in versioned root", "gopkg.in/example/app.v3", "gopkg.in/example/app.v3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			goMod := "module " + tc.module + "\n\ngo 1.22\n"
			if tc.imports != tc.module {
				goMod += "\nrequire example.com/dep v1.0.0\nreplace (\n\texample.com/dep => \"./local dep\" // local dependency\n)\n"
				dep := filepath.Join(dir, "local dep")
				if err := os.Mkdir(dep, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dep, "go.mod"), []byte("module example.com/dep\n\ngo 1.22\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dep, "dep.go"), []byte("package dep\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(goMod), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "app.go"), []byte("package app\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			b, err := NewBuilder(dir)
			if err != nil {
				t.Fatal(err)
			}
			b.ForceEmbeddedSDK = true
			if err := b.EnsureGoMod(); err != nil {
				t.Fatal(err)
			}
			for _, cwd := range []string{dir, b.AutoDir} {
				cmd := exec.Command("go", "list", "-mod=mod", tc.imports)
				cmd.Dir = cwd
				if got, err := cmd.CombinedOutput(); err != nil || strings.TrimSpace(string(got)) != tc.imports {
					t.Errorf("go list in %s: %v\n%s", cwd, err, got)
				}
			}
		})
	}
}

func TestEnsureGoModBridgesModulePathsWithSpaces(t *testing.T) {
	t.Setenv("GOWORK", "off")
	for _, tc := range []struct {
		name, project, extension string
	}{
		{name: "root", project: "project with space"},
		{name: "extension", project: "project", extension: "extension with space"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project := filepath.Join(t.TempDir(), tc.project)
			moduleDir := project
			if tc.extension != "" {
				moduleDir = filepath.Join(project, ".gox", "pkg", tc.extension)
			}
			if err := os.MkdirAll(moduleDir, 0o755); err != nil {
				t.Fatal(err)
			}
			if tc.extension != "" {
				manifest := "map {\n    ext -> \"./.gox/pkg/" + tc.extension + "/\"\n}\n"
				if err := os.WriteFile(filepath.Join(project, "_mod.gox"), []byte(manifest), 0o644); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(moduleDir, "_mod.gox"), []byte("pkg {\n    name -> \"ext\"\n    entry -> \"./index.gox\"\n}\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(moduleDir, "index.gox"), []byte("mod ext\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			const module = "example.com/local"
			if err := os.WriteFile(filepath.Join(moduleDir, "go.mod"), []byte("module "+module+"\n\ngo 1.22\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(moduleDir, "local.go"), []byte("package local\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			b, err := NewBuilder(project)
			if err != nil {
				t.Fatal(err)
			}
			b.ForceEmbeddedSDK = true
			if err := b.EnsureGoMod(); err != nil {
				t.Fatal(err)
			}
			for _, cwd := range []string{moduleDir, b.AutoDir} {
				cmd := exec.Command("go", "list", "-mod=mod", module)
				cmd.Dir = cwd
				if got, err := cmd.CombinedOutput(); err != nil || strings.TrimSpace(string(got)) != module {
					t.Errorf("go list in %s: %v\n%s", cwd, err, got)
				}
			}
		})
	}
}

func TestEnsureGoModRejectsInvalidModuleTokens(t *testing.T) {
	t.Setenv("GOWORK", "off")
	for _, tc := range []struct {
		name, directive, wantError string
		extension                  bool
	}{
		{"root_module", `module "example.com/invalid name"`, "invalid module path", false},
		{"extension_module", `module "example.com/invalid\u0020name"`, "invalid module path", true},
		{"require_path", `require "example.com/invalid name" v1.0.0`, "invalid require path", false},
		{"require_version", `require example.com/dep "invalid version"`, "invalid require version", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			write := func(path, content string) {
				t.Helper()
				if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			modDir := dir
			if tc.extension {
				modDir = filepath.Join(dir, ".gox", "pkg", "ext")
				if err := os.MkdirAll(modDir, 0o755); err != nil {
					t.Fatal(err)
				}
				write(filepath.Join(dir, "_mod.gox"), "map {\n    ext -> \"./.gox/pkg/ext/\"\n}\n")
				write(filepath.Join(modDir, "_mod.gox"), "pkg {\n    name -> \"ext\"\n    entry -> \"./index.gox\"\n}\n")
				write(filepath.Join(modDir, "index.gox"), "mod ext\n")
			}
			modFile := filepath.Join(modDir, "go.mod")
			src := tc.directive + "\n"
			if strings.HasPrefix(src, "require ") {
				src = "module example.com/app\n" + src
			}
			write(modFile, src)
			b, err := NewBuilder(dir)
			if err != nil {
				t.Fatal(err)
			}
			b.ForceEmbeddedSDK = true
			err = b.EnsureGoMod()
			if err == nil || !strings.Contains(err.Error(), modFile) || !strings.Contains(err.Error(), tc.wantError) {
				t.Fatalf("EnsureGoMod() = %v, want %q in %s", err, tc.wantError, modFile)
			}
			if _, err := os.Stat(filepath.Join(b.AutoDir, "go.mod")); !os.IsNotExist(err) {
				t.Fatalf("generated go.mod should be absent after validation failure, stat returned %v", err)
			}
		})
	}
}

func TestCompareGoModVersion(t *testing.T) {
	for _, tc := range []struct {
		name, lower, higher string
	}{
		{"large_numeric_prerelease", "v1.2.3-rc.9223372036854775808", "v1.2.3-rc.10000000000000000000"},
		{"hyphenated_prerelease", "v1.2.3-rc.1", "v1.2.3-rc.-1"},
		{"numeric_before_text", "v1.2.3-rc.10000000000000000000", "v1.2.3-rc.beta"},
		{"large_numeric_minor", "v1.9223372036854775808.0", "v1.10000000000000000000.0"},
		{"short_version", "v1.9.1", "v1.10"},
		{"numeric_prerelease", "v1.2.3-rc.9", "v1.2.3-rc.10"},
		{"longer_prerelease", "v1.2.3-rc", "v1.2.3-rc.1"},
		{"release_after_prerelease", "v1.2.3-rc.1", "v1.2.3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := compareGoModVersion(tc.lower, tc.higher); got >= 0 {
				t.Errorf("compareGoModVersion(%q, %q) = %d, want negative", tc.lower, tc.higher, got)
			}
			if got := compareGoModVersion(tc.higher, tc.lower); got <= 0 {
				t.Errorf("compareGoModVersion(%q, %q) = %d, want positive", tc.higher, tc.lower, got)
			}
		})
	}
	if got := compareGoModVersion("v2.0.0", "v2.0.0+incompatible"); got != 0 {
		t.Errorf("build metadata changed precedence: got %d, want 0", got)
	}
}

func TestEnsureGoModExtensionDedupeReplaceGoVerAndSum(t *testing.T) {
	dir := t.TempDir()

	rootGoMod := `module example.com/app

go 1.22

require (
	github.com/acme/shared v1.2.0
	github.com/acme/root-high "\x761.10.0"
	"\x67ithub.com/acme/path-high" v1.10.0
	github.com/acme/short-high v1.10
	github.com/acme/only-indirect v0.2.0 // indirect
)

replace example.com/rootlocal => /tmp/rootlocal
`
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(rootGoMod), 0o644); err != nil {
		t.Fatal(err)
	}
	rootSum := "github.com/acme/shared v1.1.0 h1:aaa=\ngithub.com/acme/common v1.0.0 h1:ccc=\n"
	if err := os.WriteFile(filepath.Join(dir, "go.sum"), []byte(rootSum), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "_mod.gox"), []byte("map {\n    root  -> \"./core/App.gox\"\n    ext_a -> \"./.gox/pkg/ext-a@v1.0.0/\"\n    ext_b -> \"./.gox/pkg/ext-b@v1.0.0/\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(filepath.Join(dir, "core"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "core", "App.gox"), []byte("mod app\n\nexport component App() {\n    return <div />\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	extADir := filepath.Join(dir, ".gox", "pkg", "ext-a@v1.0.0")
	extBDir := filepath.Join(dir, ".gox", "pkg", "ext-b@v1.0.0")
	for _, d := range []string{extADir, extBDir} {
		if err := os.MkdirAll(filepath.Join(d, "src"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "_mod.gox"), []byte("pkg {\n    name  -> \"ext\"\n    entry -> \"./index.gox\"\n}\nmap {\n    src -> \"./src/\"\n}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "index.gox"), []byte("mod ext\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	extAGoMod := `module "\x67ithub.com/acme/ext-dup"

go 1.24.3

require (
	github.com/acme/shared "v1.10.0" // indirect
	github.com/acme/only-indirect v0.3.0 // indirect
	github.com/govex-go/govex v0.2.0
)

replace example.com/leaked => ../relative-bad

replace (
	github.com/govex-go/govex => ../fake-govex
)
`
	if err := os.WriteFile(filepath.Join(extADir, "go.mod"), []byte(extAGoMod), 0o644); err != nil {
		t.Fatal(err)
	}
	extASum := "github.com/acme/common v1.0.0 h1:ccc=\ngithub.com/acme/shared v1.10.0 h1:bbb=\n"
	if err := os.WriteFile(filepath.Join(extADir, "go.sum"), []byte(extASum), 0o644); err != nil {
		t.Fatal(err)
	}

	extBGoMod := `module github.com/acme/ext-dup

go 1.23.1

require github.com/acme/shared v1.9.0
require github.com/acme/root-high v1.9.0
require github.com/acme/path-high v1.9.0
require github.com/acme/short-high v1.9.1
require github.com/acme/ext-b-only v0.9.0
replace example.com/leaked2 => ./nope
`
	if err := os.WriteFile(filepath.Join(extBDir, "go.mod"), []byte(extBGoMod), 0o644); err != nil {
		t.Fatal(err)
	}
	extBSum := "github.com/acme/ext-b-only v0.9.0 h1:ddd=\n"
	if err := os.WriteFile(filepath.Join(extBDir, "go.sum"), []byte(extBSum), 0o644); err != nil {
		t.Fatal(err)
	}

	b, err := NewBuilder(dir)
	if err != nil {
		t.Fatalf("NewBuilder failed: %v", err)
	}
	b.ForceEmbeddedSDK = true
	if err := b.EnsureGoMod(); err != nil {
		t.Fatalf("EnsureGoMod failed: %v", err)
	}

	goModBytes, err := os.ReadFile(filepath.Join(b.AutoDir, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	got := string(goModBytes)

	// 1. Extension Go version must be applied to .gox/_auto/go.mod and .gox/_govex/go.mod.
	if !strings.Contains(got, "\ngo 1.24.3\n") {
		t.Errorf("expected .gox/_auto/go.mod to use extension go 1.24.3, got:\n%s", got)
	}
	govexModBytes, err := os.ReadFile(filepath.Join(b.WorkDir, "_govex", "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(govexModBytes), "\ngo 1.24.3\n") {
		t.Errorf("expected .gox/_govex/go.mod to use go 1.24.3, got:\n%s", string(govexModBytes))
	}

	// 2. Extension replace directives must be stripped; root replace must remain.
	if strings.Contains(got, "example.com/leaked") || strings.Contains(got, "../fake-govex") {
		t.Errorf("expected extension replace directives to be stripped, got:\n%s", got)
	}
	if !strings.Contains(got, "replace example.com/rootlocal => /tmp/rootlocal") {
		t.Errorf("expected root replace directive to be preserved, got:\n%s", got)
	}

	// 3. Duplicate pkgModName, reserved GoVex require, and overlapping requires must be deduplicated (MVS highest version).
	t.Run("escaped_extension_module_name", func(t *testing.T) {
		if count := strings.Count(got, "/acme/ext-dup "); count != 2 {
			t.Errorf("expected one local require and replace for github.com/acme/ext-dup, got:\n%s", got)
		}
		if want := "replace github.com/acme/ext-dup => " + strconv.Quote(filepath.ToSlash(extADir)) + "\n"; !strings.Contains(got, want) {
			t.Errorf("expected the first extension to supply the canonical module path, got:\n%s", got)
		}
	})
	if count := strings.Count(got, "require github.com/govex-go/govex "); count != 1 {
		t.Errorf("expected GoVex require once, got %d in:\n%s", count, got)
	}
	if count := strings.Count(got, "github.com/acme/shared "); count != 1 {
		t.Errorf("expected github.com/acme/shared once, got %d in:\n%s", count, got)
	}
	t.Run("quoted_extension_version", func(t *testing.T) {
		if !strings.Contains(got, "github.com/acme/shared v1.10.0\n") {
			t.Errorf("expected highest direct require github.com/acme/shared v1.10.0, got:\n%s", got)
		}
	})
	t.Run("quoted_root_version_with_escape", func(t *testing.T) {
		if !strings.Contains(got, "github.com/acme/root-high v1.10.0\n") {
			t.Errorf("expected highest direct require github.com/acme/root-high v1.10.0, got:\n%s", got)
		}
	})
	t.Run("escaped_require_path", func(t *testing.T) {
		if count := strings.Count(got, "/acme/path-high "); count != 1 ||
			!strings.Contains(got, "\tgithub.com/acme/path-high v1.10.0\n") {
			t.Errorf("expected only the canonical github.com/acme/path-high requirement, got:\n%s", got)
		}
	})
	t.Run("canonical_short_version", func(t *testing.T) {
		if !strings.Contains(got, "\tgithub.com/acme/short-high v1.10.0\n") {
			t.Errorf("expected canonical v1.10.0 for github.com/acme/short-high, got:\n%s", got)
		}
	})
	if !strings.Contains(got, "github.com/acme/only-indirect v0.3.0 // indirect\n") {
		t.Errorf("expected highest indirect require github.com/acme/only-indirect v0.3.0 // indirect, got:\n%s", got)
	}
	if !strings.Contains(got, "github.com/acme/ext-b-only v0.9.0\n") {
		t.Errorf("expected github.com/acme/ext-b-only v0.9.0, got:\n%s", got)
	}

	// 4. Merged go.sum must contain root + all extension entries deduplicated.
	sumBytes, err := os.ReadFile(filepath.Join(b.AutoDir, "go.sum"))
	if err != nil {
		t.Fatalf("read .gox/_auto/go.sum failed: %v", err)
	}
	sumStr := string(sumBytes)
	for _, wantLine := range []string{
		"github.com/acme/common v1.0.0 h1:ccc=",
		"github.com/acme/ext-b-only v0.9.0 h1:ddd=",
		"github.com/acme/shared v1.1.0 h1:aaa=",
		"github.com/acme/shared v1.10.0 h1:bbb=",
	} {
		if count := strings.Count(sumStr, wantLine); count != 1 {
			t.Errorf("expected go.sum line %q once, got %d in:\n%s", wantLine, count, sumStr)
		}
	}
}

func TestCheckExtensionPackage(t *testing.T) {
	const manifest = "pkg {\n    name -> \"widgets\"\n    entry -> \"./index.gox\"\n}\nmap {\n    ui -> \"./ui/\"\n}\n"
	const entry = "mod widgets\n\nfrom \"ui\" export { Widget }\n"
	const widget = "mod ui\n\nexport component Widget() {\n    return <span>Widget</span>\n}\n"
	for _, tc := range []struct {
		name, entry, widget, wantError string
	}{
		{name: "valid re-export", entry: entry, widget: widget},
		{name: "missing package entry", widget: widget, wantError: "pkg entry file not found"},
		{name: "missing re-export", entry: "mod widgets\n\nfrom \"ui\" export { Missing }\n", widget: widget, wantError: "Missing"},
		{name: "broken internal module", entry: entry, widget: widget + "\ncomponent Broken() { return <span> }\n", wantError: "Widget.gox"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.Mkdir(filepath.Join(dir, "ui"), 0o755); err != nil {
				t.Fatal(err)
			}
			for file, data := range map[string]string{"_mod.gox": manifest, "index.gox": tc.entry, "ui/Widget.gox": tc.widget} {
				if data == "" {
					continue
				}
				if err := os.WriteFile(filepath.Join(dir, file), []byte(data), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			builder, err := NewBuilder(dir)
			if err != nil {
				t.Fatal(err)
			}
			checked, err := builder.Check()
			if tc.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantError) {
					t.Fatalf("Check() = %d, %v; want error containing %q", checked, err, tc.wantError)
				}
				return
			}
			if err != nil || checked != 2 {
				t.Fatalf("Check() = %d, %v; want 2 checked files and no error", checked, err)
			}
		})
	}
}

func TestCheckAppStillRequiresEntrypoint(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Widget.gox"), []byte("mod ui\n\nexport component Widget() { return <span>Widget</span> }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	builder, err := NewBuilder(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := builder.Check(); err == nil || !strings.Contains(err.Error(), "no entrypoint found") {
		t.Fatalf("Check() error = %v; want missing app entrypoint", err)
	}
}

func TestPreviewModeExtensionPackage(t *testing.T) {
	// 1. Non-extension project must reject --preview.
	appDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(appDir, "App.gox"), []byte("mod app\nexport component App() { return <div /> }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	bApp, err := NewBuilder(appDir)
	if err != nil {
		t.Fatal(err)
	}
	bApp.PreviewFile = "App.gox"
	if _, err := bApp.Check(); err == nil || !strings.Contains(err.Error(), "--preview is only supported in a GoVex extension project") {
		t.Fatalf("expected non-extension error, got %v", err)
	}

	// 2. Extension package with pkg { ... } can preview examples/playground.gox using its pkg name alias.
	extDir := t.TempDir()
	for _, sub := range []string{"ui", "examples"} {
		if err := os.Mkdir(filepath.Join(extDir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	files := map[string]string{
		"_mod.gox":                "pkg {\n    name -> \"widgets\"\n    entry -> \"./index.gox\"\n}\nmap {\n    ui -> \"./ui/\"\n}\n",
		"index.gox":               "mod widgets\n\nfrom \"ui\" export { Widget }\n",
		"ui/Widget.gox":           "mod ui\n\nexport component Widget() { return <span>Widget</span> }\n",
		"examples/playground.gox": "mod playground\n\nfrom \"widgets\" use { Widget }\n\nexport component App() {\n    return <main><Widget /></main>\n}\n",
	}
	for rel, content := range files {
		if err := os.WriteFile(filepath.Join(extDir, rel), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	bExt, err := NewBuilder(extDir)
	if err != nil {
		t.Fatal(err)
	}
	bExt.PreviewFile = "examples/playground.gox"
	checked, err := bExt.Check()
	if err != nil {
		t.Fatalf("Check() with --preview failed: %v", err)
	}
	if checked < 2 {
		t.Fatalf("expected at least 2 checked files, got %d", checked)
	}

	// 3. Targeting a .gox file inside a nested subproject with its own _mod.gox fails with guidance.
	for rel, content := range map[string]string{
		"examples/playground/_mod.gox":     "map {\n    ui -> \"./core/ui/\"\n}\n",
		"examples/playground/core/App.gox": "mod app\n\nexport component App() { return <div>sub</div> }\n",
	} {
		full := filepath.Join(extDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	bNested, err := NewBuilder(extDir)
	if err != nil {
		t.Fatal(err)
	}
	bNested.PreviewFile = "examples/playground/core/App.gox"
	if _, err := bNested.Check(); err == nil {
		t.Fatalf("expected nested _mod.gox error for --preview")
	} else if !strings.Contains(err.Error(), "examples/playground has its own _mod.gox") || !strings.Contains(err.Error(), "govex dev examples/playground") {
		t.Fatalf("unexpected nested _mod.gox error: %v", err)
	}
}

func TestPreviewBuildKeepsAllReexportedFiles(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"_mod.gox":         "pkg {\n name -> \"widgets\"\n entry -> \"./index.gox\"\n}\nmap {\n ui -> \"./ui/\"\n}\n",
		"index.gox":        "mod widgets\nfrom \"ui\" export { Widget, Badge }\n",
		"ui/Widget.gox":    "mod ui\nexport component Widget() { return <span>Widget</span> }\n",
		"ui/Badge.gox":     "mod ui\nexport component Badge() { return <span>Badge</span> }\n",
		"ui/Note.gox":      "mod ui\nexport component Note() { return <span>Note</span> }\n",
		"examples/App.gox": "mod playground\nfrom \"widgets\" use { Widget, Badge }\nfrom \"ui\" use { Note }\nexport component App() { return <main><Widget /><Badge /><Note /></main> }\n",
	}
	for rel, contents := range files {
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	builder, err := NewBuilder(dir)
	if err != nil {
		t.Fatal(err)
	}
	builder.PreviewFile = "examples/App.gox"
	first, err := builder.Build(os.DevNull, true)
	if err != nil {
		t.Fatalf("initial preview build: %v", err)
	}
	for _, name := range []string{"widget_gox.go", "badge_gox.go"} {
		if _, err := os.Stat(filepath.Join(builder.GenDir, "ui", name)); err != nil {
			t.Errorf("missing local output for %s: %v", name, err)
		}
		matches, err := filepath.Glob(filepath.Join(builder.GenDir, "__pkg__", "*", "ui", name))
		if err != nil || len(matches) != 1 {
			t.Errorf("expected one extension output for %s, got %v (%v)", name, matches, err)
		}
	}
	second, err := builder.Build(os.DevNull, true)
	if err != nil {
		t.Fatalf("unchanged preview rebuild: %v", err)
	}
	if second.GoxCompiled != 0 || second.GoxSkipped != first.GoxCompiled {
		t.Fatalf("unchanged preview should reuse all %d outputs, got %+v", first.GoxCompiled, second)
	}

	changed := strings.Replace(files["ui/Widget.gox"], ">Widget<", ">Updated<", 1)
	if err := os.WriteFile(filepath.Join(dir, "ui", "Widget.gox"), []byte(changed), 0o644); err != nil {
		t.Fatal(err)
	}
	third, err := builder.Build(os.DevNull, true)
	if err != nil || third.GoxCompiled != 2 || third.GoxSkipped != first.GoxCompiled-2 {
		t.Fatalf("editing one dual-role source should rebuild just its two outputs, got %+v, %v", third, err)
	}
}

func TestCollectReachableExternalFilesIncludesSiblingComponents(t *testing.T) {
	base := t.TempDir()
	extDir := filepath.Join(base, "ext-ui")
	for rel, content := range map[string]string{
		"_mod.gox":                        "pkg {\n    name -> \"vexui\"\n    entry -> \"./entry.gox\"\n}\nmap {\n    feedback -> \"./components/feedback/\"\n}\n",
		"entry.gox":                       "mod vexui\n\nfrom \"feedback\" export { Toast, Toaster, Unused }\n",
		"components/feedback/Toast.gox":   "mod feedback\n\nexport component Toast(msg string) {\n    return <div>{msg}</div>\n}\n",
		"components/feedback/Toaster.gox": "mod feedback\n\nexport component Toaster() {\n    return <section><Toast msg=\"hi\" /></section>\n}\n",
		"components/feedback/Unused.gox":  "mod feedback\n\nexport component Unused() {\n    return <span>unused</span>\n}\n",
	} {
		p := filepath.Join(extDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	appDir := filepath.Join(base, "app")
	for rel, content := range map[string]string{
		"_mod.gox": "map {\n    vexui -> local \"../ext-ui/\"\n}\n",
		"App.gox":  "mod app\n\nfrom \"vexui\" use { Toaster }\n\nexport component App() {\n    return <main><Toaster /></main>\n}\n",
	} {
		p := filepath.Join(appDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	rootMF, err := modfile.LoadWithOptions(appDir, modfile.LoadOptions{AllowLocalExt: true})
	if err != nil {
		t.Fatalf("load root modfile: %v", err)
	}
	reachable := collectReachableExternalFiles([]string{filepath.Join(appDir, "App.gox")}, rootMF)
	found := make(map[string]bool)
	for _, ef := range reachable {
		found[filepath.Base(ef.path)] = true
	}
	if !found["Toaster.gox"] || !found["Toast.gox"] {
		t.Fatalf("expected both Toaster.gox and sibling Toast.gox reachable, got: %v", found)
	}
	if found["Unused.gox"] {
		t.Fatalf("expected Unused.gox to remain tree-shaken, got: %v", found)
	}

	// End-to-end build must succeed without `undefined: NewToast`.
	b, err := NewBuilder(appDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Build(os.DevNull, true); err != nil {
		t.Fatalf("Build() failed with sibling component in extension: %v", err)
	}
}
