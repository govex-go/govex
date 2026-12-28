package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/govex-go/govex/internal/modfile"
	"github.com/govex-go/govex/internal/parser"
)

func (b *Builder) validatePreviewFile() (string, *modfile.ModFile, error) {
	if !hasModFile(b.ProjectDir) {
		return "", nil, fmt.Errorf("--preview is only supported in a GoVex extension project (missing _mod.gox with pkg { ... })")
	}
	mf, err := modfile.LoadWithOptions(b.ProjectDir, modfile.LoadOptions{AllowLocalExt: b.AllowLocalExt})
	if err != nil {
		return "", nil, err
	}
	if !mf.IsPackage() {
		return "", nil, fmt.Errorf("--preview is only supported in a GoVex extension project (missing pkg { ... } in %s)", mf.FileName)
	}
	previewPath := b.PreviewFile
	if !filepath.IsAbs(previewPath) {
		previewPath = filepath.Join(b.ProjectDir, previewPath)
	}
	previewPath = filepath.Clean(previewPath)
	if !strings.HasSuffix(previewPath, ".gox") {
		return "", nil, fmt.Errorf("--preview target must be a .gox file: %s", b.PreviewFile)
	}
	info, err := os.Stat(previewPath)
	if err != nil {
		return "", nil, fmt.Errorf("--preview file not found (%s): %w", b.PreviewFile, err)
	}
	if info.IsDir() {
		return "", nil, fmt.Errorf("--preview target is a directory, expected a .gox file: %s", b.PreviewFile)
	}
	rootAbs := filepath.Clean(b.ProjectDir)
	for dir := filepath.Dir(previewPath); dir != rootAbs && strings.HasPrefix(dir, rootAbs+string(filepath.Separator)); {
		for _, name := range []string{modfile.FileName, modfile.AltFileName} {
			if st, statErr := os.Stat(filepath.Join(dir, name)); statErr == nil && !st.IsDir() {
				relSub, relErr := filepath.Rel(rootAbs, dir)
				if relErr != nil {
					relSub = dir
				}
				relSub = filepath.ToSlash(relSub)
				return "", nil, fmt.Errorf("%s has its own %s — run `govex dev %s` directly (without --preview)", relSub, name, relSub)
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return previewPath, mf, nil
}

func (b *Builder) findRootGox() (string, error) {
	if b.PreviewFile != "" {
		previewPath, _, err := b.validatePreviewFile()
		if err != nil {
			return "", err
		}
		return previewPath, nil
	}
	if mf, err := modfile.LoadWithOptions(b.ProjectDir, modfile.LoadOptions{AllowLocalExt: b.AllowLocalExt}); err == nil {
		for _, key := range []string{"root", "app", "route"} {
			rootPath, err := mf.Resolve(key)
			if err != nil {
				continue
			}
			info, statErr := os.Stat(rootPath)
			if statErr != nil {
				return "", fmt.Errorf("%s alias target not found (%s): %w", key, rootPath, statErr)
			}
			if info.IsDir() {
				for _, name := range []string{"_app.gox", "App.gox"} {
					candidate := filepath.Join(rootPath, name)
					if _, err := os.Stat(candidate); err == nil {
						return candidate, nil
					}
				}
				return "", fmt.Errorf("%s directory %s must contain _app.gox or App.gox", key, rootPath)
			}
			return rootPath, nil
		}
	}

	candidates := []string{
		filepath.Join(b.ProjectDir, "_app.gox"),
		filepath.Join(b.ProjectDir, "core", "App.gox"),
		filepath.Join(b.ProjectDir, "src", "App.gox"),
		filepath.Join(b.ProjectDir, "App.gox"),
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c, nil
		}
	}
	return "", fmt.Errorf("no entrypoint found: create _app.gox (`mod __app__`), core/App.gox (`export component App()`), or set `root -> \"...\"` in _mod.gox")
}

func (b *Builder) loadEntrypoint() (*parser.File, error) {
	rootPath, err := b.findRootGox()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(rootPath)
	if err != nil {
		return nil, err
	}
	astFile, err := parser.Parse(string(data))
	if err != nil {
		return nil, fmt.Errorf("parse root %s: %w", rootPath, err)
	}

	if astFile.App != nil || len(astFile.Routes) > 0 {
		if astFile.Module != "__app__" {
			return nil, fmt.Errorf("app manifest %s must declare `mod __app__` (got `mod %s`)", rootPath, astFile.Module)
		}
		if len(astFile.Routes) == 0 {
			return nil, fmt.Errorf("app manifest %s must declare a `routes { ... }` block", rootPath)
		}
		return astFile, nil
	}
	if filepath.Base(rootPath) != "App.gox" {
		return nil, fmt.Errorf("root entrypoint must be named App.gox (or declare `mod __app__` with `routes { ... }`, got %s)", filepath.Base(rootPath))
	}

	var rootComp *parser.Component
	for _, c := range astFile.Components {
		if c.Name == "App" {
			rootComp = c
			break
		}
	}
	if rootComp == nil {
		return nil, fmt.Errorf("root file %s must declare `export component App()` (or `mod __app__` with `app`/`routes`)", rootPath)
	}
	if !rootComp.Exported {
		return nil, fmt.Errorf("root component App() in %s must be exported: use `export component App()`", rootPath)
	}
	if len(rootComp.Params) > 0 {
		return nil, fmt.Errorf("root component App() must take no parameters")
	}

	return astFile, nil
}

// ensureAutoMain generates `.gox/go.mod` and `.gox/main.go` mounting either `_app.gox` router or root component.
func (b *Builder) ensureAutoMain() error {
	astFile, err := b.loadEntrypoint()
	if err != nil {
		return err
	}
	if astFile.App != nil || len(astFile.Routes) > 0 {
		return b.ensureRouterAutoMain(astFile)
	}

	if err := b.EnsureGoMod(); err != nil {
		return err
	}

	appTitle := filepath.Base(b.ProjectDir)
	mainContent := fmt.Sprintf(`// Code generated by GoVex. DO NOT EDIT.
package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	rootpkg "__gox_internal__/gen/%s"
	goxrt "github.com/govex-go/govex/pkg/runtime"
	"github.com/govex-go/govex/pkg/server"
)

func main() {
	app := server.New(%q, func(ctx *goxrt.Context) goxrt.Component {
		return rootpkg.NewApp(ctx)
	})
	port := os.Getenv("PORT")
	if port == "" {
		port = %q
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	shutdownTimeout := 10 * time.Second
	if err := app.ListenAndServeContext(ctx, ":"+port, shutdownTimeout); err != nil {
		log.Fatal(err)
	}
}
`, astFile.Module, appTitle, b.defaultPortStr())

	mainPath := filepath.Join(b.AutoDir, "main.go")
	return writeIfChanged(mainPath, []byte(mainContent))
}

func (b *Builder) ensureRouterAutoMain(astFile *parser.File) error {
	if err := b.EnsureGoMod(); err != nil {
		return err
	}

	var hasStatic bool
	var absStaticDir string
	if astFile.App != nil && astFile.App.Static != "" {
		absStaticDir = filepath.Clean(filepath.Join(b.ProjectDir, filepath.FromSlash(astFile.App.Static)))
		copied, copyErr := b.syncStaticAssets(absStaticDir)
		if copyErr != nil {
			return fmt.Errorf("sync static assets from %s: %w", absStaticDir, copyErr)
		}
		hasStatic = copied
	} else {
		_ = os.RemoveAll(filepath.Join(b.AutoDir, "_static"))
	}

	defaultTitle := filepath.Base(b.ProjectDir)
	configApply := fmt.Sprintf("\ttitle := %q\n", defaultTitle)
	if astFile.App != nil {
		configApply = fmt.Sprintf(`	cfg := rootpkg.AppConfig()
	title := cfg.Title
	if title == "" {
		title = %q
	}
`, defaultTitle)
	}

	var extraImports, embedDecl, staticWire string
	if hasStatic {
		extraImports = "\t\"embed\"\n\t\"io/fs\"\n"
		embedDecl = "//go:embed all:_static\nvar embeddedStatic embed.FS\n\n"
		staticWire = fmt.Sprintf(`	if sub, err := fs.Sub(embeddedStatic, "_static"); err == nil {
		app.StaticFS = sub
	}
	app.StaticDir = %q
`, absStaticDir)
	} else if absStaticDir != "" {
		staticWire = fmt.Sprintf("\tapp.StaticDir = %q\n", absStaticDir)
	}

	cfgWire := ""
	if astFile.App != nil {
		cfgWire = `	if cfg.Lang != "" {
		app.Lang = cfg.Lang
	}
	app.TitleTemplate = cfg.TitleTemplate
	app.Transitions = cfg.Transitions
	app.HeadHTML = cfg.HeadHTML
`
	}

	mainContent := fmt.Sprintf(`// Code generated by GoVex. DO NOT EDIT.
package main

import (
%s	"context"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	rootpkg "__gox_internal__/gen/%s"
	"github.com/govex-go/govex/pkg/server"
)

%sfunc main() {
%s	app := server.NewWithRouter(title, rootpkg.BuildRouter())
%s%s	port := os.Getenv("PORT")
	if port == "" {
		port = %q
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	shutdownTimeout := 10 * time.Second
	if err := app.ListenAndServeContext(ctx, ":"+port, shutdownTimeout); err != nil {
		log.Fatal(err)
	}
}
`, extraImports, astFile.Module, embedDecl, configApply, cfgWire, staticWire, b.defaultPortStr())

	mainPath := filepath.Join(b.AutoDir, "main.go")
	return writeIfChanged(mainPath, []byte(mainContent))
}
