package vex

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/newoxanamerym/GoVex/internal/modfile"
)

func TestScanCacheKeepsRouteAliasesSeparate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "Routes.gox")
	if err := os.WriteFile(path, []byte("mod __route__\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := Options{Scans: &ScanCache{}}
	for _, alias := range []string{"shop", "admin"} {
		mf, err := modfile.Parse(`map { ` + alias + ` -> "./Routes.gox" }`)
		if err != nil {
			t.Fatal(err)
		}
		mf.RootDir = dir
		opts.ModFile = mf
		if opts.scanGoxModules(path)[alias] == nil {
			t.Fatalf("missing route module %q", alias)
		}
	}
}

func TestScanCacheSharesConcurrentReads(t *testing.T) {
	dir := t.TempDir()
	write := func(name, src string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("_mod.gox", `pkg { entry -> "./index.gox" }
map { icons -> "./icons.gox" }`)
	write("index.gox", "mod entry\nfrom \"icons\" export *\n")
	write("icons.gox", "mod icons\nexport component Star() { return <span /> }\n")
	opts := DefaultOptions()
	opts.Scans = &ScanCache{}

	const workers = 8
	var modules [workers]*scannedGoxModule
	var surfaces [workers]*packageSurface
	var wg sync.WaitGroup
	for i := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			modules[i] = opts.scanGoxModules(dir)["icons"]
			// Each consumer loads its own copy of the same package manifest.
			mf, err := modfile.Load(dir)
			if err != nil {
				t.Error(err)
				return
			}
			surface, errs := resolvePackageSurface(mf, opts)
			if errs.HasErrors() {
				t.Errorf("resolving package: %v", errs)
				return
			}
			surfaces[i] = surface
		}()
	}
	wg.Wait()
	if modules[0] == nil || surfaces[0] == nil || surfaces[0].Components["Star"].OrigName != "Star" {
		t.Fatal("missing module or re-export")
	}
	for i := 1; i < workers; i++ {
		if modules[i] != modules[0] {
			t.Error("workers rescanned the same directory")
		}
		if surfaces[i] != surfaces[0] {
			t.Error("workers resolved the same package again")
		}
	}
}
