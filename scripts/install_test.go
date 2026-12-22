package scripts_test

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func TestInstallScriptsMetadata(t *testing.T) {
	shData, err := os.ReadFile("install.sh")
	if err != nil {
		t.Fatalf("read install.sh: %v", err)
	}
	shText := string(shData)
	if !strings.HasPrefix(shText, "#!/bin/sh\n") {
		t.Fatalf("install.sh must start with POSIX #!/bin/sh shebang and LF line endings")
	}
	if strings.Contains(shText, "\r\n") {
		t.Fatalf("install.sh must use LF line endings")
	}
	for _, want := range []string{
		"newoxanamerym/GoVex",
		"checksums.txt",
		"GOVEX_VERSION",
		"GOVEX_INSTALL_DIR",
		"govex-${os}-${arch}",
	} {
		if !strings.Contains(shText, want) {
			t.Errorf("install.sh missing expected token %q", want)
		}
	}

	psData, err := os.ReadFile("install.ps1")
	if err != nil {
		t.Fatalf("read install.ps1: %v", err)
	}
	psText := string(psData)
	if strings.Contains(psText, "\r\n") {
		t.Fatalf("install.ps1 must use LF line endings")
	}
	for _, want := range []string{
		"newoxanamerym/GoVex",
		"govex-windows-amd64.exe",
		"checksums.txt",
		"GOVEX_VERSION",
		"GOVEX_INSTALL_DIR",
		"SHA256",
	} {
		if !strings.Contains(psText, want) {
			t.Errorf("install.ps1 missing expected token %q", want)
		}
	}
}

func TestInstallShSyntaxAndBehavior(t *testing.T) {
	shPath, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh not available on PATH")
	}

	scriptPath, err := filepath.Abs("install.sh")
	if err != nil {
		t.Fatalf("abs install.sh: %v", err)
	}

	if out, err := exec.Command(shPath, "-n", scriptPath).CombinedOutput(); err != nil {
		t.Fatalf("sh -n install.sh failed: %v\n%s", err, out)
	}

	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skipf("POSIX install.sh e2e tests run on linux/darwin (current: %s)", runtime.GOOS)
	}

	asset := fmt.Sprintf("govex-%s-%s", runtime.GOOS, runtime.GOARCH)
	payload := []byte("#!/bin/sh\necho 'govex v0.3.0-test'\n")
	sum := sha256.Sum256(payload)
	checksums := fmt.Sprintf("%s  %s\n", hex.EncodeToString(sum[:]), asset)

	var (
		reqMu     sync.Mutex
		requested []string
	)
	resetRequested := func() {
		reqMu.Lock()
		requested = nil
		reqMu.Unlock()
	}
	snapshotRequested := func() []string {
		reqMu.Lock()
		defer reqMu.Unlock()
		cp := make([]string, len(requested))
		copy(cp, requested)
		return cp
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqMu.Lock()
		requested = append(requested, r.URL.Path)
		reqMu.Unlock()
		switch {
		case strings.HasSuffix(r.URL.Path, "/"+asset):
			_, _ = w.Write(payload)
		case strings.HasSuffix(r.URL.Path, "/checksums.txt"):
			_, _ = w.Write([]byte(checksums))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	t.Run("latest install and PATH hint", func(t *testing.T) {
		resetRequested()
		installDir := filepath.Join(t.TempDir(), "bin")

		cmd := exec.Command(shPath, scriptPath)
		cmd.Env = append(os.Environ(),
			"GOVEX_RELEASE_BASE_URL="+srv.URL,
			"GOVEX_INSTALL_DIR="+installDir,
			"GOVEX_VERSION=",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("install.sh failed: %v\n%s", err, out)
		}

		outStr := string(out)
		if !strings.Contains(outStr, "govex v0.3.0-test") {
			t.Fatalf("expected version confirmation in output, got:\n%s", outStr)
		}
		if !strings.Contains(outStr, `export PATH="`+installDir+`:$PATH"`) {
			t.Fatalf("expected PATH hint in output, got:\n%s", outStr)
		}
		got := snapshotRequested()
		if len(got) != 2 || got[0] != "/latest/download/"+asset || got[1] != "/latest/download/checksums.txt" {
			t.Fatalf("unexpected request paths: %v", got)
		}
		if _, err := os.Stat(filepath.Join(installDir, "govex")); err != nil {
			t.Fatalf("installed binary missing: %v", err)
		}
	})

	t.Run("pinned version without v prefix", func(t *testing.T) {
		resetRequested()
		installDir := filepath.Join(t.TempDir(), "bin")

		cmd := exec.Command(shPath, scriptPath)
		cmd.Env = append(os.Environ(),
			"GOVEX_RELEASE_BASE_URL="+srv.URL,
			"GOVEX_INSTALL_DIR="+installDir,
			"GOVEX_VERSION=0.3.0",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("install.sh failed: %v\n%s", err, out)
		}
		got := snapshotRequested()
		if len(got) != 2 || got[0] != "/download/v0.3.0/"+asset || got[1] != "/download/v0.3.0/checksums.txt" {
			t.Fatalf("unexpected request paths for pinned version: %v", got)
		}
	})

	t.Run("checksum mismatch fails cleanly", func(t *testing.T) {
		badSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case strings.HasSuffix(r.URL.Path, "/"+asset):
				_, _ = w.Write(payload)
			case strings.HasSuffix(r.URL.Path, "/checksums.txt"):
				_, _ = fmt.Fprintf(w, "%s  %s\n", strings.Repeat("0", 64), asset)
			default:
				http.NotFound(w, r)
			}
		}))
		defer badSrv.Close()

		installDir := filepath.Join(t.TempDir(), "bin")
		cmd := exec.Command(shPath, scriptPath)
		cmd.Env = append(os.Environ(),
			"GOVEX_RELEASE_BASE_URL="+badSrv.URL,
			"GOVEX_INSTALL_DIR="+installDir,
		)
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("expected checksum mismatch failure, got success:\n%s", out)
		}
		if !strings.Contains(string(out), "checksum mismatch") {
			t.Fatalf("expected checksum mismatch message, got:\n%s", out)
		}
		if _, err := os.Stat(filepath.Join(installDir, "govex")); !os.IsNotExist(err) {
			t.Fatalf("binary must not be installed when checksum fails")
		}
	})
}

func TestInstallPs1SyntaxAndBehavior(t *testing.T) {
	psExe, err := exec.LookPath("powershell")
	if err != nil {
		psExe, err = exec.LookPath("pwsh")
		if err != nil {
			t.Skip("powershell/pwsh not available on PATH")
		}
	}

	scriptPath, err := filepath.Abs("install.ps1")
	if err != nil {
		t.Fatalf("abs install.ps1: %v", err)
	}

	parseCmd := fmt.Sprintf(
		"$tokens=$null; $errors=$null; [void][System.Management.Automation.Language.Parser]::ParseFile('%s',[ref]$tokens,[ref]$errors); if ($errors.Count -gt 0) { $errors | ForEach-Object { Write-Error $_.Message }; exit 1 }",
		strings.ReplaceAll(scriptPath, "'", "''"),
	)
	if out, err := exec.Command(psExe, "-NoProfile", "-Command", parseCmd).CombinedOutput(); err != nil {
		t.Fatalf("install.ps1 syntax check failed: %v\n%s", err, out)
	}

	if runtime.GOOS != "windows" {
		t.Skipf("Windows install.ps1 e2e tests run on windows (current: %s)", runtime.GOOS)
	}

	// Build a tiny mock govex.exe so & $destPath -v executes cleanly on Windows.
	mockDir := t.TempDir()
	mockSrc := filepath.Join(mockDir, "main.go")
	if err := os.WriteFile(mockSrc, []byte("package main\nimport \"fmt\"\nfunc main() { fmt.Println(\"govex v0.3.0-test\") }\n"), 0o644); err != nil {
		t.Fatalf("write mock main.go: %v", err)
	}
	mockExe := filepath.Join(mockDir, "govex-windows-amd64.exe")
	if out, err := exec.Command("go", "build", "-o", mockExe, mockSrc).CombinedOutput(); err != nil {
		t.Fatalf("build mock govex.exe: %v\n%s", err, out)
	}
	payload, err := os.ReadFile(mockExe)
	if err != nil {
		t.Fatalf("read mock exe: %v", err)
	}
	sum := sha256.Sum256(payload)
	const asset = "govex-windows-amd64.exe"
	checksums := fmt.Sprintf("%s  %s\n", hex.EncodeToString(sum[:]), asset)

	var (
		reqMu     sync.Mutex
		requested []string
	)
	resetRequested := func() {
		reqMu.Lock()
		requested = nil
		reqMu.Unlock()
	}
	snapshotRequested := func() []string {
		reqMu.Lock()
		defer reqMu.Unlock()
		cp := make([]string, len(requested))
		copy(cp, requested)
		return cp
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqMu.Lock()
		requested = append(requested, r.URL.Path)
		reqMu.Unlock()
		switch {
		case strings.HasSuffix(r.URL.Path, "/"+asset):
			_, _ = w.Write(payload)
		case strings.HasSuffix(r.URL.Path, "/checksums.txt"):
			_, _ = w.Write([]byte(checksums))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	t.Run("latest install via iex", func(t *testing.T) {
		resetRequested()
		installDir := filepath.Join(t.TempDir(), "bin")

		iexCmd := fmt.Sprintf("Get-Content -Raw '%s' | Invoke-Expression", strings.ReplaceAll(scriptPath, "'", "''"))
		cmd := exec.Command(psExe, "-NoProfile", "-ExecutionPolicy", "Bypass", "-Command", iexCmd)
		cmd.Env = append(os.Environ(),
			"GOVEX_RELEASE_BASE_URL="+srv.URL,
			"GOVEX_INSTALL_DIR="+installDir,
			"GOVEX_VERSION=",
			"GOVEX_NO_PATH_UPDATE=1",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("install.ps1 via iex failed: %v\n%s", err, out)
		}
		if !strings.Contains(string(out), "govex v0.3.0-test") {
			t.Fatalf("expected version confirmation in output, got:\n%s", out)
		}
		got := snapshotRequested()
		if len(got) != 2 || got[0] != "/latest/download/"+asset || got[1] != "/latest/download/checksums.txt" {
			t.Fatalf("unexpected request paths: %v", got)
		}
		if _, err := os.Stat(filepath.Join(installDir, "govex.exe")); err != nil {
			t.Fatalf("installed govex.exe missing: %v", err)
		}
	})

	t.Run("pinned version without v prefix", func(t *testing.T) {
		resetRequested()
		installDir := filepath.Join(t.TempDir(), "bin")

		cmd := exec.Command(psExe, "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", scriptPath, "-Version", "0.3.0", "-InstallDir", installDir, "-ReleaseBaseUrl", srv.URL, "-NoPathUpdate")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("install.ps1 failed: %v\n%s", err, out)
		}
		got := snapshotRequested()
		if len(got) != 2 || got[0] != "/download/v0.3.0/"+asset || got[1] != "/download/v0.3.0/checksums.txt" {
			t.Fatalf("unexpected request paths for pinned version: %v", got)
		}
	})

	t.Run("checksum mismatch fails cleanly", func(t *testing.T) {
		badSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case strings.HasSuffix(r.URL.Path, "/"+asset):
				_, _ = w.Write(payload)
			case strings.HasSuffix(r.URL.Path, "/checksums.txt"):
				_, _ = fmt.Fprintf(w, "%s  %s\n", strings.Repeat("0", 64), asset)
			default:
				http.NotFound(w, r)
			}
		}))
		defer badSrv.Close()

		installDir := filepath.Join(t.TempDir(), "bin")
		cmd := exec.Command(psExe, "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", scriptPath, "-InstallDir", installDir, "-ReleaseBaseUrl", badSrv.URL, "-NoPathUpdate")
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("expected checksum mismatch failure, got success:\n%s", out)
		}
		if !strings.Contains(string(out), "Checksum mismatch") {
			t.Fatalf("expected checksum mismatch message, got:\n%s", out)
		}
		if _, err := os.Stat(filepath.Join(installDir, "govex.exe")); !os.IsNotExist(err) {
			t.Fatalf("govex.exe must not be installed when checksum fails")
		}
	})
}
