package lsp

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/govex-go/govex/internal/cli"
	"github.com/govex-go/govex/internal/modfile"
)

// Server is a lightweight, zero-dependency GoVex Language Server (LSP over JSON-RPC 2.0 stdio).
type Server struct {
	in              *bufio.Reader
	out             io.Writer
	mu              sync.Mutex
	docs            map[string]string                // URI -> latest document text
	navImports      map[string]navigationImportEntry // URI -> imports for an open document
	gopls           *goplsManager
	watchDynamicReg bool
	diagnosticQueue diagnosticsQueue
}

// NewServer creates a new LSP server reading from in and writing to out.
func NewServer(in io.Reader, out io.Writer) *Server {
	s := &Server{
		in:    bufio.NewReader(in),
		out:   out,
		docs:  make(map[string]string),
		gopls: newGoplsManager(),
	}
	var warned sync.Once
	s.gopls.onNewerSDK = func(message string) {
		warned.Do(func() {
			s.sendNotification("window/showMessage", map[string]any{"type": 2, "message": message})
		})
	}
	return s
}

type rpcMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  any             `json:"result,omitempty"`
}

// Serve runs the main JSON-RPC message loop until EOF or exit.
func (s *Server) Serve() error {
	defer func() {
		s.stopDiagnostics()
		if s.gopls != nil {
			s.gopls.CloseAll()
		}
	}()
	for {
		body, err := s.readMessage()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}

		var msg rpcMessage
		if err := json.Unmarshal(body, &msg); err != nil {
			continue
		}

		if shouldExit := s.handleMessage(msg); shouldExit {
			return nil
		}
	}
}

func (s *Server) handleMessage(msg rpcMessage) bool {
	switch msg.Method {
	case "initialize":
		var initParams struct {
			Capabilities struct {
				Workspace struct {
					DidChangeWatchedFiles struct {
						DynamicRegistration bool `json:"dynamicRegistration"`
					} `json:"didChangeWatchedFiles"`
				} `json:"workspace"`
			} `json:"capabilities"`
		}
		if json.Unmarshal(msg.Params, &initParams) == nil {
			s.watchDynamicReg = initParams.Capabilities.Workspace.DidChangeWatchedFiles.DynamicRegistration
		}
		s.sendResponse(msg.ID, map[string]any{
			"capabilities": map[string]any{
				"textDocumentSync": 1, // Full sync
				"completionProvider": map[string]any{
					"triggerCharacters": []string{"@", `"`, "{", "."},
				},
				"hoverProvider":              true,
				"definitionProvider":         true,
				"codeActionProvider":         true,
				"documentFormattingProvider": true,
			},
			"serverInfo": map[string]any{
				"name":    "gox-lsp",
				"version": "0.2.0",
			},
		})

	case "initialized":
		if s.watchDynamicReg {
			s.writeJSON(map[string]any{
				"jsonrpc": "2.0",
				"id":      "register-watched-files",
				"method":  "client/registerCapability",
				"params": map[string]any{
					"registrations": []map[string]any{
						{
							"id":     "gox-go-watchers",
							"method": "workspace/didChangeWatchedFiles",
							"registerOptions": map[string]any{
								"watchers": []map[string]any{
									{"globPattern": "**/*.go"},
									{"globPattern": "**/go.mod"},
									{"globPattern": "**/go.sum"},
								},
							},
						},
					},
				},
			})
		}

	case "workspace/didChangeWatchedFiles":
		var p struct {
			Changes []fileEvent `json:"changes"`
		}
		if json.Unmarshal(msg.Params, &p) == nil && s.gopls != nil {
			filtered := make([]fileEvent, 0, len(p.Changes))
			for _, ch := range p.Changes {
				if strings.Contains(ch.URI, "/.gox/lsp_shadow") || strings.Contains(ch.URI, "/.gox/gen/") || strings.Contains(ch.URI, "/.gox/_auto/gen/") {
					continue
				}
				filtered = append(filtered, ch)
			}
			if len(filtered) > 0 {
				s.gopls.didChangeWatchedFiles(filtered)
				for uri, text := range s.docs {
					s.publishDiagnostics(uri, text, false)
				}
			}
		}

	case "textDocument/formatting":
		var p struct {
			TextDocument struct {
				URI string `json:"uri"`
			} `json:"textDocument"`
		}
		edits := []textEdit{}
		if json.Unmarshal(msg.Params, &p) == nil {
			edits = s.formatEdits(p.TextDocument.URI)
		}
		s.sendResponse(msg.ID, edits)

	case "shutdown":
		s.stopDiagnostics()
		if s.gopls != nil {
			s.gopls.CloseAll()
		}
		s.sendResponse(msg.ID, nil)

	case "exit":
		s.stopDiagnostics()
		if s.gopls != nil {
			s.gopls.CloseAll()
		}
		return true

	case "textDocument/didOpen":
		var p struct {
			TextDocument struct {
				URI  string `json:"uri"`
				Text string `json:"text"`
			} `json:"textDocument"`
		}
		if json.Unmarshal(msg.Params, &p) == nil {
			s.cancelDiagnostics(p.TextDocument.URI)
			delete(s.navImports, p.TextDocument.URI)
			s.docs[p.TextDocument.URI] = p.TextDocument.Text
			s.syncShadow(p.TextDocument.URI, p.TextDocument.Text)
			s.publishDiagnostics(p.TextDocument.URI, p.TextDocument.Text, true)
		}

	case "textDocument/didChange":
		var p struct {
			TextDocument struct {
				URI string `json:"uri"`
			} `json:"textDocument"`
			ContentChanges []struct {
				Text string `json:"text"`
			} `json:"contentChanges"`
		}
		if json.Unmarshal(msg.Params, &p) == nil && len(p.ContentChanges) > 0 {
			text := p.ContentChanges[len(p.ContentChanges)-1].Text
			s.cancelDiagnostics(p.TextDocument.URI)
			delete(s.navImports, p.TextDocument.URI)
			s.docs[p.TextDocument.URI] = text
			s.syncShadow(p.TextDocument.URI, text)
			s.publishDiagnostics(p.TextDocument.URI, text, false)
		}

	case "textDocument/didSave":
		var p struct {
			TextDocument struct {
				URI string `json:"uri"`
			} `json:"textDocument"`
		}
		if json.Unmarshal(msg.Params, &p) == nil {
			if text, ok := s.docs[p.TextDocument.URI]; ok {
				s.cancelDiagnostics(p.TextDocument.URI)
				s.syncShadow(p.TextDocument.URI, text)
				s.publishDiagnostics(p.TextDocument.URI, text, true)
			}
		}

	case "textDocument/didClose":
		var p struct{ TextDocument struct{ URI string } }
		if json.Unmarshal(msg.Params, &p) == nil && p.TextDocument.URI != "" {
			uri := p.TextDocument.URI
			s.cancelDiagnostics(uri)
			delete(s.docs, uri)
			delete(s.navImports, uri)
			if s.gopls != nil {
				s.gopls.closeShadow(uriToPath(uri))
			}
		}

	case "textDocument/completion", "textDocument/hover", "textDocument/definition":
		var p struct {
			TextDocument struct {
				URI string `json:"uri"`
			} `json:"textDocument"`
			Position struct {
				Line      int `json:"line"`
				Character int `json:"character"`
			} `json:"position"`
		}
		if json.Unmarshal(msg.Params, &p) != nil {
			if len(msg.ID) > 0 {
				s.sendResponse(msg.ID, nil)
			}
			break
		}
		uri, line, col := p.TextDocument.URI, p.Position.Line, p.Position.Character
		switch msg.Method {
		case "textDocument/completion":
			items := s.complete(uri, line, col)
			s.sendResponse(msg.ID, map[string]any{"isIncomplete": false, "items": items})
		case "textDocument/hover":
			s.sendResponse(msg.ID, s.hover(uri, line, col))
		case "textDocument/definition":
			s.sendResponse(msg.ID, s.definition(uri, line, col))
		}

	case "textDocument/codeAction":
		var p struct {
			TextDocument struct {
				URI string `json:"uri"`
			} `json:"textDocument"`
			Context struct {
				Diagnostics []json.RawMessage `json:"diagnostics"`
				Only        []string          `json:"only"`
			} `json:"context"`
		}
		actions := []codeAction{}
		if json.Unmarshal(msg.Params, &p) == nil {
			actions = s.codeActions(p.TextDocument.URI, p.Context.Diagnostics, p.Context.Only)
		}
		s.sendResponse(msg.ID, actions)
	}
	return false
}

type lspDiagnostic struct {
	Range    lspRange `json:"range"`
	Severity int      `json:"severity"` // 1=Error, 2=Warning, 3=Information, 4=Hint
	Code     string   `json:"code,omitempty"`
	Source   string   `json:"source"`
	Message  string   `json:"message"`
	Tags     []int    `json:"tags,omitempty"` // 1=Unnecessary (DiagnosticTag)
}

type lspRange struct {
	Start lspPosition `json:"start"`
	End   lspPosition `json:"end"`
}

type lspPosition struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

func (s *Server) syncShadow(uri, text string) (*goplsClient, string, shadowDoc) {
	filePath := uriToPath(uri)
	if s.gopls == nil || filePath == "" || !strings.HasSuffix(filePath, ".gox") || modfile.IsModFile(filepath.Base(filePath)) {
		return nil, "", shadowDoc{}
	}
	client, err := s.gopls.ClientFor(filePath)
	if err != nil {
		return nil, "", shadowDoc{}
	}
	shadowURI, doc, err := client.SyncShadow(filePath, uri, text)
	if err != nil {
		return nil, "", shadowDoc{}
	}
	return client, shadowURI, doc
}

// --- JSON-RPC 2.0 framing ---

func (s *Server) readMessage() ([]byte, error) {
	contentLen := -1
	for {
		line, err := s.in.ReadString('\n')
		if err != nil {
			return nil, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			break
		}
		if strings.HasPrefix(strings.ToLower(line), "content-length:") {
			val := strings.TrimSpace(line[len("content-length:"):])
			if n, err := strconv.Atoi(val); err == nil {
				contentLen = n
			}
		}
	}
	if contentLen < 0 {
		return nil, errors.New("lsp: missing Content-Length header")
	}
	body := make([]byte, contentLen)
	if _, err := io.ReadFull(s.in, body); err != nil {
		return nil, err
	}
	return body, nil
}

func (s *Server) formatEdits(uri string) []textEdit {
	path := uriToPath(uri)
	if path == "" || !strings.HasSuffix(path, ".gox") {
		return []textEdit{}
	}
	text, ok := s.docs[uri]
	if !ok {
		if !strings.HasPrefix(uri, "file://") {
			return []textEdit{}
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return []textEdit{}
		}
		text = string(b)
	}
	out, err := cli.FormatGoX(path, text)
	if err != nil || out == text {
		return []textEdit{}
	}
	line, start := 0, 0
	for i := 0; i < len(text); i++ {
		if text[i] == '\n' {
			line++
			start = i + 1
		} else if text[i] == '\r' {
			line++
			if i+1 < len(text) && text[i+1] == '\n' {
				i++
			}
			start = i + 1
		}
	}
	return []textEdit{{
		Range: lspRange{
			Start: lspPosition{},
			End:   lspPosition{Line: line, Character: utf16Len(text[start:])},
		},
		NewText: out,
	}}
}

func (s *Server) sendResponse(id json.RawMessage, result any) {
	s.writeJSON(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"result":  result,
	})
}

func (s *Server) sendNotification(method string, params any) {
	s.writeJSON(map[string]any{
		"jsonrpc": "2.0",
		"method":  method,
		"params":  params,
	})
}

func (s *Server) writeJSON(v any) {
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	fmt.Fprintf(s.out, "Content-Length: %d\r\n\r\n%s", len(data), data)
}
