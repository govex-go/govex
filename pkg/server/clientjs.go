package server

import (
	"bytes"
	"embed"
	"path/filepath"
	"sort"
)

// clientJSFS embeds the modular JavaScript sources in pkg/server/client/*.js.
// They are concatenated in lexical filename order inside a single IIFE at init
// time so there is no separate build/bundler step or generated client.js file
// to keep in sync.
//
//go:embed client/*.js
var clientJSFS embed.FS

const (
	clientJSHeader = "// GoX Micro-Runtime (~3 KB) — WebSocket bridge, buffered bind, @js exec/eval & DOM morphing\n" +
		"(() => {\n" +
		"  const root = document.getElementById(\"gox-root\");\n" +
		"  if (!root) return;\n"
	clientJSFooter = "})();\n"
)

var clientJS = assembleClientJS()

func assembleClientJS() []byte {
	entries, err := clientJSFS.ReadDir("client")
	if err != nil {
		panic("gox/server: read embedded client/: " + err.Error())
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() && filepath.Ext(e.Name()) == ".js" {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	if len(names) == 0 {
		panic("gox/server: no embedded client/*.js modules found")
	}

	var buf bytes.Buffer
	buf.WriteString(clientJSHeader)
	for _, name := range names {
		data, err := clientJSFS.ReadFile("client/" + name)
		if err != nil {
			panic("gox/server: read embedded client/" + name + ": " + err.Error())
		}
		// Normalize CRLF -> LF so ETag hashes and multi-line test assertions are
		// identical across Linux, macOS, and Windows checkouts.
		buf.Write(bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n")))
		if buf.Len() > 0 && buf.Bytes()[buf.Len()-1] != '\n' {
			buf.WriteByte('\n')
		}
	}
	buf.WriteString(clientJSFooter)
	return buf.Bytes()
}
