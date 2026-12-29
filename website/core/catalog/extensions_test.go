package catalog

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func useRegistry(t *testing.T, h http.HandlerFunc) {
	t.Helper()
	srv := httptest.NewServer(h)
	old := registryIndexURL
	registryIndexURL, extCached, extNext = srv.URL, nil, time.Time{}
	t.Cleanup(func() {
		srv.Close()
		registryIndexURL, extCached, extNext = old, nil, time.Time{}
	})
}

func TestExtensionKinds(t *testing.T) {
	useRegistry(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"packages":[
			{"name":"a","tags":["ui","components"]},
			{"name":"b","tags":["Icons"]},
			{"name":"c","tags":["misc"]}]}`))
	})
	kinds := ExtensionKinds()
	if len(kinds) != 2 || kinds[0].Name != "components" || kinds[1].Name != "icons" || kinds[1].Count != 1 {
		t.Fatalf("kinds = %+v", kinds)
	}
	if got := FilterExtensions("misc", ""); len(got) != 1 || got[0].Kind() != "" {
		t.Errorf("search by tag = %+v", got)
	}
}

func TestExtensionsAsksADownRegistryOnce(t *testing.T) {
	calls := 0
	useRegistry(t, func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.WriteHeader(http.StatusBadGateway)
	})
	for range 5 {
		if got := Extensions(); len(got) != len(fallbackExtensions) {
			t.Fatalf("fallback = %+v", got)
		}
	}
	if calls != 1 {
		t.Errorf("asked the registry %d times, want 1", calls)
	}
}
