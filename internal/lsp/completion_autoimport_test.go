package lsp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/govex-go/govex/internal/modfile"
)

func TestJSXAutoImportCompletion(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "ui"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "_mod.gox"), []byte("map {\n    ui -> \"./ui/\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ui", "Button.gox"), []byte("mod ui\nexport component Button() { return <button type=\"button\">ok</button> }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ui", "Badge.gox"), []byte("mod ui\nexport component Badge() { return <span>ok</span> }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mf, err := modfile.Load(dir)
	if err != nil {
		t.Fatal(err)
	}

	// 1. No existing `from "ui"` -> inserts new import line after `mod`.
	src1 := "mod pages\n\nexport component Home() {\n    return <Ba\n}\n"
	items1, ok := completeJSXTag(filepath.Join(dir, "pages", "Home.gox"), src1, strings.Split(src1, "\n"), 3, 14, mf)
	if !ok {
		t.Fatal("expected JSX tag completions")
	}
	var badge1 *completionItem
	for i := range items1 {
		if items1[i].Label == "Badge" {
			badge1 = &items1[i]
			break
		}
	}
	if badge1 == nil || len(badge1.AdditionalTextEdits) != 1 {
		t.Fatalf("expected Badge auto-import edit, got %+v", badge1)
	}
	if got := badge1.AdditionalTextEdits[0].NewText; got != "from \"ui\" use { Badge }\n" {
		t.Fatalf("unexpected insert text: %q", got)
	}

	// 2. Existing `from "ui" use { Button }` -> appends `, Badge` before `}`, and does not duplicate Button.
	src2 := "mod pages\nfrom \"ui\" use { Button }\n\nexport component Home() {\n    return <Ba\n}\n"
	items2, ok := completeJSXTag(filepath.Join(dir, "pages", "Home.gox"), src2, strings.Split(src2, "\n"), 4, 14, mf)
	if !ok {
		t.Fatal("expected JSX tag completions")
	}
	var badge2 *completionItem
	buttonCount := 0
	for i := range items2 {
		if items2[i].Label == "Button" {
			buttonCount++
		}
		if items2[i].Label == "Badge" {
			badge2 = &items2[i]
		}
	}
	if buttonCount != 1 {
		t.Fatalf("expected Button once (no duplicate), got %d", buttonCount)
	}
	if badge2 == nil || len(badge2.AdditionalTextEdits) != 1 || badge2.AdditionalTextEdits[0].NewText != ", Badge" {
		t.Fatalf("expected `, Badge` edit, got %+v", badge2)
	}

	// 3. Component in the same directory/module must NOT generate Auto-import edits.
	items3, ok := completeJSXTag(filepath.Join(dir, "ui", "Button.gox"), src1, strings.Split(src1, "\n"), 3, 14, mf)
	if !ok {
		t.Fatal("expected JSX tag completions in same module")
	}
	for _, it := range items3 {
		if it.Label == "Badge" {
			if len(it.AdditionalTextEdits) != 0 || it.Detail != "Component in current module" {
				t.Fatalf("same-module component must not auto-import: %+v", it)
			}
		}
	}
}
