package modfile

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/newoxanamerym/GoVex/internal/diag"
)

var reservedGoXKeys = map[string]string{
	"styles":  "govex/styles",
	"runtime": "govex/runtime",
	"server":  "govex/server",
	"gox":     "gox",
	"govex":   "govex",
}

var reservedGoStdlib = map[string]bool{
	"bufio": true, "bytes": true, "context": true, "crypto": true,
	"database": true, "embed": true, "encoding": true, "errors": true,
	"flag": true, "fmt": true, "html": true, "http": true,
	"io": true, "json": true, "log": true, "math": true,
	"mime": true, "net": true, "os": true, "path": true,
	"reflect": true, "regexp": true, "sort": true, "strconv": true,
	"strings": true, "sync": true, "syscall": true, "testing": true,
	"text": true, "time": true, "unicode": true,
}

func validateAliasKey(
	fileName, alias string,
	line, col int,
	definedLine map[string]int,
) *diag.Diagnostic {
	if prevLine, dup := definedLine[alias]; dup {
		return &diag.Diagnostic{
			File:     fileName,
			Line:     line,
			Col:      col,
			Code:     "E013",
			Severity: diag.Error,
			Message: fmt.Sprintf(
				"duplicate alias %q (already defined at line %d)",
				alias,
				prevLine,
			),
		}
	}
	if pkg, reserved := reservedGoXKeys[alias]; reserved {
		hint := fmt.Sprintf("rename it, e.g. %q", suggestNonReserved(alias))
		return &diag.Diagnostic{
			File:     fileName,
			Line:     line,
			Col:      col,
			Code:     "E010",
			Severity: diag.Error,
			Message:  fmt.Sprintf("reserved alias %q (conflicts with %s)", alias, pkg),
			Hints:    []string{hint},
		}
	}
	if reservedGoStdlib[alias] {
		return &diag.Diagnostic{
			File:     fileName,
			Line:     line,
			Col:      col,
			Code:     "E011",
			Severity: diag.Error,
			Message:  fmt.Sprintf("reserved alias %q (Go standard library package)", alias),
		}
	}
	if alias != strings.ToLower(alias) {
		return &diag.Diagnostic{
			File:     fileName,
			Line:     line,
			Col:      col,
			Code:     "E012",
			Severity: diag.Error,
			Message: fmt.Sprintf(
				"invalid alias %q: lowercase expected (%q)",
				alias,
				strings.ToLower(alias),
			),
		}
	}
	return nil
}

// ValidatePaths enforces Rule 3 (E020, E021, W022) against mf.RootDir.
func (m *ModFile) ValidatePaths() diag.List {
	var out diag.List
	if m.RootDir == "" {
		return out
	}

	absRoot, err := filepath.Abs(m.RootDir)
	if err != nil {
		return out
	}

	if m.Pkg != nil && m.Pkg.Entry != "" {
		if filepath.IsAbs(m.Pkg.Entry) || strings.HasPrefix(m.Pkg.Entry, "/") || strings.HasPrefix(m.Pkg.Entry, `\`) {
			out = append(out, diag.Diagnostic{
				File:     m.FileName,
				Line:     m.Pkg.Line,
				Col:      m.Pkg.EntryCol,
				Code:     "E021",
				Severity: diag.Error,
				Message:  fmt.Sprintf("absolute path is forbidden for pkg entry: %s", m.Pkg.Entry),
			})
		} else {
			entryAbs := filepath.Clean(filepath.Join(absRoot, filepath.FromSlash(m.Pkg.Entry)))
			rel, relErr := filepath.Rel(absRoot, entryAbs)
			if relErr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				out = append(out, diag.Diagnostic{
					File:     m.FileName,
					Line:     m.Pkg.Line,
					Col:      m.Pkg.EntryCol,
					Code:     "E021",
					Severity: diag.Error,
					Message:  fmt.Sprintf("pkg entry path escapes project root: %s", m.Pkg.Entry),
				})
			} else if info, statErr := os.Stat(entryAbs); statErr != nil || info.IsDir() {
				out = append(out, diag.Diagnostic{
					File:     m.FileName,
					Line:     m.Pkg.Line,
					Col:      m.Pkg.EntryCol,
					Code:     "E020",
					Severity: diag.Error,
					Message:  fmt.Sprintf("pkg entry file not found: %s", m.Pkg.Entry),
				})
			}
		}
	}

	seenTargets := make(map[string]string) // clean abs target -> first alias
	type validDirEntry struct {
		entry   Entry
		absPath string
	}
	var dirEntries []validDirEntry

	for _, e := range m.Entries {
		// E021: Absolute path forbidden
		if filepath.IsAbs(e.Target) {
			out = append(out, diag.Diagnostic{
				File:     m.FileName,
				Line:     e.Line,
				Col:      e.TargetCol,
				Code:     "E021",
				Severity: diag.Error,
				Message:  fmt.Sprintf("absolute path is forbidden: %s", e.Target),
			})
			continue
		}

		joined := filepath.Clean(filepath.Join(absRoot, e.Target))
		rel, relErr := filepath.Rel(absRoot, joined)
		// E021: Escapes project root (allow sibling packages sharing the same `.gox/pkg/` store).
		if relErr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			if !sameGoxPkgStore(absRoot, joined) {
				out = append(out, diag.Diagnostic{
					File:     m.FileName,
					Line:     e.Line,
					Col:      e.TargetCol,
					Code:     "E021",
					Severity: diag.Error,
					Message:  fmt.Sprintf("path escapes project root: %s", e.Target),
				})
				continue
			}
		}

		// E020: Target must exist
		info, statErr := os.Stat(joined)
		if statErr != nil {
			out = append(out, diag.Diagnostic{
				File:     m.FileName,
				Line:     e.Line,
				Col:      e.TargetCol,
				Code:     "E020",
				Severity: diag.Error,
				Message:  fmt.Sprintf("target not found: %s", e.Target),
			})
			continue
		}

		// W022: Two aliases pointing to the exact same path
		if prevAlias, dup := seenTargets[joined]; dup {
			out = append(out, diag.Diagnostic{
				File:     m.FileName,
				Line:     e.Line,
				Col:      e.TargetCol,
				Code:     "W022",
				Severity: diag.Warning,
				Message: fmt.Sprintf(
					"%q and %q point to the same path (%s)",
					e.Alias,
					prevAlias,
					e.Target,
				),
			})
		} else {
			seenTargets[joined] = e.Alias
			if info.IsDir() {
				dirEntries = append(dirEntries, validDirEntry{entry: e, absPath: joined})
			}
		}
	}

	// W023: Warn when a directory alias is an ancestor of another configured alias.
	for i := range dirEntries {
		for j := range dirEntries {
			if i == j {
				continue
			}
			parent, child := dirEntries[i], dirEntries[j]
			if isNestedSubdir(parent.absPath, child.absPath) {
				out = append(out, diag.Diagnostic{
					File:     m.FileName,
					Line:     parent.entry.Line,
					Col:      parent.entry.TargetCol,
					Code:     "W023",
					Severity: diag.Warning,
					Message: fmt.Sprintf(
						"alias %q (%s) encloses %q (%s)",
						parent.entry.Alias,
						parent.entry.Target,
						child.entry.Alias,
						child.entry.Target,
					),
					Hints: []string{
						fmt.Sprintf("point %q to a disjoint directory or avoid importing %q through %q", parent.entry.Alias, child.entry.Alias, parent.entry.Alias),
					},
				})
			}
		}
	}

	return out
}

func sameGoxPkgStore(pkgRoot, target string) bool {
	marker := "/.gox/pkg/"
	p1 := filepath.ToSlash(filepath.Clean(pkgRoot))
	p2 := filepath.ToSlash(filepath.Clean(target))
	i1 := strings.Index(p1, marker)
	i2 := strings.Index(p2, marker)
	if i1 < 0 || i2 < 0 || i1 != i2 {
		return false
	}
	return p1[:i1+len(marker)] == p2[:i2+len(marker)]
}

func isNestedSubdir(parentAbs, childAbs string) bool {
	if parentAbs == childAbs {
		return false
	}
	rel, err := filepath.Rel(parentAbs, childAbs)
	if err != nil || rel == "." || rel == ".." {
		return false
	}
	return !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func suggestNonReserved(alias string) string {
	switch alias {
	case "styles":
		return "css"
	case "runtime":
		return "rt"
	case "server":
		return "srv"
	default:
		return "app_" + alias
	}
}
