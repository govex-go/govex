package cli

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"testing"

	"github.com/newoxanamerym/GoVex/internal/modfile"
)

func copyExampleDir(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == ".gox" || d.Name() == ".git" || d.Name() == "dist") {
			return filepath.SkipDir
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		t.Fatalf("copy %s -> %s: %v", src, dst, err)
	}
}

func TestStudioMultiPageRouterEmbeddedBuild(t *testing.T) {
	repoRoot := detectGoXRepoRoot()
	studioSrc := filepath.Join(repoRoot, "examples", "studio")

	tmpDir := t.TempDir()
	copyExampleDir(t, studioSrc, tmpDir)

	mf, err := modfile.Load(tmpDir)
	if err != nil {
		t.Fatalf("modfile.Load(examples/studio): %v", err)
	}
	if len(mf.Warnings) != 0 {
		t.Fatalf("expected zero _mod.gox warnings in examples/studio, got %v", mf.Warnings)
	}

	b, err := NewBuilder(tmpDir)
	if err != nil {
		t.Fatalf("NewBuilder: %v", err)
	}
	b.ForceEmbeddedSDK = true

	outBin := filepath.Join(tmpDir, "dist", "studio")
	stats, err := b.Build(outBin, false)
	if err != nil {
		t.Fatalf("Build(examples/studio, ForceEmbeddedSDK=true) failed: %v", err)
	}
	if stats.GoxCompiled < 10 {
		t.Fatalf("expected >= 10 compiled .gox files in studio example, got %d", stats.GoxCompiled)
	}

	// Verify embedded static asset was staged into .gox/_static/favicon.svg
	if _, err := os.Stat(filepath.Join(b.AutoDir, "_static", "favicon.svg")); err != nil {
		t.Fatalf("expected staged static asset .gox/_static/favicon.svg: %v", err)
	}
	if _, err := os.Stat(outBin); err != nil {
		t.Fatalf("expected output binary at %s: %v", outBin, err)
	}
}

func TestLandingSingleAppBackwardCompatibility(t *testing.T) {
	repoRoot := detectGoXRepoRoot()
	landingSrc := filepath.Join(repoRoot, "examples", "landing")

	tmpDir := t.TempDir()
	copyExampleDir(t, landingSrc, tmpDir)

	b, err := NewBuilder(tmpDir)
	if err != nil {
		t.Fatalf("NewBuilder: %v", err)
	}
	outBin := filepath.Join(tmpDir, "dist", "landing")
	if _, err := b.Build(outBin, false); err != nil {
		t.Fatalf("Build(examples/landing) failed: %v", err)
	}
}

func TestTaskboardExampleEmbeddedBuild(t *testing.T) {
	repoRoot := detectGoXRepoRoot()
	tmpDir := t.TempDir()
	copyExampleDir(t, filepath.Join(repoRoot, "examples", "taskboard"), tmpDir)

	b, err := NewBuilder(tmpDir)
	if err != nil {
		t.Fatalf("NewBuilder: %v", err)
	}
	if _, err := b.Check(); err != nil {
		t.Fatalf("Check(examples/taskboard) failed: %v", err)
	}

	b.ForceEmbeddedSDK = true
	outBin := filepath.Join(tmpDir, "dist", "taskboard")
	if _, err := b.Build(outBin, false); err != nil {
		t.Fatalf("Build(examples/taskboard, ForceEmbeddedSDK=true) failed: %v", err)
	}
	if _, err := os.Stat(outBin); err != nil {
		t.Fatalf("expected output binary at %s: %v", outBin, err)
	}
}

func TestCollabBoardExampleEmbeddedBuild(t *testing.T) {
	repoRoot := detectGoXRepoRoot()
	collabSrc := filepath.Join(repoRoot, "examples", "collab-board")

	tmpDir := t.TempDir()
	copyExampleDir(t, collabSrc, tmpDir)

	b, err := NewBuilder(tmpDir)
	if err != nil {
		t.Fatalf("NewBuilder: %v", err)
	}
	if _, err := b.Check(); err != nil {
		t.Fatalf("Check(examples/collab-board) failed: %v", err)
	}

	b.ForceEmbeddedSDK = true
	outBin := filepath.Join(tmpDir, "dist", "collab-board")
	stats, err := b.Build(outBin, false)
	if err != nil {
		t.Fatalf("Build(examples/collab-board, ForceEmbeddedSDK=true) failed: %v", err)
	}
	if stats.GoxCompiled != 3 {
		t.Fatalf("expected 3 compiled .gox files in collab-board example, got %d", stats.GoxCompiled)
	}
	if _, err := os.Stat(filepath.Join(b.WorkDir, "_sdk", "pkg", "flow", "flow.go")); err != nil {
		t.Fatalf("expected extracted embedded SDK flow.go: %v", err)
	}
	if _, err := os.Stat(outBin); err != nil {
		t.Fatalf("expected output binary at %s: %v", outBin, err)
	}
}

func TestFlowCartExampleEmbeddedBuild(t *testing.T) {
	repoRoot := detectGoXRepoRoot()
	flowcartSrc := filepath.Join(repoRoot, "examples", "flowcart")

	tmpDir := t.TempDir()
	copyExampleDir(t, flowcartSrc, tmpDir)

	b, err := NewBuilder(tmpDir)
	if err != nil {
		t.Fatalf("NewBuilder: %v", err)
	}
	if _, err := b.Check(); err != nil {
		t.Fatalf("Check(examples/flowcart) failed: %v", err)
	}

	b.ForceEmbeddedSDK = true
	outBin := filepath.Join(tmpDir, "dist", "flowcart")
	stats, err := b.Build(outBin, false)
	if err != nil {
		t.Fatalf("Build(examples/flowcart, ForceEmbeddedSDK=true) failed: %v", err)
	}
	if stats.GoxCompiled != 5 {
		t.Fatalf("expected 5 compiled .gox files in flowcart example, got %d", stats.GoxCompiled)
	}
	if _, err := os.Stat(filepath.Join(b.AutoDir, "_static", "favicon.svg")); err != nil {
		t.Fatalf("expected staged static asset .gox/_static/favicon.svg: %v", err)
	}
	if _, err := os.Stat(filepath.Join(b.WorkDir, "_sdk", "pkg", "flow", "flow.go")); err != nil {
		t.Fatalf("expected extracted embedded SDK flow.go: %v", err)
	}
	if _, err := os.Stat(outBin); err != nil {
		t.Fatalf("expected output binary at %s: %v", outBin, err)
	}
}

func TestNotesExampleEmbeddedBuild(t *testing.T) {
	repoRoot := detectGoXRepoRoot()
	notesSrc := filepath.Join(repoRoot, "examples", "notes")

	tmpDir := t.TempDir()
	copyExampleDir(t, notesSrc, tmpDir)

	b, err := NewBuilder(tmpDir)
	if err != nil {
		t.Fatalf("NewBuilder: %v", err)
	}
	if _, err := b.Check(); err != nil {
		t.Fatalf("Check(examples/notes) failed: %v", err)
	}

	b.ForceEmbeddedSDK = true
	outBin := filepath.Join(tmpDir, "dist", "notes")
	stats, err := b.Build(outBin, false)
	if err != nil {
		t.Fatalf("Build(examples/notes, ForceEmbeddedSDK=true) failed: %v", err)
	}
	if stats.GoxCompiled != 1 {
		t.Fatalf("expected 1 compiled .gox file in notes example, got %d", stats.GoxCompiled)
	}
	if _, err := os.Stat(outBin); err != nil {
		t.Fatalf("expected output binary at %s: %v", outBin, err)
	}

	// The example is its own module, so `go test ./...` at the repository root
	// does not reach its store tests. Run them here, with -race when this test
	// binary was built with -race.
	args := []string{"test", "-count=1"}
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			if s.Key == "-race" && s.Value == "true" {
				args = append(args, "-race")
			}
		}
	}
	args = append(args, "./core/store")
	cmd := exec.Command("go", args...)
	cmd.Dir = tmpDir
	cmd.Env = append(os.Environ(), "GOWORK=off")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go %v in examples/notes failed: %v\n%s", args, err, out)
	}
}
