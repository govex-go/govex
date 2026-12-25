package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSDKCacheVersionGuard(t *testing.T) {
	original := SDKVersion
	t.Cleanup(func() { SDKVersion = original })
	for _, tc := range []struct {
		cached, current string
		blocked         bool
	}{
		{"0.10.0", "v0.9.0", true},
		{"v0.3.1-0.20261223150012-b868146a1f11", "v0.3.1-0.20261222150012-beefdead1234", true},
		{"v0.3.1-0.20261223150012-b868146a1f11", "0.3.1", false},
		{"0.10.0", "dev", false},
		{"0.10.0", "v0.0.0-20261223150012-b868146a1f11+dirty", false},
		{"(devel)", "0.4.0", false},
	} {
		t.Run(tc.cached+"_to_"+tc.current, func(t *testing.T) {
			b, err := NewBuilder(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			b.ForceEmbeddedSDK = true
			SDKVersion = tc.cached
			if err := b.RefreshCache(); err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(b.WorkDir, "_sdk", "pkg", "runtime", "runtime.go")
			if err := os.WriteFile(file, []byte("cached"), 0o644); err != nil {
				t.Fatal(err)
			}
			SDKVersion = tc.current
			var warning string
			b.OnNewerSDK = func(msg string) { warning = msg }
			if err := b.EnsureGoMod(); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(warning, "restart govex lsp") != tc.blocked {
				t.Fatalf("unexpected warning: %q", warning)
			}
			if got, err := os.ReadFile(file); err != nil || (string(got) == "cached") != tc.blocked {
				t.Fatalf("unexpected SDK contents after update (blocked=%t): %v", tc.blocked, err)
			}
		})
	}
}

func TestExplicitSDKDowngrade(t *testing.T) {
	original := SDKVersion
	t.Cleanup(func() { SDKVersion = original })
	b, err := NewBuilder(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b.ForceEmbeddedSDK = true
	for _, update := range []func() error{b.EnsureGoMod, b.RefreshCache} {
		SDKVersion = "0.10.0"
		if err := b.RefreshCache(); err != nil {
			t.Fatal(err)
		}
		SDKVersion = "0.9.0"
		if err := update(); err != nil {
			t.Fatal(err)
		}
		if stamp, err := os.ReadFile(filepath.Join(b.WorkDir, "_sdk", ".sdk-stamp")); err != nil || !strings.HasSuffix(string(stamp), "\nv0.9.0") {
			t.Fatalf("downgrade failed: %q (%v)", stamp, err)
		}
	}
}

func TestRefreshCacheRejectsLinkedWorkDir(t *testing.T) {
	b, err := NewBuilder(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	external := t.TempDir()
	if err := os.Symlink(external, b.WorkDir); err != nil {
		t.Skip(err)
	}
	shadow := filepath.Join(external, "lsp_shadow_v2")
	if err := os.Mkdir(shadow, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := b.RefreshCache(); err == nil {
		t.Fatal("followed .gox symlink")
	}
	if _, err := os.Stat(shadow); err != nil {
		t.Fatal(err)
	}
	if err := b.EnsureGoMod(); err != nil {
		t.Fatalf("ordinary builds should still accept a linked work directory: %v", err)
	}
}
