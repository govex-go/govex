package catalog

import (
	"encoding/json"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

// Extension describes a community package from the GoVex registry.
type Extension struct {
	Name        string   `json:"name"`
	Repo        string   `json:"repo"`
	Description string   `json:"description"`
	Author      string   `json:"author"`
	Tags        []string `json:"tags,omitempty"`
}

const registryIndexURL = "https://govex-go.github.io/registry/index.json"

var fallbackExtensions = []Extension{
	{
		Name:        "icons",
		Repo:        "https://github.com/govex-go/govex-icons",
		Description: "2,199 Lucide SVG icon components for GoVex with automatic tree-shaking",
		Author:      "newoxanamerym",
		Tags:        []string{"icons", "svg", "lucide", "ui"},
	},
}

var (
	extMu      sync.Mutex
	extCached  []Extension
	extFetched time.Time
)

// Extensions returns the registered GoVex extensions, caching the live registry index for 5 minutes.
func Extensions() []Extension {
	extMu.Lock()
	defer extMu.Unlock()
	if len(extCached) > 0 && time.Since(extFetched) < 5*time.Minute {
		return extCached
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(registryIndexURL)
	if err == nil {
		defer resp.Body.Close()
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			if body, readErr := io.ReadAll(io.LimitReader(resp.Body, 2<<20)); readErr == nil {
				var idx struct {
					Packages []Extension `json:"packages"`
				}
				if json.Unmarshal(body, &idx) == nil && len(idx.Packages) > 0 {
					extCached = idx.Packages
					extFetched = time.Now()
					return extCached
				}
			}
		}
	}
	if len(extCached) > 0 {
		return extCached
	}
	return fallbackExtensions
}

// ExtensionTags returns sorted unique tags across all registered extensions.
func ExtensionTags() []string {
	seen := make(map[string]bool)
	for _, ext := range Extensions() {
		for _, t := range ext.Tags {
			if t != "" {
				seen[t] = true
			}
		}
	}
	tags := make([]string, 0, len(seen))
	for t := range seen {
		tags = append(tags, t)
	}
	sort.Strings(tags)
	return tags
}

// FilterExtensions filters extensions by search query and optional tag.
func FilterExtensions(query, tag string) []Extension {
	q := strings.ToLower(strings.TrimSpace(query))
	t := strings.ToLower(strings.TrimSpace(tag))
	all := Extensions()
	var out []Extension
	for _, ext := range all {
		if t != "" {
			hasTag := false
			for _, et := range ext.Tags {
				if strings.EqualFold(et, t) {
					hasTag = true
					break
				}
			}
			if !hasTag {
				continue
			}
		}
		if q != "" {
			matched := strings.Contains(strings.ToLower(ext.Name), q) ||
				strings.Contains(strings.ToLower(ext.Description), q) ||
				strings.Contains(strings.ToLower(ext.Author), q)
			if !matched {
				for _, et := range ext.Tags {
					if strings.Contains(strings.ToLower(et), q) {
						matched = true
						break
					}
				}
			}
			if !matched {
				continue
			}
		}
		out = append(out, ext)
	}
	return out
}
