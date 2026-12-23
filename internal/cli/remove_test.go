package cli

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/newoxanamerym/GoVex/internal/modfile"
)

func newDirectAndTransitiveFixture(t *testing.T) string {
	t.Helper()
	dir, cardURL, badgeURL := newTransitiveFixture(t)
	for _, pkg := range []struct{ url, alias string }{{cardURL, "card"}, {badgeURL, "label"}} {
		if err := RunAdd([]string{pkg.url, "--as", pkg.alias, "--allow-insecure-http", dir}); err != nil {
			t.Fatal(err)
		}
	}

	return dir
}

func TestRunRemoveTransitiveDependencies(t *testing.T) {
	dir := newDirectAndTransitiveFixture(t)
	// The root calls it label, while the installed card calls it badge.
	if err := RunRemove([]string{"label", dir}); err != nil {
		t.Fatal(err)
	}
	mf, err := modfile.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := mf.Aliases["label"]; ok || mf.Aliases["card"] == "" {
		t.Fatalf("unexpected aliases after removing label: %v", mf.Aliases)
	}
	lf, err := modfile.LoadLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := lf.Packages["label"]; exists || len(lf.Packages) != 2 {
		t.Fatalf("expected card and its dependency under separate keys: %+v", lf.Packages)
	}
	for name, pkg := range lf.Packages {
		if name != "card" && !pkg.Transitive {
			t.Fatalf("expected %s to be transitive", name)
		}
	}
	if err := RunRemove([]string{"label", dir}); err == nil {
		t.Fatal("removed a transitive dependency directly")
	}
	if err := RunInstall([]string{"--allow-insecure-http", dir}); err != nil {
		t.Fatal(err)
	}
	if err := RunRemove([]string{"card", dir}); err != nil {
		t.Fatal(err)
	}
	lf, err = modfile.LoadLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(lf.Packages) != 0 {
		t.Fatalf("unexpected locked packages: %+v", lf.Packages)
	}
	entries, err := os.ReadDir(filepath.Join(dir, ".gox", "pkg"))
	if err != nil || len(entries) != 0 {
		t.Fatalf("expected an empty package store, got %v, %v", entries, err)
	}
}

func TestRunRemoveSharedDependency(t *testing.T) {
	dir := newAddProject(t)
	manifest := `map {
    root -> "./core/App.gox"
    card -> "./.gox/pkg/card/"
    modal -> "./.gox/pkg/modal/"
}
`
	if err := os.WriteFile(filepath.Join(dir, modfile.FileName), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	lf := &modfile.LockFile{Packages: make(map[string]modfile.LockedPackage)}
	for _, name := range []string{"card", "modal", "icon", "badge", "theme"} {
		pkg := modfile.LockedPackage{
			Source:     "example.com/ui/" + name,
			Path:       ".gox/pkg/" + name,
			Version:    "v1",
			Transitive: name != "card" && name != "modal",
		}
		lf.Packages[name] = pkg
		pkgDir := filepath.Join(dir, pkg.Path)
		if err := os.MkdirAll(pkgDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(pkgDir, modfile.FileName), []byte(`pkg { entry -> "./index.gox" }`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := modfile.SaveLock(dir, lf); err != nil {
		t.Fatal(err)
	}
	for parent, deps := range map[string][]string{
		"card":  {"icon", "badge"},
		"modal": {"badge"},
		"badge": {"theme"},
	} {
		children := &modfile.LockFile{Packages: make(map[string]modfile.LockedPackage)}
		for _, name := range deps {
			children.Packages[name] = lf.Packages[name]
		}
		if err := modfile.SaveLock(filepath.Join(dir, lf.Packages[parent].Path), children); err != nil {
			t.Fatal(err)
		}
	}

	if err := RunRemove([]string{"card", dir}); err != nil {
		t.Fatal(err)
	}
	got, err := modfile.LoadLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	for name, pkg := range lf.Packages {
		keep := name != "card" && name != "icon"
		if _, ok := got.Packages[name]; ok != keep {
			t.Errorf("locked %s = %v, want %v", name, ok, keep)
		}
		_, err := os.Stat(filepath.Join(dir, pkg.Path))
		if (keep && err != nil) || (!keep && !errors.Is(err, os.ErrNotExist)) {
			t.Errorf("stat %s: %v, want installed = %v", name, err, keep)
		}
	}
}

func TestRunRemoveSecondAlias(t *testing.T) {
	dir, _, badgeURL := newTransitiveFixture(t)
	for _, alias := range []string{"badge", "label"} {
		if err := RunAdd([]string{badgeURL, "--as", alias, "--allow-insecure-http", dir}); err != nil {
			t.Fatal(err)
		}
	}
	if err := RunRemove([]string{"badge", dir}); err != nil {
		t.Fatal(err)
	}
	lf, err := modfile.LoadLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	if pkg, ok := lf.Packages["label"]; !ok || pkg.Transitive || len(lf.Packages) != 1 {
		t.Fatalf("expected one direct package under label, got %+v", lf.Packages)
	}
	if err := RunRemove([]string{"label", dir}); err != nil {
		t.Fatal(err)
	}
}

func TestRunRemoveRejectsInvalidPackage(t *testing.T) {
	dir, cardURL, _ := newTransitiveFixture(t)
	if err := RunAdd([]string{cardURL, "--allow-insecure-http", dir}); err != nil {
		t.Fatal(err)
	}
	for _, alias := range []string{"missing", "root", "badge"} {
		if err := RunRemove([]string{alias, dir}); err == nil {
			t.Errorf("expected remove %s to fail", alias)
		}
	}
}

func TestRunRemoveUnsafePath(t *testing.T) {
	dir, cardURL, _ := newTransitiveFixture(t)
	if err := RunAdd([]string{cardURL, "--allow-insecure-http", dir}); err != nil {
		t.Fatal(err)
	}
	lf, err := modfile.LoadLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	lf.Packages["unsafe"] = modfile.LockedPackage{Path: ".gox/pkg/../../core", Transitive: true}
	if err := modfile.SaveLock(dir, lf); err != nil {
		t.Fatal(err)
	}
	before, err := hashDirSHA256(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := RunRemove([]string{"card", dir}); err == nil || !strings.Contains(err.Error(), "unsafe package path") {
		t.Fatalf("expected an unsafe package path error, got %v", err)
	}
	if after, err := hashDirSHA256(dir); err != nil || after != before {
		t.Fatalf("project changed after failed removal: %v", err)
	}
}

func TestApplyRemovalRollsBack(t *testing.T) {
	dir := newAddProject(t)
	const path = ".gox/pkg/card"
	if err := os.MkdirAll(filepath.Join(dir, path), 0o755); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(dir, modfile.FileName))
	if err != nil {
		t.Fatal(err)
	}
	// The missing lockfile triggers rollback after the manifest has been replaced.
	err = applyRemoval(dir, modfile.FileName, "map {}", &modfile.LockFile{}, []string{path})
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected a missing lockfile error, got %v", err)
	}
	after, err := os.ReadFile(filepath.Join(dir, modfile.FileName))
	if err != nil || string(after) != string(before) {
		t.Fatalf("manifest was not restored: %s, %v", after, err)
	}
	if _, err := os.Stat(filepath.Join(dir, path)); err != nil {
		t.Fatal(err)
	}
}

func TestRunRemoveMissingChildLock(t *testing.T) {
	dir := newDirectAndTransitiveFixture(t)
	lf, err := modfile.LoadLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	card := filepath.Join(dir, lf.Packages["card"].Path)
	if err := os.Remove(filepath.Join(card, modfile.LockFileName)); err != nil {
		t.Fatal(err)
	}
	if err := RunRemove([]string{"label", dir}); err != nil {
		t.Fatal(err)
	}
	if _, err := modfile.Load(card); err != nil {
		t.Fatalf("card's sibling alias must still resolve: %v", err)
	}
	got, err := modfile.LoadLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, pkg, ok := findLockedByPath(got, lf.Packages["label"].Path); !ok || !pkg.Transitive {
		t.Fatalf("missing badge dependency: %+v", got.Packages)
	}
}

func TestRunRemoveReusedAlias(t *testing.T) {
	dir := newDirectAndTransitiveFixture(t)
	if err := RunRemove([]string{"label", dir}); err != nil {
		t.Fatal(err)
	}
	// The second server gives this package a different source.
	_, _, otherURL := newTransitiveFixture(t)
	if err := RunAdd([]string{otherURL, "--as", "label", "--allow-insecure-http", dir}); err != nil {
		t.Fatal(err)
	}
	if err := RunRemove([]string{"label", dir}); err != nil {
		t.Fatal(err)
	}
	lf, err := modfile.LoadLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(lf.Packages) != 2 || lf.Packages["card"].Path == "" {
		t.Fatalf("expected card and the original badge, got %+v", lf.Packages)
	}
}

func TestRunRemoveConflictingDependency(t *testing.T) {
	dir := newDirectAndTransitiveFixture(t)
	lf, err := modfile.LoadLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	card := filepath.Join(dir, lf.Packages["card"].Path)
	children := &modfile.LockFile{Packages: map[string]modfile.LockedPackage{
		"badge": {Source: "example.com/other/badge", Version: "v2"},
	}}
	if err := modfile.SaveLock(card, children); err != nil {
		t.Fatal(err)
	}
	before, err := hashDirSHA256(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := RunRemove([]string{"label", dir}); err == nil || !strings.Contains(err.Error(), "disagrees") {
		t.Fatalf("expected a conflicting dependency error, got %v", err)
	}
	if after, err := hashDirSHA256(dir); err != nil || after != before {
		t.Fatalf("project changed after failed removal: %v", err)
	}
}

func TestRunRemoveUnversionedDependency(t *testing.T) {
	dir := newDirectAndTransitiveFixture(t)
	lf, err := modfile.LoadLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	card := filepath.Join(dir, lf.Packages["card"].Path)
	children, err := modfile.LoadLock(card)
	if err != nil {
		t.Fatal(err)
	}
	badge := children.Packages["badge"]
	badge.Version = ""
	children.Packages["badge"] = badge
	if err := modfile.SaveLock(card, children); err != nil {
		t.Fatal(err)
	}
	if err := RunRemove([]string{"label", dir}); err != nil {
		t.Fatal(err)
	}
	if _, err := modfile.Load(card); err != nil {
		t.Fatal(err)
	}
}

func TestRunRemovePreservesPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows only supports the writable bit")
	}
	dir := newDirectAndTransitiveFixture(t)
	files := map[string]os.FileMode{modfile.FileName: 0o600, modfile.LockFileName: 0o640}
	for name, mode := range files {
		if err := os.Chmod(filepath.Join(dir, name), mode); err != nil {
			t.Fatal(err)
		}
	}
	if err := RunRemove([]string{"card", dir}); err != nil {
		t.Fatal(err)
	}
	for name, mode := range files {
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != mode {
			t.Errorf("%s mode = %o, want %o", name, got, mode)
		}
	}
}

func TestRunRemoveConcurrentAdd(t *testing.T) {
	dir, _, badgeURL := newTransitiveFixture(t)
	if err := RunAdd([]string{badgeURL, "--allow-insecure-http", dir}); err != nil {
		t.Fatal(err)
	}
	archive := buildTestTarGz(t, map[string]string{
		"other/_mod.gox":  `pkg { name -> "other" entry -> "./index.gox" }`,
		"other/index.gox": "mod other\n",
	})
	// Run both commands while add is fetching the archive, after it read the lock.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := RunRemove([]string{"badge", dir}); err == nil || !strings.Contains(err.Error(), "another package command") {
			t.Errorf("expected remove to report a busy project, got %v", err)
		}
		if err := RunInstall([]string{dir}); err == nil || !strings.Contains(err.Error(), "another package command") {
			t.Errorf("expected install to report a busy project, got %v", err)
		}
		_, _ = w.Write(archive)
	}))
	defer srv.Close()
	if err := RunAdd([]string{srv.URL + "/other.tar.gz", "--allow-insecure-http", dir}); err != nil {
		t.Fatal(err)
	}
	if err := RunRemove([]string{"badge", dir}); err != nil {
		t.Fatalf("remove after add: %v", err)
	}
}
