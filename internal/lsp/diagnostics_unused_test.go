package lsp

import (
	"strings"
	"testing"
)

func findUnused(diags []lspDiagnostic, symbol string) *lspDiagnostic {
	for i := range diags {
		if strings.Contains(diags[i].Message, symbol) && diags[i].Code == "H001" {
			return &diags[i]
		}
	}
	return nil
}

func TestUnusedImportDiagnostics(t *testing.T) {
	s := &Server{}
	t.Run("gox named import unused symbol", func(t *testing.T) {
		src := `mod app
from "ui" use { Card, Button }

export component App() {
	return <Card />
}
`
		diags := s.unusedImportDiagnostics("file:///App.gox", src)
		if d := findUnused(diags, "Button"); d == nil {
			t.Fatalf("expected unused Button, got %+v", diags)
		} else {
			if d.Severity != 4 {
				t.Errorf("severity = %d, want 4 (Hint)", d.Severity)
			}
			if len(d.Tags) != 1 || d.Tags[0] != 1 {
				t.Errorf("tags = %v, want [1]", d.Tags)
			}
			if d.Range.Start.Line != 1 {
				t.Errorf("range line = %d, want 1", d.Range.Start.Line)
			}
		}
		if d := findUnused(diags, "Card"); d != nil {
			t.Errorf("Card is used, must not be reported: %+v", d)
		}
	})

	t.Run("gox namespace unused", func(t *testing.T) {
		src := `mod app
from "ui" use ui

export component App() {
	return <div />
}
`
		diags := s.unusedImportDiagnostics("file:///App.gox", src)
		if d := findUnused(diags, "ui"); d == nil {
			t.Fatalf("expected unused ui, got %+v", diags)
		}
	})

	t.Run("go import unused", func(t *testing.T) {
		src := `mod app
import "strings"

export component App() {
	return <div />
}
`
		diags := s.unusedImportDiagnostics("file:///App.gox", src)
		if d := findUnused(diags, "strings"); d == nil {
			t.Fatalf("expected unused strings, got %+v", diags)
		}
	})

	t.Run("go import used", func(t *testing.T) {
		src := `mod app
import "strings"

export component App() {
	derived s = strings.ToUpper("hi")
	return <div>{s}</div>
}
`
		diags := s.unusedImportDiagnostics("file:///App.gox", src)
		if d := findUnused(diags, "strings"); d != nil {
			t.Errorf("strings is used, must not be reported: %+v", d)
		}
	})

	t.Run("usage inside comment or string does not count", func(t *testing.T) {
		src := `mod app
from "ui" use { Button }

// Button
export component App() {
	return <div>{"Button"}</div>
}
`
		diags := s.unusedImportDiagnostics("file:///App.gox", src)
		if d := findUnused(diags, "Button"); d == nil {
			t.Fatalf("Button is only in comments/strings; expected unused, got %+v", diags)
		}
	})

	t.Run("css and export ignored", func(t *testing.T) {
		src := `mod app
from "css" use "app.css"
from "components" export { Toast }

export component App() {
	return <div />
}
`
		diags := s.unusedImportDiagnostics("file:///App.gox", src)
		if len(diags) != 0 {
			t.Errorf("expected no diagnostics for css/export, got %+v", diags)
		}
	})

	t.Run("aliased import uses alias", func(t *testing.T) {
		src := `mod app
from "ui/forms" use Input as TextInput

export component App() {
	return <TextInput />
}
`
		diags := s.unusedImportDiagnostics("file:///App.gox", src)
		if d := findUnused(diags, "TextInput"); d != nil {
			t.Errorf("TextInput is used via alias, must not be reported: %+v", d)
		}
		if d := findUnused(diags, "Input"); d != nil {
			t.Errorf("Input is imported as alias TextInput; local name is TextInput, must not be reported as Input: %+v", d)
		}
	})
}
