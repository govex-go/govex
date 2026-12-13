package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// goModVersion returns the "go" directive of the repository's go.mod as
// [major, minor].
func goModVersion(t *testing.T, root string) [2]int {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^go (\d+)\.(\d+)`).FindStringSubmatch(string(data))
	if m == nil {
		t.Fatal("go.mod has no go directive")
	}
	return [2]int{atoiOrFail(t, m[1]), atoiOrFail(t, m[2])}
}

func atoiOrFail(t *testing.T, s string) int {
	t.Helper()
	n, err := strconv.Atoi(s)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// checkGoImage fails when image (for example "golang:1.24-alpine") does not
// carry a Go version at least as new as go.mod.
func checkGoImage(t *testing.T, what, image string, want [2]int) {
	t.Helper()
	m := regexp.MustCompile(`:(\d+)\.(\d+)`).FindStringSubmatch(image)
	if m == nil {
		t.Errorf("%s image %q has no Go version tag", what, image)
		return
	}
	got := [2]int{atoiOrFail(t, m[1]), atoiOrFail(t, m[2])}
	if got[0] < want[0] || (got[0] == want[0] && got[1] < want[1]) {
		t.Errorf("%s image %q is older than go.mod (go %d.%d)", what, image, want[0], want[1])
	}
}

func TestDevcontainerConfig(t *testing.T) {
	root := detectGoXRepoRoot()
	data, err := os.ReadFile(filepath.Join(root, ".devcontainer", "devcontainer.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Image             string `json:"image"`
		PostCreateCommand string `json:"postCreateCommand"`
		ForwardPorts      []int  `json:"forwardPorts"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("devcontainer.json is not valid JSON: %v", err)
	}
	checkGoImage(t, "devcontainer", cfg.Image, goModVersion(t, root))
	if !strings.Contains(cfg.PostCreateCommand, "go install ./cmd/govex") {
		t.Errorf("postCreateCommand %q does not install govex", cfg.PostCreateCommand)
	}
	// 3000 is the default port of `govex dev` and of built apps; 6550 is the
	// port website/README.md uses for `govex dev website`.
	for _, port := range []int{3000, 6550} {
		found := false
		for _, p := range cfg.ForwardPorts {
			found = found || p == port
		}
		if !found {
			t.Errorf("devcontainer does not forward port %d (forwardPorts = %v)", port, cfg.ForwardPorts)
		}
	}
}

func TestWebsiteDockerfile(t *testing.T) {
	root := detectGoXRepoRoot()
	data, err := os.ReadFile(filepath.Join(root, "website", "Dockerfile"))
	if err != nil {
		t.Fatal(err)
	}
	dockerfile := string(data)
	m := regexp.MustCompile(`(?m)^FROM (\S+) AS builder`).FindStringSubmatch(dockerfile)
	if m == nil {
		t.Fatal("website/Dockerfile has no builder stage")
	}
	checkGoImage(t, "Dockerfile builder", m[1], goModVersion(t, root))
	for _, want := range []string{"go build -o /usr/local/bin/govex ./cmd/govex", "govex build website"} {
		if !strings.Contains(dockerfile, want) {
			t.Errorf("website/Dockerfile does not run %q", want)
		}
	}

	render, err := os.ReadFile(filepath.Join(root, "render.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(render), "dockerfilePath: ./website/Dockerfile") {
		t.Error("render.yaml does not point at website/Dockerfile")
	}
}
