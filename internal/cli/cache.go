package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// SDKVersion is set once at CLI startup, before starting any builders or LSP workers.
var SDKVersion string

func sdkVersion(raw string) string {
	// Release binaries use VERSION (no v); go install uses a module version.
	v := "v" + strings.TrimPrefix(raw, "v")
	if _, _, ok := parseGoModVersion(v); !ok || strings.HasSuffix(v, "+dirty") {
		return ""
	}
	return v
}

// Only long-lived language servers opt in. Explicit CLI commands may downgrade.
func (b *Builder) useNewerSDK() bool {
	if b.OnNewerSDK == nil {
		return false
	}
	current := sdkVersion(SDKVersion)
	if current == "" {
		return false
	}
	stamp, err := os.ReadFile(filepath.Join(b.WorkDir, "_sdk", ".sdk-stamp"))
	if err != nil {
		return false
	}
	// Older stamps contain only a content hash. Never order hashes or dev builds.
	_, raw, _ := strings.Cut(string(stamp), "\n")
	if cached := sdkVersion(raw); cached != "" && compareGoModVersion(cached, current) > 0 {
		b.OnNewerSDK(fmt.Sprintf("Cached SDK %s is newer than govex %s; restart govex lsp to use the updated binary.", cached, current))
		return true
	}
	return false
}

func (b *Builder) replaceCache(goVer string) error {
	info, err := os.Lstat(b.WorkDir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("refusing to refresh cache: %s is not a directory or is a symlink", b.WorkDir)
	}
	// Prepare complete trees before moving any live directory. Renaming the old
	// entries also avoids following symlinks or writing through hard links.
	stage, err := os.MkdirTemp(b.WorkDir, ".refresh-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	staged := Builder{WorkDir: stage}
	if err := staged.prepareSDK("../_sdk", goVer); err != nil {
		return err
	}
	for _, name := range []string{"_sdk", "_govex", "lsp_shadow_v2"} {
		live := filepath.Join(b.WorkDir, name)
		old := filepath.Join(stage, "old-"+name)
		if err := os.Rename(live, old); err != nil && !os.IsNotExist(err) {
			return err
		}
		if name != "lsp_shadow_v2" {
			if err := os.Rename(filepath.Join(stage, name), live); err != nil {
				_ = os.Rename(old, live)
				return err
			}
		}
	}
	return nil
}
