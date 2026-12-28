package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestResolveRegistryTarget(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/p/icons.json":
			_ = json.NewEncoder(w).Encode(RegistryPackage{
				Name:        "icons",
				Repo:        "https://github.com/govex-go/govex-icons",
				Description: "Lucide icons",
				Author:      "newoxanamerym",
			})
		case "/index.json":
			_ = json.NewEncoder(w).Encode(RegistryIndex{
				Version: 1,
				Packages: []RegistryPackage{
					{Name: "icons", Repo: "https://github.com/govex-go/govex-icons", Description: "Lucide SVG icons", Tags: []string{"svg", "ui"}},
					{Name: "vexui", Repo: "https://github.com/Nehonix-Team/VexUI", Description: "UI components", Tags: []string{"ui", "daisyui"}},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	t.Setenv("GOVEX_REGISTRY_URL", srv.URL)

	// Short name resolution.
	got, usedReg, err := resolveRegistryTarget("icons")
	if err != nil || !usedReg || got != "https://github.com/govex-go/govex-icons" {
		t.Fatalf("resolveRegistryTarget(icons) = (%q, %v, %v)", got, usedReg, err)
	}

	// Short name with @version preserved.
	gotVer, usedReg, err := resolveRegistryTarget("icons@v0.1.0")
	if err != nil || !usedReg || gotVer != "https://github.com/govex-go/govex-icons@v0.1.0" {
		t.Fatalf("resolveRegistryTarget(icons@v0.1.0) = (%q, %v, %v)", gotVer, usedReg, err)
	}

	// Full URL bypasses registry.
	full := "https://github.com/acme/custom"
	gotFull, usedReg, err := resolveRegistryTarget(full)
	if err != nil || usedReg || gotFull != full {
		t.Fatalf("resolveRegistryTarget(full) = (%q, %v, %v)", gotFull, usedReg, err)
	}

	// Missing package returns error.
	if _, _, err := resolveRegistryTarget("missing"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected not found error for missing package, got: %v", err)
	}

	// Index fetch + filtering.
	idx, err := FetchRegistryIndex()
	if err != nil || len(idx.Packages) != 2 {
		t.Fatalf("FetchRegistryIndex() = (%+v, %v)", idx, err)
	}
	if matches := filterRegistryPackages(idx.Packages, "daisyui"); len(matches) != 1 || matches[0].Name != "vexui" {
		t.Fatalf("filterRegistryPackages(daisyui) = %+v", matches)
	}
}
