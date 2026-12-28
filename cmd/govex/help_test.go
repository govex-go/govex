package main

import "testing"

func TestPerCommandHelpFlag(t *testing.T) {
	cmds := []string{
		"init", "dev", "check", "doctor", "build", "export",
		"add", "search", "remove", "pkg", "install", "lsp",
		"parse", "compile", "fmt", "version",
	}
	for _, cmd := range cmds {
		for _, flag := range []string{"-h", "--help"} {
			if code := run([]string{cmd, flag}); code != 0 {
				t.Errorf("run(%q, %q) = %d, want 0", cmd, flag, code)
			}
		}
		if code := run([]string{"help", cmd}); code != 0 {
			t.Errorf("run(\"help\", %q) = %d, want 0", cmd, code)
		}
	}

	if hasHelpFlag([]string{"pkg", "--", "-h"}) {
		t.Fatal("expected -- to stop help flag scanning")
	}
	if code := run([]string{"unknowncmd", "-h"}); code != 1 {
		t.Fatalf("expected exit 1 for unknown command with -h, got %d", code)
	}
}
