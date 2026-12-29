package lsp

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/govex-go/govex/internal/cli"
)

func TestDocumentFormatting(t *testing.T) {
	var out bytes.Buffer
	s := NewServer(bytes.NewReader(nil), &out)
	s.handleMessage(rpcMessage{ID: json.RawMessage("0"), Method: "initialize", Params: json.RawMessage("{}")})
	if !strings.Contains(out.String(), `"documentFormattingProvider":true`) {
		t.Fatal(out.String())
	}
	gox, dir := "mod app\n\nexport component App() {\nreturn <div />\n}\n", t.TempDir()
	ok, err := cli.FormatGoX("App.gox", gox)
	if err != nil {
		t.Fatal(err)
	}
	if ok == gox {
		t.Fatal("gox fixture already formatted")
	}
	mod := "map {\n root -> \"./A.gox\"\n}\n"
	utf := "mod app\n\nexport component App() {\nreturn <p>x😀</p>}"
	if _, err := cli.FormatGoX("U.gox", utf); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, file, buf, disk string
		fail                  bool
	}{
		{"goxEdit", "App.gox", gox, "", false},
		{"bufferBeatsDisk", "Buf.gox", gox, ok, false},
		{"diskFallback", "Disk.gox", "", gox, false},
		{"noop", "Ok.gox", ok, "", false},
		{"malformed", "Bad.gox", "mod app\nexport component App() {", "", true},
		{"mod", "_mod.gox", mod, "", false},
		{"mods", "_mods.gox", mod, "", false},
		{"utf16", "U.gox", utf, "", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(dir, tt.file)
			uri, src := pathToFileURI(path), tt.buf
			if tt.disk != "" {
				if err := os.WriteFile(path, []byte(tt.disk), 0o644); err != nil {
					t.Fatal(err)
				}
				if src == "" {
					src = tt.disk
				}
			}
			if tt.buf != "" {
				s.docs[uri] = tt.buf
			} else {
				delete(s.docs, uri)
			}
			want, ferr := cli.FormatGoX(path, src)
			if tt.fail {
				if ferr == nil {
					t.Fatal("expected format error")
				}
			} else if ferr != nil {
				t.Fatal(ferr)
			} else if tt.name != "noop" && want == src {
				t.Fatalf("formatter left source unchanged:\n%s", src)
			} else if tt.name == "noop" && want != src {
				t.Fatalf("noop source changed:\ngot:\n%s", want)
			}
			out.Reset()
			params, _ := json.Marshal(map[string]any{"textDocument": map[string]any{"uri": uri}})
			s.handleMessage(rpcMessage{ID: json.RawMessage("1"), Method: "textDocument/formatting", Params: params})
			raw := out.String()
			i := strings.Index(raw, "\r\n\r\n")
			var msg struct {
				Result []textEdit `json:"result"`
			}
			if i < 0 || json.Unmarshal([]byte(raw[i+4:]), &msg) != nil {
				t.Fatal(raw)
			}
			if tt.fail || tt.name == "noop" {
				if msg.Result == nil || len(msg.Result) != 0 {
					t.Fatalf("edits: %+v", msg.Result)
				}
				return
			}
			if len(msg.Result) != 1 || msg.Result[0].NewText != want {
				t.Fatalf("got %+v want %q", msg.Result, want)
			}
			if tt.name == "utf16" {
				last := utf[strings.LastIndex(utf, "\n")+1:]
				end := msg.Result[0].Range.End
				if end.Line != strings.Count(utf, "\n") || end.Character != utf16Len(last) {
					t.Fatalf("range end %+v", end)
				}
				if utf16Len(last) == len(last) {
					t.Fatal("utf16 fixture last line must include a non-BMP character")
				}
			}
		})
	}
}
