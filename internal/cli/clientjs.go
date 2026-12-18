package cli

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/newoxanamerym/GoVex/internal/vex"
	"github.com/newoxanamerym/GoVex/internal/vex/clientjs"
)

// translateClientJS translates the components to JavaScript and adds a file for each
// one that the browser can run, so the binary serves it.
func (b *Builder) translateClientJS() ([]clientjs.Package, error) {
	// Remove any zz_client_*_gox.go from previous builds before `go list` runs,
	// so stale or partially-pruned client wrappers never break incremental reloads.
	if err := removeStaleClientJSFiles(b.GenDir); err != nil {
		return nil, err
	}
	dir, env := b.ProjectDir, []string(nil)
	if !b.HasCustomMain {
		dir, env = b.WorkDir, append(os.Environ(), "GOWORK=off")
	}
	pkgs, err := clientjs.TranslateDir(dir, b.GenDir, env)
	if err != nil {
		return nil, err
	}
	// Collect child components transitively referenced by browser-runnable root components.
	compKey := func(pkgName string, c clientjs.Component) string {
		return pkgName + "." + strings.TrimPrefix(strings.TrimPrefix(c.Name, "New"), "new")
	}
	byKey := map[string]clientjs.Component{}
	for _, p := range pkgs {
		for _, c := range p.Components {
			if c.JS != "" {
				byKey[compKey(p.Name, c)] = c
			}
		}
	}
	needed := map[string]bool{}
	var mark func(c clientjs.Component)
	mark = func(c clientjs.Component) {
		for _, childKey := range c.Children {
			if !needed[childKey] {
				needed[childKey] = true
				if child, ok := byKey[childKey]; ok {
					mark(child)
				}
			}
		}
	}
	for _, p := range pkgs {
		for _, c := range p.Components {
			if c.RunsInBrowser() {
				mark(c)
			}
		}
	}

	for _, p := range pkgs {
		for i, c := range p.Components {
			key := compKey(p.Name, c)
			if !c.RunsInBrowser() && !needed[key] {
				continue
			}
			// The name ends in _gox.go so that a later build without --client-js removes the file.
			path := filepath.Join(p.Dir, fmt.Sprintf("zz_client_%d_gox.go", i))
			if err := os.WriteFile(path, []byte(clientjs.Register(p, c, vex.GeneratedHeader)), 0o644); err != nil {
				return nil, err
			}
		}
	}
	return pkgs, nil
}

func removeStaleClientJSFiles(genDir string) error {
	return filepath.WalkDir(genDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if d.IsDir() {
			return nil
		}
		name := d.Name()
		if strings.HasPrefix(name, "zz_client_") && strings.HasSuffix(name, "_gox.go") {
			if rmErr := os.Remove(path); rmErr != nil && !os.IsNotExist(rmErr) {
				return rmErr
			}
		}
		return nil
	})
}

// PrintClientJS lists which components run in the browser and why the others cannot.
func PrintClientJS(w io.Writer, pkgs []clientjs.Package) {
	total, ready, width := 0, 0, 0
	name := func(p clientjs.Package, c clientjs.Component) string {
		return p.Name + "." + c.Name[len("New"):]
	}
	for _, p := range pkgs {
		for _, c := range p.Components {
			total++
			if c.RunsInBrowser() {
				ready++
			}
			width = max(width, utf8.RuneCountInString(name(p, c)))
		}
	}
	fmt.Fprintf(w, "\n  %s\n", Bold(fmt.Sprintf("%d of %d components run in the browser", ready, total)))
	for _, p := range pkgs {
		for _, c := range p.Components {
			if c.RunsInBrowser() {
				fmt.Fprintf(w, "  %s %s\n", Green("✓"), name(p, c))
				continue
			}
			reasons := c.Reasons
			if len(reasons) == 0 {
				reasons = []string{"has a parameter that is not a bool, number or string"}
			}
			label := name(p, c) + strings.Repeat(" ", width-utf8.RuneCountInString(name(p, c)))
			more := ""
			if n := len(reasons) - 1; n > 0 {
				more = Dim(fmt.Sprintf(" (and %d more)", n))
			}
			fmt.Fprintf(w, "  %s %s  %s%s\n", Dim("·"), label, reasons[0], more)
		}
	}
}
