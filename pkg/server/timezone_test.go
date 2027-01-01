package server

import (
	"strings"
	"testing"
	"time"
)

func TestResolveBrowserLocation(t *testing.T) {
	loc, tz := resolveBrowserLocation("", "")
	if loc != time.UTC || tz != "UTC" {
		t.Fatalf("empty: got (%v, %q), want (UTC, UTC)", loc, tz)
	}

	if paris, err := time.LoadLocation("Europe/Paris"); err == nil {
		loc, tz = resolveBrowserLocation("Europe/Paris", "60")
		if loc.String() != paris.String() || tz != "Europe/Paris" {
			t.Fatalf("Europe/Paris: got (%v, %q)", loc, tz)
		}
	}

	// Malformed / path traversal / oversized tz must be rejected safely and fall back to tzo or UTC
	for _, bad := range []string{"../etc/passwd", "/Europe/Paris", "Europe/Paris/", "Bad\nZone", strings.Repeat("a", 65)} {
		loc, tz = resolveBrowserLocation(bad, "")
		if loc != time.UTC || tz != "UTC" {
			t.Fatalf("bad tz %q: got (%v, %q), want UTC", bad, loc, tz)
		}
	}

	// Unknown tz with valid tzo falls back to FixedZone
	loc, tz = resolveBrowserLocation("Mars/Olympus", "120")
	if tz != "UTC" {
		t.Fatalf("unknown tz fallback name = %q, want UTC", tz)
	}
	_, offset := time.Now().In(loc).Zone()
	if offset != 120*60 {
		t.Fatalf("FixedZone offset = %d, want %d", offset, 120*60)
	}

	// Out-of-range tzo is clamped to [-840, 840]
	locMin, _ := resolveBrowserLocation("", "-2000")
	_, offMin := time.Now().In(locMin).Zone()
	if offMin != -840*60 {
		t.Fatalf("clamped min offset = %d, want %d", offMin, -840*60)
	}
	locMax, _ := resolveBrowserLocation("", "2000")
	_, offMax := time.Now().In(locMax).Zone()
	if offMax != 840*60 {
		t.Fatalf("clamped max offset = %d, want %d", offMax, 840*60)
	}
}
