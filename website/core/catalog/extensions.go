package catalog

import (
	"encoding/json"
	"io"
	"net/http"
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

// registryIndexURL is a variable so that tests can serve their own index.
var registryIndexURL = "https://govex-go.github.io/registry/index.json"

const (
	extFresh = 5 * time.Minute // how long a fetched index is served as is
	extRetry = time.Minute     // how long to wait after a failed fetch
)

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
	extMu       sync.Mutex
	extCached   []Extension
	extNext     time.Time // when to ask the registry again
	extFetching bool
)

// Extensions returns the registered GoVex extensions. Only the first call waits
// for the registry. Later calls get the cached index while a new one is fetched,
// and a registry that is down is asked once a minute, not on every render.
func Extensions() []Extension {
	extMu.Lock()
	defer extMu.Unlock()
	if !extFetching && !time.Now().Before(extNext) {
		if extNext.IsZero() {
			storeExtensions(fetchExtensions())
		} else {
			extFetching = true
			go func() {
				found := fetchExtensions()
				extMu.Lock()
				defer extMu.Unlock()
				storeExtensions(found)
				extFetching = false
			}()
		}
	}
	if len(extCached) > 0 {
		return extCached
	}
	return fallbackExtensions
}

// storeExtensions keeps the last good index when found is empty. The caller
// holds extMu.
func storeExtensions(found []Extension) {
	if len(found) == 0 {
		extNext = time.Now().Add(extRetry)
		return
	}
	extCached, extNext = found, time.Now().Add(extFresh)
}

// fetchExtensions reads the registry index, or returns nil if it cannot.
func fetchExtensions() []Extension {
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(registryIndexURL)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	var idx struct {
		Packages []Extension `json:"packages"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&idx) != nil {
		return nil
	}
	return idx.Packages
}

// ExtensionKind is a group of extensions to filter by.
type ExtensionKind struct {
	Name  string
	Label string
	Count int
}

// extKinds are the groups worth a filter button. Authors choose their own tags,
// so most tags name one package only, and the search box covers those.
var extKinds = []ExtensionKind{
	{Name: "components", Label: "Components"},
	{Name: "icons", Label: "Icons"},
	{Name: "charts", Label: "Charts"},
	{Name: "forms", Label: "Forms"},
	{Name: "tools", Label: "Tools"},
}

// Kind returns the first group the extension is tagged with, or "".
func (e Extension) Kind() string {
	for _, k := range extKinds {
		for _, t := range e.Tags {
			if strings.EqualFold(t, k.Name) {
				return k.Name
			}
		}
	}
	return ""
}

// ExtensionKinds returns the groups that have at least one extension.
func ExtensionKinds() []ExtensionKind {
	var out []ExtensionKind
	for _, k := range extKinds {
		if k.Count = len(FilterExtensions("", k.Name)); k.Count > 0 {
			out = append(out, k)
		}
	}
	return out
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
