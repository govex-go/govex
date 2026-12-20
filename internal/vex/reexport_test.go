package vex

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/newoxanamerym/GoVex/internal/modfile"
)

func TestCompileFromExportDoesNotPanicOrEmitUnusedImport(t *testing.T) {
	dir := t.TempDir()
	compDir := filepath.Join(dir, "components")
	if err := os.MkdirAll(compDir, 0o755); err != nil {
		t.Fatal(err)
	}
	toastSrc := `mod components

export component Toast(msg string) {
	return <p>{msg}</p>
}
`
	if err := os.WriteFile(filepath.Join(compDir, "toast.gox"), []byte(toastSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	mf, err := modfile.Parse(`pkg { entry -> "./entry.gox" }
map { components -> "./components/" }`)
	if err != nil {
		t.Fatal(err)
	}
	mf.RootDir = dir

	opts := DefaultOptions()
	opts.ModFile = mf
	opts.SourceFile = filepath.Join(dir, "entry.gox")
	opts.GenModule = "__gox_internal__"

	t.Run("wildcard export does not panic", func(t *testing.T) {
		src := `mod entry

from "components" export *
`
		out, err := CompileSource(src, opts)
		if err != nil {
			t.Fatalf("CompileSource failed: %v", err)
		}
		if strings.Contains(string(out), "__gox_internal__/gen/components") {
			t.Fatalf("expected wildcard re-export not to emit a local Go import:\n%s", out)
		}
	})

	t.Run("named export does not emit unused local import", func(t *testing.T) {
		src := `mod entry

from "components" export { Toast }
`
		out, err := CompileSource(src, opts)
		if err != nil {
			t.Fatalf("CompileSource failed: %v", err)
		}
		if strings.Contains(string(out), "__gox_internal__/gen/components") {
			t.Fatalf("expected named re-export not to emit a local Go import:\n%s", out)
		}
	})

	t.Run("unknown alias still reports E001", func(t *testing.T) {
		src := `mod entry

from "missing" export *
`
		_, err := CompileSource(src, opts)
		if err == nil || !strings.Contains(err.Error(), "E001") {
			t.Fatalf("expected E001 error for unknown alias, got: %v", err)
		}
	})
}

func TestPackageEncapsulation(t *testing.T) {
	appDir := t.TempDir()
	pkgDir := filepath.Join(appDir, ".gox", "pkg", "vex-toast-12345678@v0.1.0")
	compDir := filepath.Join(pkgDir, "src", "components")
	styleDir := filepath.Join(pkgDir, "src", "styles")
	if err := os.MkdirAll(compDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(styleDir, 0o755); err != nil {
		t.Fatal(err)
	}

	toastGox := `mod vex_components

export component Toast(msg string) {
	return <p>{msg}</p>
}

export component InternalModal() {
	return <div>hidden</div>
}
`
	if err := os.WriteFile(filepath.Join(compDir, "toast.gox"), []byte(toastGox), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(styleDir, "toast.css"), []byte(".toast { color: red; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	indexGox := `mod vex_toast

from "components" export { Toast }
from "css" export "toast.css"
`
	if err := os.WriteFile(filepath.Join(pkgDir, "index.gox"), []byte(indexGox), 0o644); err != nil {
		t.Fatal(err)
	}
	pkgMod := `pkg {
	name -> "vex-toast"
	entry -> "./index.gox"
}
map {
	components -> "./src/components/"
	css -> "./src/styles/"
}
`
	if err := os.WriteFile(filepath.Join(pkgDir, "_mod.gox"), []byte(pkgMod), 0o644); err != nil {
		t.Fatal(err)
	}

	appMF, err := modfile.Parse(`map { toast -> "./.gox/pkg/vex-toast-12345678@v0.1.0/" }`)
	if err != nil {
		t.Fatal(err)
	}
	appMF.RootDir = appDir

	opts := DefaultOptions()
	opts.ModFile = appMF
	opts.GenModule = "__gox_internal__"
	opts.SourceFile = filepath.Join(appDir, "App.gox")

	t.Run("consumer can import re-exported component and CSS", func(t *testing.T) {
		appSrc := `mod app

from "toast" use { Toast }
from "toast" use "toast.css"

export component App() {
	return <Toast msg="ok" />
}
`
		out, err := CompileSource(appSrc, opts)
		if err != nil {
			t.Fatalf("CompileSource failed: %v", err)
		}
		if !strings.Contains(string(out), "__gox_internal__/gen/__pkg__/") {
			t.Fatalf("expected isolated __pkg__ import path, got:\n%s", out)
		}
	})

	t.Run("consumer cannot import non-re-exported internal component", func(t *testing.T) {
		appSrc := `mod app

from "toast" use { InternalModal }

export component App() {
	return <InternalModal />
}
`
		_, err := CompileSource(appSrc, opts)
		if err == nil || !strings.Contains(err.Error(), "E031") {
			t.Fatalf("expected E031 for hidden internal component, got: %v", err)
		}
	})

	t.Run("consumer cannot bypass entry via subpath", func(t *testing.T) {
		appSrc := `mod app

from "toast/src/components" use { InternalModal }

export component App() {
	return <InternalModal />
}
`
		_, err := CompileSource(appSrc, opts)
		if err == nil || !strings.Contains(err.Error(), "E036") {
			t.Fatalf("expected E036 for subpath bypass, got: %v", err)
		}
	})

	t.Run("re-export outside package entry fails with E035", func(t *testing.T) {
		appSrc := `mod app

from "toast" export { Toast }
`
		_, err := CompileSource(appSrc, opts)
		if err == nil || !strings.Contains(err.Error(), "E035") {
			t.Fatalf("expected E035 for re-export in non-entry file, got: %v", err)
		}
	})

	t.Run("namespace import resolves re-exported component and rejects hidden internal component", func(t *testing.T) {
		appSrc := `mod app

from "toast" use vex_toast

export component App() {
	return <vex_toast.Toast msg="hello" />
}
`
		out, err := CompileSource(appSrc, opts)
		if err != nil {
			t.Fatalf("CompileSource failed for namespace import: %v", err)
		}
		got := string(out)
		if !strings.Contains(got, "__gox_internal__/gen/__pkg__/") || !strings.Contains(got, "/vex_components\"") {
			t.Fatalf("expected __pkg__ import for vex_components, got:\n%s", got)
		}
		if !strings.Contains(got, "vex_components.NewToast") {
			t.Fatalf("expected vex_components.NewToast call, got:\n%s", got)
		}
		if strings.Contains(got, "/vex_toast\"") {
			t.Fatalf("expected unused entry module import not to be emitted, got:\n%s", got)
		}

		aliasedSrc := `mod app

from "toast" use vex_toast as t

export component App() {
	return <t.Toast msg="aliased" />
}
`
		if _, err := CompileSource(aliasedSrc, opts); err != nil {
			t.Fatalf("CompileSource failed for aliased namespace import: %v", err)
		}

		hiddenSrc := `mod app

from "toast" use vex_toast

export component App() {
	return <vex_toast.InternalModal />
}
`
		_, err = CompileSource(hiddenSrc, opts)
		if err == nil || !strings.Contains(err.Error(), "E031") {
			t.Fatalf("expected E031 for hidden component via namespace import, got: %v", err)
		}
	})
}

func TestEncapsulatedImportAliasCollisions(t *testing.T) {
	appDir := t.TempDir()
	writeFile := func(rel, content string) {
		t.Helper()
		full := filepath.Join(appDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	writeFile("pkgs/a/_mod.gox", `pkg { name -> "pkg-a"; entry -> "./index.gox" }
map { components -> "./src/" }`)
	writeFile("pkgs/a/index.gox", "mod pkg_a\nfrom \"components\" export { Button }\n")
	writeFile("pkgs/a/src/button.gox", "mod components\nexport component Button() { return <button>A</button> }\n")

	writeFile("pkgs/b/_mod.gox", `pkg { name -> "pkg-b"; entry -> "./index.gox" }
map { components -> "./src/" }`)
	writeFile("pkgs/b/index.gox", "mod pkg_b\nfrom \"components\" export { Badge }\n")
	writeFile("pkgs/b/src/badge.gox", "mod components\nexport component Badge() { return <span>B</span> }\n")

	appMF, err := modfile.Parse(`map {
	pkga -> "./pkgs/a/"
	pkgb -> "./pkgs/b/"
}`)
	if err != nil {
		t.Fatal(err)
	}
	appMF.RootDir = appDir

	opts := DefaultOptions()
	opts.ModFile = appMF
	opts.GenModule = "__gox_internal__"
	opts.SourceFile = filepath.Join(appDir, "App.gox")

	t.Run("two encapsulated packages sharing mod components get distinct Go aliases", func(t *testing.T) {
		src := `mod app

from "pkga" use { Button }
from "pkgb" use { Badge }

export component App() {
	return <div><Button /><Badge /></div>
}
`
		out, err := CompileSource(src, opts)
		if err != nil {
			t.Fatalf("CompileSource failed: %v", err)
		}
		got := string(out)
		if !strings.Contains(got, "components \"__gox_internal__/gen/__pkg__/a_") {
			t.Fatalf("expected first package import with alias components, got:\n%s", got)
		}
		if !strings.Contains(got, "components_2 \"__gox_internal__/gen/__pkg__/b_") {
			t.Fatalf("expected second package import with disambiguated alias components_2, got:\n%s", got)
		}
		if !strings.Contains(got, "components.NewButton") || !strings.Contains(got, "components_2.NewBadge") {
			t.Fatalf("expected distinct constructor qualifiers, got:\n%s", got)
		}
	})

	t.Run("encapsulated package mod colliding with Go import gets disambiguated alias", func(t *testing.T) {
		src := `mod app

import "example.com/components"
from "pkga" use { Button }

export component App() {
	return <Button />
}
`
		out, err := CompileSource(src, opts)
		if err != nil {
			t.Fatalf("CompileSource failed: %v", err)
		}
		got := string(out)
		if !strings.Contains(got, "components_2 \"__gox_internal__/gen/__pkg__/a_") {
			t.Fatalf("expected disambiguated alias components_2 when Go import uses components, got:\n%s", got)
		}
		if !strings.Contains(got, "components_2.NewButton") {
			t.Fatalf("expected components_2.NewButton call, got:\n%s", got)
		}
	})
}

func TestReexportCollisionDiagnostics(t *testing.T) {
	dir := t.TempDir()
	writeFile := func(rel, content string) {
		t.Helper()
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	writeFile("a/dup.gox", "mod alpha\nexport component Dup() { return <div>A</div> }\n")
	writeFile("b/dup.gox", "mod beta\nexport component Dup() { return <div>B</div> }\n")
	writeFile("multi/m1.gox", "mod m1\nexport component Shared() { return <div>1</div> }\n")
	writeFile("multi/m2.gox", "mod m2\nexport component Shared() { return <div>2</div> }\n")

	mf, err := modfile.Parse(`pkg { entry -> "./index.gox" }
map {
	a -> "./a/"
	b -> "./b/"
	multi -> "./multi/"
}`)
	if err != nil {
		t.Fatal(err)
	}
	mf.RootDir = dir

	opts := DefaultOptions()
	opts.ModFile = mf
	opts.GenModule = "__gox_internal__"
	opts.SourceFile = filepath.Join(dir, "index.gox")

	t.Run("wildcard re-export collision reports E035 on entry compile and surface resolve", func(t *testing.T) {
		entrySrc := "mod entry\nfrom \"a\" export *\nfrom \"b\" export *\n"
		writeFile("index.gox", entrySrc)
		if _, err := CompileSource(entrySrc, opts); err == nil || !strings.Contains(err.Error(), "E035") {
			t.Fatalf("expected E035 for colliding wildcard re-exports on entry compile, got: %v", err)
		}
		if _, errs := resolvePackageSurface(mf, opts); !errs.HasErrors() || !strings.Contains(errs.Error(), "E035") {
			t.Fatalf("expected E035 for colliding wildcard re-exports on surface resolve, got: %v", errs)
		}
	})

	t.Run("named re-export across multiple modules with same symbol reports E035 deterministically", func(t *testing.T) {
		entrySrc := "mod entry\nfrom \"multi\" export { Shared }\n"
		writeFile("index.gox", entrySrc)
		if _, err := CompileSource(entrySrc, opts); err == nil || !strings.Contains(err.Error(), "E035") {
			t.Fatalf("expected E035 for ambiguous named re-export on entry compile, got: %v", err)
		}
		_, errs1 := resolvePackageSurface(mf, opts)
		_, errs2 := resolvePackageSurface(mf, opts)
		if !errs1.HasErrors() || !strings.Contains(errs1.Error(), "E035") {
			t.Fatalf("expected E035 on surface resolve, got: %v", errs1)
		}
		if errs1.Error() != errs2.Error() {
			t.Fatalf("expected deterministic diagnostic order, got:\n1: %s\n2: %s", errs1.Error(), errs2.Error())
		}
	})
}

func TestTransitivePackageReexports(t *testing.T) {
	appDir := t.TempDir()
	writeFile := func(rel, content string) {
		t.Helper()
		full := filepath.Join(appDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	writeFile("pkgs/outer/.gox/pkg/inner/_mod.gox", `pkg {
	name -> "inner"
	entry -> "./index.gox"
}
map {
	components -> "./src/"
	css -> "./css/"
}`)
	writeFile("pkgs/outer/.gox/pkg/inner/src/toast.gox", "mod inner_comp\nexport component Toast(msg string) { return <p>{msg}</p> }\n")
	writeFile("pkgs/outer/.gox/pkg/inner/css/toast.css", ".toast { color: green; }\n")
	writeFile("pkgs/outer/.gox/pkg/inner/index.gox", "mod inner_pkg\nfrom \"components\" export { Toast }\nfrom \"css\" export \"toast.css\"\n")

	writeFile("pkgs/outer/_mod.gox", `pkg {
	name -> "outer"
	entry -> "./index.gox"
}
map { inner -> "./.gox/pkg/inner/" }`)
	outerEntry := "mod outer_pkg\nfrom \"inner\" export { Toast as OuterToast }\nfrom \"inner\" export \"toast.css\"\n"
	writeFile("pkgs/outer/index.gox", outerEntry)

	outerMF, err := modfile.Load(filepath.Join(appDir, "pkgs", "outer"))
	if err != nil {
		t.Fatal(err)
	}
	outerOpts := DefaultOptions()
	outerOpts.ModFile = outerMF
	outerOpts.GenModule = "__gox_internal__"
	outerOpts.SourceFile = filepath.Join(appDir, "pkgs", "outer", "index.gox")

	if _, err := CompileSource(outerEntry, outerOpts); err != nil {
		t.Fatalf("compiling outer package entry failed: %v", err)
	}

	appMF, err := modfile.Parse(`map { outer -> "./pkgs/outer/" }`)
	if err != nil {
		t.Fatal(err)
	}
	appMF.RootDir = appDir
	appOpts := DefaultOptions()
	appOpts.ModFile = appMF
	appOpts.GenModule = "__gox_internal__"
	appOpts.SourceFile = filepath.Join(appDir, "App.gox")
	innerPrefix := PackageGenPrefix(filepath.Join(appDir, "pkgs", "outer", ".gox", "pkg", "inner"))

	t.Run("consumer imports transitively re-exported component and CSS", func(t *testing.T) {
		appSrc := `mod app

from "outer" use { OuterToast }
from "outer" use "toast.css"

export component App() {
	return <OuterToast msg="transitive" />
}
`
		out, err := CompileSource(appSrc, appOpts)
		if err != nil {
			t.Fatalf("CompileSource failed: %v", err)
		}
		got := string(out)
		if !strings.Contains(got, "__gox_internal__/gen/"+innerPrefix+"/inner_comp") {
			t.Fatalf("expected import path under inner package prefix %q, got:\n%s", innerPrefix, got)
		}
		if !strings.Contains(got, "inner_comp.NewToast") {
			t.Fatalf("expected inner_comp.NewToast call, got:\n%s", got)
		}
	})

	t.Run("consumer namespace import resolves transitively re-exported component", func(t *testing.T) {
		appSrc := `mod app

from "outer" use outer_pkg

export component App() {
	return <outer_pkg.OuterToast msg="ns-transitive" />
}
`
		out, err := CompileSource(appSrc, appOpts)
		if err != nil {
			t.Fatalf("CompileSource failed: %v", err)
		}
		got := string(out)
		if !strings.Contains(got, "__gox_internal__/gen/"+innerPrefix+"/inner_comp") || !strings.Contains(got, "inner_comp.NewToast") {
			t.Fatalf("expected inner package import and inner_comp.NewToast call, got:\n%s", got)
		}
	})

	t.Run("transitive re-export cycle reports E032", func(t *testing.T) {
		writeFile("pkgs/cyc/_mod.gox", `pkg { name -> "cyc"; entry -> "./index.gox" }
map { self -> "./" }`)
		writeFile("pkgs/cyc/index.gox", "mod cyc\nfrom \"self\" export *\n")

		cycMF, err := modfile.Load(filepath.Join(appDir, "pkgs", "cyc"))
		if err != nil {
			t.Fatal(err)
		}
		_, errs := resolvePackageSurface(cycMF, DefaultOptions())
		if !errs.HasErrors() || !strings.Contains(errs.Error(), "E032") {
			t.Fatalf("expected E032 for package re-export cycle, got: %v", errs)
		}
	})
}
