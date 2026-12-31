package cli

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// Typecheck runs the Go phase after Check has validated the project and
// reported its warnings. Compile only packages, without linking an app or
// requiring an application entrypoint for an extension.
func (b *Builder) Typecheck() error {
	if _, _, _, err := b.compileGox(false); err != nil {
		return err
	}
	if err := b.EnsureGoMod(); err != nil {
		return err
	}

	// Go's ./... ignores directories beginning with "_" or ".", including
	// __app__ and .gox. Name each generated package explicitly, once.
	seen := make(map[string]bool)
	var packages []string
	for _, src := range b.sources {
		dir := filepath.Dir(src.output)
		if seen[dir] {
			continue
		}
		seen[dir] = true
		rel, err := filepath.Rel(b.BuildDir(), dir)
		if err != nil {
			return err
		}
		packages = append(packages, "./"+filepath.ToSlash(rel))
	}
	sort.Strings(packages)
	if b.HasCustomMain {
		return b.checkGoPackages(b.ProjectDir, append(packages, "./...")...)
	}

	// The automatic module and the optional user module are separate.
	// Check both so a failure in a handler cannot hide an unused sibling.
	var generated, siblings error
	if len(packages) > 0 {
		generated = b.checkGoPackages(b.AutoDir, packages...)
	}
	if _, err := os.Stat(filepath.Join(b.ProjectDir, "go.mod")); err == nil {
		siblings = b.checkGoPackages(b.ProjectDir, "./...")
	} else if !os.IsNotExist(err) {
		return err
	}
	return errors.Join(generated, siblings)
}

func (b *Builder) checkGoPackages(dir string, patterns ...string) error {
	// -export forces compilation even on a cold cache. Without it, go list
	// can succeed after reading only imports and package declarations.
	cmd := exec.Command("go", append([]string{"list", "-export"}, patterns...)...)
	cmd.Dir = dir
	if dir == b.AutoDir {
		cmd.Env = append(os.Environ(), "GOWORK=off")
	}
	var diagnostic strings.Builder
	cmd.Stderr = &diagnostic
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(b.remapGoBuildErrors(diagnostic.String(), dir))
		if msg == "" {
			return fmt.Errorf("go typecheck: %w", err)
		}
		return fmt.Errorf("go typecheck failed:\n%s", msg)
	}
	return nil
}
