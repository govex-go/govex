package cli

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/govex-go/govex/internal/modfile"
	"github.com/govex-go/govex/internal/parser"
)

const minGoVersion = "1.22"

type checkStatus int

const (
	statusOK checkStatus = iota
	statusWarn
	statusFail
)

type checkResult struct {
	status checkStatus
	label  string
}

type doctorCheck func() checkResult

func Doctor(projectDir string) int {
	abs, err := filepath.Abs(projectDir)
	if err != nil {
		abs = projectDir
	}

	prevDir, err := os.Getwd()
	if err != nil {
		fmt.Printf("  [FAIL] project dir: cannot get working directory: %v\n", err)
		return 1
	}
	if err := os.Chdir(abs); err != nil {
		fmt.Printf("  [FAIL] project dir: cannot chdir to %s: %v\n", abs, err)
		return 1
	}
	defer os.Chdir(prevDir)

	var results []checkResult
	checks := []doctorCheck{
		checkGoVersion,
		checkGovexBinary,
		checkEntrypoint,
		checkGoMod,
		checkModFile,
		checkModLock,
		checkPkgIntegrity,
	}
	for _, check := range checks {
		results = append(results, check())
	}

	hasFail := printDoctorResults(results)
	if hasFail && !hasModFile(abs) {
		if _, err := os.Stat(filepath.Join(abs, "go.mod")); err != nil {
			fmt.Println("  hint: not in a GoVex project directory; run `govex doctor --preflight` to check your environment")
		}
	}
	if hasFail {
		return 1
	}
	return 0
}

func printDoctorResults(results []checkResult) bool {
	hasFail := false
	for _, r := range results {
		tag := "[OK]"
		switch r.status {
		case statusWarn:
			tag = "[WARN]"
		case statusFail:
			tag = "[FAIL]"
			hasFail = true
		}
		fmt.Printf("  %s %s\n", tag, r.label)
	}
	return hasFail
}

func checkGoVersion() checkResult {
	cmd := exec.Command("go", "version")
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return checkResult{status: statusFail, label: "go version: FAIL - go not found on PATH (install Go and ensure it is on PATH)"}
	}
	verStr := strings.TrimSpace(out.String())
	if verStr == "" {
		return checkResult{status: statusFail, label: "go version: FAIL - empty output (check your Go installation)"}
	}
	fields := strings.Fields(verStr)
	ver := ""
	for _, f := range fields {
		if strings.HasPrefix(f, "go") && len(f) > 2 && f[2] >= '0' && f[2] <= '9' {
			ver = strings.TrimPrefix(f, "go")
			break
		}
	}
	if ver == "" {
		return checkResult{status: statusWarn, label: fmt.Sprintf("go version: WARN - cannot parse version from %q", verStr)}
	}
	var major, minor int
	if _, err := fmt.Sscanf(ver, "%d.%d", &major, &minor); err != nil {
		return checkResult{status: statusWarn, label: fmt.Sprintf("go version: WARN - cannot parse %q (%s)", ver, verStr)}
	}
	if major < 1 || (major == 1 && minor < 22) {
		return checkResult{status: statusFail, label: fmt.Sprintf("go version: FAIL - %s (minimum %s required; upgrade Go)", verStr, minGoVersion)}
	}
	return checkResult{status: statusOK, label: fmt.Sprintf("go version: %s", verStr)}
}

func checkGovexBinary() checkResult {
	cmd := exec.Command("govex", "version")
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return checkResult{status: statusWarn, label: "govex binary: WARN - govex not found on PATH (run `go install ./cmd/govex`)"}
	}
	verStr := strings.TrimSpace(out.String())
	if verStr == "" {
		return checkResult{status: statusWarn, label: "govex binary: WARN - empty version output (reinstall with `go install ./cmd/govex`)"}
	}
	return checkResult{status: statusOK, label: fmt.Sprintf("govex binary: %s", verStr)}
}

func checkEntrypoint() checkResult {
	builder, err := NewBuilder(".")
	if err != nil {
		return checkResult{status: statusFail, label: fmt.Sprintf("entrypoint: FAIL - cannot determine project dir: %v", err)}
	}
	// Let checkModFile report missing or invalid manifests independently.
	// A valid package uses its declared entry instead of an application root.
	mf, _ := modfile.Load(builder.ProjectDir)
	path := mf.EntryPath()
	if path == "" {
		path, err = builder.findRootGox()
		if err != nil {
			return checkResult{status: statusFail, label: fmt.Sprintf("entrypoint: FAIL - %v", err)}
		}
	}
	data, err := readFile(path)
	if err != nil {
		return checkResult{status: statusFail, label: fmt.Sprintf("entrypoint: FAIL - cannot read %s: %v", path, err)}
	}
	if _, err := parser.Parse(string(data)); err != nil {
		return checkResult{status: statusFail, label: fmt.Sprintf("entrypoint: FAIL - %s: %v", path, err)}
	}
	return checkResult{status: statusOK, label: fmt.Sprintf("entrypoint: %s exists and looks valid", path)}
}

func checkGoMod() checkResult {
	projectDir, err := filepath.Abs(".")
	if err != nil {
		return checkResult{status: statusFail, label: "go.mod: FAIL - cannot determine project dir"}
	}

	modPath := filepath.Join(projectDir, "go.mod")
	if data, err := readFile(modPath); err == nil {
		text := string(data)
		hasModule := false
		hasGo := false
		for _, line := range strings.Split(text, "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "module ") {
				hasModule = true
			}
			if strings.HasPrefix(trimmed, "go ") {
				hasGo = true
			}
		}
		if hasModule && hasGo {
			return checkResult{status: statusOK, label: fmt.Sprintf("go.mod: %s valid", modPath)}
		}
		return checkResult{status: statusFail, label: fmt.Sprintf("go.mod: FAIL - %s exists but appears malformed (needs `module` and `go` lines)", modPath)}
	}

	for _, name := range []string{modfile.FileName, modfile.AltFileName} {
		if info, err := os.Stat(filepath.Join(projectDir, name)); err == nil && !info.IsDir() {
			return checkResult{status: statusOK, label: name + ": exists (go.mod not required for simple projects)"}
		}
	}

	return checkResult{status: statusFail, label: fmt.Sprintf("go.mod: FAIL - no go.mod, %s or %s found in project root (run `go mod init` or add a GoX manifest)", modfile.FileName, modfile.AltFileName)}
}

func readFile(path string) ([]byte, error) {
	return os.ReadFile(path)
}

// checkModFile validates `_mod.gox` / `_mods.gox` through `modfile.Load`
// instead of trusting the file's presence on disk: parse errors and broken
// alias or entry paths surface here as failures.
func checkModFile() checkResult {
	dir, err := filepath.Abs(".")
	if err != nil {
		return checkResult{status: statusFail, label: modfile.FileName + ": FAIL - cannot determine project dir"}
	}
	if _, statErr := os.Stat(filepath.Join(dir, modfile.FileName)); statErr != nil {
		if _, altErr := os.Stat(filepath.Join(dir, modfile.AltFileName)); altErr != nil {
			return checkResult{status: statusOK, label: modfile.FileName + ": not present (no aliases declared)"}
		}
	}
	mf, err := modfile.Load(dir)
	if err != nil {
		return checkResult{status: statusFail, label: fmt.Sprintf("%s: FAIL - %v", modfile.FileName, err)}
	}
	label := fmt.Sprintf("%s: valid (%d alias(es)", mf.FileName, len(mf.Aliases))
	if mf.IsPackage() {
		label += fmt.Sprintf(", pkg %q entry %q", mf.Pkg.Name, mf.Pkg.Entry)
	}
	return checkResult{status: statusOK, label: label + ")"}
}

// checkModLock validates the `_mod.lock` JSON and reports how many packages it pins.
func checkModLock() checkResult {
	dir, err := filepath.Abs(".")
	if err != nil {
		return checkResult{status: statusFail, label: modfile.LockFileName + ": FAIL - cannot determine project dir"}
	}
	if _, statErr := os.Stat(filepath.Join(dir, modfile.LockFileName)); statErr != nil {
		if !errors.Is(statErr, os.ErrNotExist) {
			return checkResult{status: statusFail, label: fmt.Sprintf("%s: FAIL - %v", modfile.LockFileName, statErr)}
		}
		return checkResult{status: statusOK, label: modfile.LockFileName + ": not present (no packages installed)"}
	}
	lf, err := modfile.LoadLock(dir)
	if err != nil {
		return checkResult{status: statusFail, label: fmt.Sprintf("%s: FAIL - %v", modfile.LockFileName, err)}
	}
	if lf.Version != 1 {
		return checkResult{status: statusWarn, label: fmt.Sprintf("%s: unknown lock version %d (upgrade govex)", modfile.LockFileName, lf.Version)}
	}
	return checkResult{status: statusOK, label: fmt.Sprintf("%s: valid (%d package(s) locked)", modfile.LockFileName, len(lf.Packages))}
}

// checkPkgIntegrity verifies every locked package still exists under
// `.gox/pkg/` and hashes to the integrity recorded in `_mod.lock`, the same
// way `govex install` verifies a restore.
func checkPkgIntegrity() checkResult {
	dir, err := filepath.Abs(".")
	if err != nil {
		return checkResult{status: statusFail, label: ".gox/pkg: FAIL - cannot determine project dir"}
	}
	lf, err := modfile.LoadLock(dir)
	if err != nil {
		return checkResult{status: statusFail, label: ".gox/pkg: FAIL - " + err.Error()}
	}
	if len(lf.Packages) == 0 {
		return checkResult{status: statusOK, label: ".gox/pkg: no installed packages"}
	}

	aliases := make([]string, 0, len(lf.Packages))
	for alias := range lf.Packages {
		aliases = append(aliases, alias)
	}
	sort.Strings(aliases)

	var missing, mismatched, unverified []string
	for _, alias := range aliases {
		lp := lf.Packages[alias]
		abs := filepath.Join(dir, filepath.FromSlash(lp.Path))
		info, statErr := os.Stat(abs)
		if statErr != nil || !info.IsDir() {
			missing = append(missing, alias)
			continue
		}
		if lp.Integrity == "" {
			unverified = append(unverified, alias)
			continue
		}
		got, hashErr := hashDirSHA256(abs)
		if hashErr != nil {
			mismatched = append(mismatched, alias)
			continue
		}
		if got != lp.Integrity {
			mismatched = append(mismatched, alias)
		}
	}

	if len(missing) > 0 || len(mismatched) > 0 {
		return checkResult{status: statusFail, label: fmt.Sprintf(
			".gox/pkg: FAIL - %d package(s) unreadable: %s (run `govex install` to restore)",
			len(missing)+len(mismatched), summarizeAliases(missing, mismatched))}
	}
	if len(unverified) > 0 {
		return checkResult{status: statusWarn, label: fmt.Sprintf(
			".gox/pkg: WARN - %d package(s) lack an integrity hash in _mod.lock: %s (re-run `govex add` to regenerate)",
			len(unverified), strings.Join(unverified, ", "))}
	}
	return checkResult{status: statusOK, label: fmt.Sprintf(
		".gox/pkg: %d package(s) present, integrity verified (sha256)", len(lf.Packages))}
}

// summarizeAliases renders up to three problem aliases per category for a
// doctor failure line, keeping the output bounded for large lock files.
func summarizeAliases(missing, mismatched []string) string {
	var parts []string
	if len(missing) > 0 {
		parts = append(parts, "missing "+joinUpTo(missing, 3))
	}
	if len(mismatched) > 0 {
		parts = append(parts, "integrity mismatch "+joinUpTo(mismatched, 3))
	}
	return strings.Join(parts, "; ")
}

func joinUpTo(names []string, limit int) string {
	if len(names) <= limit {
		return strings.Join(names, ", ")
	}
	return strings.Join(names[:limit], ", ") + fmt.Sprintf(" (+%d more)", len(names)-limit)
}
