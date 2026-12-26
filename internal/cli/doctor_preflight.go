package cli

import (
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/govex-go/govex/internal/modfile"
	goxpkg "github.com/govex-go/govex/pkg"
)

const expectedSDKModule = "github.com/govex-go/govex"

// DoctorPreflight verifies that this machine can build a fresh GoVex project end to end.
func DoctorPreflight(projectDir string) int {
	goRes := checkGoVersion()
	buildRes := checkResult{
		statusWarn,
		"starter template build: skipped (go toolchain check failed)",
	}
	if goRes.status != statusFail {
		buildRes = checkStarterTemplateBuild()
	}
	if printDoctorResults(
		[]checkResult{
			goRes,
			checkGoEnv(),
			checkGovexBinary(),
			checkPreflightSDK(projectDir),
			buildRes,
			checkRegistryReachability(),
		},
	) {
		return 1
	}
	return 0
}

func checkGoEnv() checkResult {
	var warns, notes []string
	if v := strings.TrimSpace(os.Getenv("GO111MODULE")); v != "" && v != "on" {
		warns = append(
			warns,
			fmt.Sprintf("GO111MODULE=%q (requires module mode; unset or set on)", v),
		)
	}
	if v := strings.TrimSpace(os.Getenv("GOFLAGS")); v != "" {
		warns = append(warns, fmt.Sprintf("GOFLAGS=%q may affect govex builds", v))
	}
	if strings.TrimSpace(os.Getenv("CGO_ENABLED")) == "0" {
		notes = append(notes, "CGO_ENABLED=0 (supported; pure Go stdlib)")
	}
	if len(warns) > 0 {
		return checkResult{
			statusWarn,
			"go env: WARN - " + strings.Join(append(warns, notes...), "; "),
		}
	}
	msg := "default toolchain flags look clean"
	if len(notes) > 0 {
		msg = strings.Join(notes, "; ")
	}
	return checkResult{statusOK, "go env: " + msg}
}

func checkPreflightSDK(projectDir string) checkResult {
	for _, rel := range []string{"runtime/runtime.go", "router/radix.go", "server/server.go", "styles/styles.go"} {
		if _, err := fs.Stat(goxpkg.EmbeddedSDK, rel); err != nil {
			return checkResult{
				statusFail,
				fmt.Sprintf("embedded SDK: FAIL - missing %s (%v)", rel, err),
			}
		}
	}
	tmp, err := os.MkdirTemp("", "govex-sdk-*")
	if err != nil {
		return checkResult{statusFail, "embedded SDK: FAIL - " + err.Error()}
	}
	defer os.RemoveAll(tmp)
	b := &Builder{WorkDir: filepath.Join(tmp, ".gox")}
	if err := b.extractEmbeddedSDK(); err != nil {
		return checkResult{statusFail, "embedded SDK: FAIL - " + err.Error()}
	}
	if goMod, err := os.ReadFile(filepath.Join(b.WorkDir, "_sdk", "go.mod")); err != nil ||
		!strings.Contains(string(goMod), "module "+expectedSDKModule) {
		return checkResult{
			statusFail,
			"embedded SDK: FAIL - go.mod missing module " + expectedSDKModule,
		}
	}
	lf, err := modfile.LoadLock(projectDir)
	if err != nil {
		return checkResult{statusFail, "module resolution: FAIL - " + err.Error()}
	}
	var bad []string
	for alias, lp := range lf.Packages {
		if lp.Path == "" {
			bad = append(bad, alias+" (empty path)")
		} else if _, err := modfile.Load(filepath.Join(projectDir, filepath.FromSlash(lp.Path))); err != nil {
			bad = append(bad, fmt.Sprintf("%s (%v)", alias, err))
		}
	}
	if len(bad) > 0 {
		sort.Strings(bad)
		return checkResult{statusFail, "module resolution: FAIL - " + strings.Join(bad, "; ")}
	}
	return checkResult{
		statusOK,
		"module resolution: embedded SDK extracts module " + expectedSDKModule,
	}
}

func checkStarterTemplateBuild() checkResult {
	tmp, err := os.MkdirTemp("", "govex-preflight-*")
	if err != nil {
		return checkResult{statusFail, "starter template build: FAIL - " + err.Error()}
	}
	defer os.RemoveAll(tmp)
	_, err = InitProject(InitOptions{Dir: tmp, Template: "minimal"})
	var b *Builder
	if err == nil {
		if b, err = NewBuilder(tmp); err == nil {
			b.ForceEmbeddedSDK = true
			_, err = b.Check()
		}
	}
	if err == nil {
		bin := filepath.Join(tmp, "preflight-app")
		if runtime.GOOS == "windows" {
			bin += ".exe"
		}
		_, err = b.Build(bin, false)
	}
	if err != nil {
		return checkResult{statusFail, "starter template build: FAIL - " + err.Error()}
	}
	return checkResult{
		statusOK,
		"starter template build: minimal project init + check + build succeeded",
	}
}

func checkRegistryReachability() checkResult {
	url := registryBaseURL() + "/index.json"
	resp, err := (&http.Client{Timeout: 2 * time.Second}).Get(url)
	if err != nil {
		return checkResult{
			statusOK,
			fmt.Sprintf("registry: unreachable (%v) - optional; offline builds still work", err),
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return checkResult{
			statusOK,
			fmt.Sprintf(
				"registry: HTTP %d at %s - optional; offline builds still work",
				resp.StatusCode,
				url,
			),
		}
	}
	return checkResult{statusOK, fmt.Sprintf("registry: reachable (%s)", url)}
}
