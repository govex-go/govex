package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
)

const (
	defaultRegistryBaseURL = "https://govex-go.github.io/registry"
	fallbackRawRegistryURL = "https://raw.githubusercontent.com/govex-go/registry/main"
)

// RegistryPackage describes a package entry in the GoVex package registry.
type RegistryPackage struct {
	Name        string   `json:"name"`
	Repo        string   `json:"repo"`
	Description string   `json:"description"`
	Author      string   `json:"author"`
	Tags        []string `json:"tags,omitempty"`
}

// RegistryIndex is the top-level index.json served by the GoVex package registry.
type RegistryIndex struct {
	Version  int               `json:"version"`
	Packages []RegistryPackage `json:"packages"`
}

var shortPkgNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,31}$`)

func registryBaseURL() string {
	if u := strings.TrimSpace(os.Getenv("GOVEX_REGISTRY_URL")); u != "" {
		return strings.TrimRight(u, "/")
	}
	return defaultRegistryBaseURL
}

// isShortRegistrySpec reports whether raw looks like `<name>` or `<name>@<version>`
// rather than a URL or host/owner/repo path.
func isShortRegistrySpec(raw string) (name, version string, ok bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.ContainsAny(raw, "/:\\") {
		return "", "", false
	}
	name, version, _ = strings.Cut(raw, "@")
	if !shortPkgNameRe.MatchString(name) {
		return "", "", false
	}
	return name, version, true
}

// resolveRegistryTarget resolves a short package name (e.g. "icons" or "vexui@v0.1.0")
// against the GoVex registry, returning the repository URL (with optional @version).
func resolveRegistryTarget(raw string) (string, bool, error) {
	name, version, ok := isShortRegistrySpec(raw)
	if !ok {
		return raw, false, nil
	}

	base := registryBaseURL()
	pkg, err := fetchRegistryPackage(base + "/p/" + name + ".json")
	if err != nil && base == defaultRegistryBaseURL {
		if rawPkg, rawErr := fetchRegistryPackage(fallbackRawRegistryURL + "/packages/" + name + ".json"); rawErr == nil {
			pkg = rawPkg
			err = nil
		}
	}
	if err != nil {
		return "", true, fmt.Errorf("resolve package %q from registry: %w", name, err)
	}
	if pkg.Repo == "" {
		return "", true, fmt.Errorf("registry manifest for %q has empty repo URL", name)
	}
	target := pkg.Repo
	if version != "" {
		target += "@" + version
	}
	return target, true, nil
}

func fetchRegistryPackage(manifestURL string) (RegistryPackage, error) {
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(manifestURL)
	if err != nil {
		return RegistryPackage{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return RegistryPackage{}, fmt.Errorf("not found in registry (try full repo URL or run `govex search`)")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return RegistryPackage{}, fmt.Errorf("registry HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return RegistryPackage{}, err
	}
	var pkg RegistryPackage
	if err := json.Unmarshal(body, &pkg); err != nil {
		return RegistryPackage{}, fmt.Errorf("invalid registry manifest: %w", err)
	}
	return pkg, nil
}

// FetchRegistryIndex downloads the package index from the GoVex registry.
func FetchRegistryIndex() (RegistryIndex, error) {
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(registryBaseURL() + "/index.json")
	if err != nil {
		return RegistryIndex{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return RegistryIndex{}, fmt.Errorf("registry HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return RegistryIndex{}, err
	}
	var idx RegistryIndex
	if err := json.Unmarshal(body, &idx); err != nil {
		return RegistryIndex{}, fmt.Errorf("invalid registry index: %w", err)
	}
	return idx, nil
}

// filterRegistryPackages returns packages matching query (case-insensitive) across name, description, author, and tags.
func filterRegistryPackages(pkgs []RegistryPackage, query string) []RegistryPackage {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return pkgs
	}
	var out []RegistryPackage
	for _, p := range pkgs {
		if strings.Contains(strings.ToLower(p.Name), q) ||
			strings.Contains(strings.ToLower(p.Description), q) ||
			strings.Contains(strings.ToLower(p.Author), q) {
			out = append(out, p)
			continue
		}
		for _, tag := range p.Tags {
			if strings.Contains(strings.ToLower(tag), q) {
				out = append(out, p)
				break
			}
		}
	}
	return out
}

// RunSearch implements `govex search [query]`.
func RunSearch(args []string) error {
	query := strings.Join(args, " ")
	idx, err := FetchRegistryIndex()
	if err != nil {
		return err
	}
	matches := filterRegistryPackages(idx.Packages, query)
	if len(matches) == 0 {
		fmt.Printf("No packages found matching %q.\n", query)
		return nil
	}
	for _, p := range matches {
		fmt.Printf("  %-18s %s\n", Bold(p.Name), p.Description)
		fmt.Printf("  %-18s %s\n", "", Dim(p.Repo))
	}
	return nil
}
