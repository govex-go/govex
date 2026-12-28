package lsp

import (
	"bufio"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/govex-go/govex/internal/cli"
)

type completionItem struct {
	Label               string     `json:"label"`
	Kind                int        `json:"kind,omitempty"`
	Detail              string     `json:"detail,omitempty"`
	Documentation       string     `json:"documentation,omitempty"`
	InsertText          string     `json:"insertText,omitempty"`
	InsertTextFormat    int        `json:"insertTextFormat,omitempty"`
	FilterText          string     `json:"filterText,omitempty"`
	SortText            string     `json:"sortText,omitempty"`
	AdditionalTextEdits []textEdit `json:"additionalTextEdits,omitempty"`
}

// findGopls locates the `gopls` binary in PATH, GOPATH/bin, or ~/go/bin.
func findGopls() string {
	binName := "gopls"
	if runtime.GOOS == "windows" {
		binName = "gopls.exe"
	}
	if p, err := exec.LookPath(binName); err == nil {
		return p
	}
	if out, err := exec.Command("go", "env", "GOPATH").Output(); err == nil {
		gp := strings.TrimSpace(string(out))
		if gp != "" {
			cand := filepath.Join(gp, "bin", binName)
			if _, statErr := os.Stat(cand); statErr == nil {
				return cand
			}
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		cand := filepath.Join(home, "go", "bin", binName)
		if _, statErr := os.Stat(cand); statErr == nil {
			return cand
		}
	}
	return ""
}

func pathToFileURI(p string) string {
	slashed := filepath.ToSlash(p)
	if !strings.HasPrefix(slashed, "/") {
		return "file:///" + slashed
	}
	return "file://" + slashed
}

type goplsManager struct {
	mu            sync.Mutex
	clients       map[string]*goplsClient
	onNewerSDK    func(string)
	projectBuilds sync.Map // project directory -> *sync.Mutex
}

func newGoplsManager() *goplsManager {
	return &goplsManager{
		clients: make(map[string]*goplsClient),
	}
}

func (m *goplsManager) projectBuildLock(dir string) *sync.Mutex {
	lock, _ := m.projectBuilds.LoadOrStore(dir, &sync.Mutex{})
	return lock.(*sync.Mutex)
}

func (m *goplsManager) newBuilder(dir string) (*cli.Builder, error) {
	b, err := cli.NewBuilder(dir)
	if err != nil {
		return nil, err
	}
	b.OnNewerSDK = m.onNewerSDK
	return b, nil
}

func (m *goplsManager) ClientFor(goxFilePath string) (*goplsClient, error) {
	projDir := findProjectRoot(filepath.Dir(goxFilePath))
	if projDir == "" {
		return nil, errors.New("no GoVex project root found")
	}

	m.mu.Lock()
	c, ok := m.clients[projDir]
	m.mu.Unlock()
	if ok {
		return c, nil
	}

	lock := m.projectBuildLock(projDir)
	if !lock.TryLock() {
		// Do not block the JSON-RPC loop on a diagnostic build. Existing
		// clients do not need to modify the build workspace. Retry on the next request.
		return nil, errors.New("GoVex diagnostic build in progress")
	}
	defer lock.Unlock()
	b, err := m.newBuilder(projDir)
	if err != nil {
		return nil, err
	}
	if err := b.EnsureGoMod(); err != nil {
		return nil, err
	}

	client, err := startGoplsClient(b.BuildDir(), b.WorkDir)
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	// Double-check in case another goroutine initialized it concurrently
	if existing, exists := m.clients[projDir]; exists {
		m.mu.Unlock()
		client.Close()
		return existing, nil
	}
	m.clients[projDir] = client
	m.mu.Unlock()
	return client, nil
}

// Only existing clients can own a shadow. Closing a document must not start gopls.
func (m *goplsManager) closeShadow(goxPath string) {
	m.mu.Lock()
	clients := make([]*goplsClient, 0, len(m.clients))
	for _, c := range m.clients {
		clients = append(clients, c)
	}
	m.mu.Unlock()

	for _, c := range clients {
		c.shadowsMu.Lock()
		st := c.shadows[goxPath]
		if st != nil {
			delete(c.shadows, goxPath)
			delete(c.uriToGox, st.shadowURI)
		}
		c.shadowsMu.Unlock()
		if st != nil {
			c.notify("textDocument/didClose", map[string]any{
				"textDocument": map[string]any{"uri": st.shadowURI},
			})
		}
	}
}

type fileEvent struct {
	URI  string `json:"uri"`
	Type int    `json:"type"`
}

func (m *goplsManager) didChangeWatchedFiles(changes []fileEvent) {
	if len(changes) == 0 {
		return
	}
	m.mu.Lock()
	clients := make([]*goplsClient, 0, len(m.clients))
	for _, c := range m.clients {
		clients = append(clients, c)
	}
	m.mu.Unlock()

	for _, c := range clients {
		c.notify("workspace/didChangeWatchedFiles", map[string]any{
			"changes": changes,
		})
		for _, ch := range changes {
			if ch.Type == 3 || !strings.HasSuffix(ch.URI, ".go") {
				continue
			}
			p := uriToPath(ch.URI)
			if p == "" {
				continue
			}
			data, err := os.ReadFile(p)
			if err != nil {
				continue
			}
			c.notify("textDocument/didOpen", map[string]any{
				"textDocument": map[string]any{
					"uri":        ch.URI,
					"languageId": "go",
					"version":    1,
					"text":       string(data),
				},
			})
			c.notify("textDocument/didClose", map[string]any{
				"textDocument": map[string]any{"uri": ch.URI},
			})
		}
	}
}

func (m *goplsManager) CloseAll() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, c := range m.clients {
		c.Close()
		delete(m.clients, k)
	}
}

type trackedShadow struct {
	shadowPath string
	shadowURI  string
	version    int
	lastCode   string
}

type goplsClient struct {
	workDir   string
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	writeMu   sync.Mutex
	nextID    atomic.Int64
	pendingMu sync.Mutex
	pending   map[int64]chan json.RawMessage
	shadowsMu sync.Mutex
	shadows   map[string]*trackedShadow // goxPath -> shadow state
	uriToGox  map[string]string         // shadowURI -> goxURI
	closed    atomic.Bool
}

func startGoplsClient(goplsDir, workDir string) (*goplsClient, error) {
	bin := findGopls()
	if bin == "" {
		return nil, errors.New("gopls binary not found")
	}

	cmd := exec.Command(bin, "serve")
	cmd.Dir = goplsDir
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	cmd.Stderr = io.Discard

	if err := cmd.Start(); err != nil {
		return nil, err
	}

	c := &goplsClient{
		workDir:  workDir,
		cmd:      cmd,
		stdin:    stdin,
		pending:  make(map[int64]chan json.RawMessage),
		shadows:  make(map[string]*trackedShadow),
		uriToGox: make(map[string]string),
	}

	go c.readLoop(bufio.NewReader(stdout))

	rootURI := pathToFileURI(goplsDir)
	_, err = c.call("initialize", map[string]any{
		"processId": os.Getpid(),
		"rootUri":   rootURI,
		"workspaceFolders": []map[string]any{
			{"uri": rootURI, "name": filepath.Base(goplsDir)},
		},
		"capabilities": map[string]any{
			"textDocument": map[string]any{
				"completion": map[string]any{
					"completionItem": map[string]any{
						"snippetSupport":       true,
						"documentationFormat":  []string{"markdown", "plaintext"},
						"insertReplaceSupport": false,
						"resolveSupport":       map[string]any{"properties": []string{"documentation", "detail"}},
					},
				},
				"hover": map[string]any{
					"contentFormat": []string{"markdown", "plaintext"},
				},
			},
		},
	}, 8*time.Second)
	if err != nil {
		c.Close()
		return nil, fmt.Errorf("gopls initialize: %w", err)
	}

	c.notify("initialized", map[string]any{})
	return c, nil
}

func (c *goplsClient) readLoop(r *bufio.Reader) {
	for !c.closed.Load() {
		body, err := readLSPFrame(r)
		if err != nil {
			c.failAllPending()
			return
		}
		var msg struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Result json.RawMessage `json:"result"`
			Error  json.RawMessage `json:"error"`
		}
		if json.Unmarshal(body, &msg) != nil {
			continue
		}

		// Server-to-client request (e.g. window/workDoneProgress/create or client/registerCapability)
		if len(msg.ID) > 0 && string(msg.ID) != "null" && msg.Method != "" {
			c.sendRaw(map[string]any{
				"jsonrpc": "2.0",
				"id":      msg.ID,
				"result":  nil,
			})
			continue
		}

		// Response to our outgoing request
		if len(msg.ID) > 0 && string(msg.ID) != "null" && msg.Method == "" {
			if id, err := strconv.ParseInt(string(msg.ID), 10, 64); err == nil {
				c.pendingMu.Lock()
				ch, ok := c.pending[id]
				if ok {
					delete(c.pending, id)
				}
				c.pendingMu.Unlock()
				if ok {
					if len(msg.Error) > 0 && string(msg.Error) != "null" {
						ch <- nil
					} else {
						ch <- msg.Result
					}
				}
			}
		}
	}
}

func (c *goplsClient) failAllPending() {
	c.pendingMu.Lock()
	defer c.pendingMu.Unlock()
	for id, ch := range c.pending {
		close(ch)
		delete(c.pending, id)
	}
}

func (c *goplsClient) call(method string, params any, timeout time.Duration) (json.RawMessage, error) {
	if c.closed.Load() {
		return nil, errors.New("gopls client closed")
	}
	id := c.nextID.Add(1)
	ch := make(chan json.RawMessage, 1)

	c.pendingMu.Lock()
	c.pending[id] = ch
	c.pendingMu.Unlock()

	c.sendRaw(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
		"params":  params,
	})

	select {
	case res, ok := <-ch:
		if !ok {
			return nil, errors.New("gopls connection closed")
		}
		return res, nil
	case <-time.After(timeout):
		c.pendingMu.Lock()
		delete(c.pending, id)
		c.pendingMu.Unlock()
		return nil, fmt.Errorf("gopls %s timed out", method)
	}
}

func (c *goplsClient) notify(method string, params any) {
	if c.closed.Load() {
		return
	}
	c.sendRaw(map[string]any{
		"jsonrpc": "2.0",
		"method":  method,
		"params":  params,
	})
}

func (c *goplsClient) sendRaw(v any) {
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_, _ = fmt.Fprintf(c.stdin, "Content-Length: %d\r\n\r\n%s", len(data), data)
}

// SyncShadow builds the line-preserving Go shadow file and syncs it to `gopls`.
func (c *goplsClient) SyncShadow(goxPath, goxURI, goxText string) (string, shadowDoc, error) {
	mf := findModFileUp(filepath.Dir(goxPath))
	doc := buildShadowGoWithMod(goxText, mf)
	pkgDir := sanitizePkgName(doc.Module)
	sourcePath, err := filepath.Rel(filepath.Dir(c.workDir), goxPath)
	if err != nil {
		sourcePath = filepath.Clean(goxPath)
	}
	key := sha256.Sum256([]byte(filepath.ToSlash(sourcePath)))
	// Keep older basename-based shadows out of the new Go packages.
	shadowPath := filepath.Join(c.workDir, "lsp_shadow_v2", pkgDir, fmt.Sprintf("shadow_%x.go", key))
	shadowURI := pathToFileURI(shadowPath)

	c.shadowsMu.Lock()
	st, exists := c.shadows[goxPath]
	if !exists {
		if err := os.MkdirAll(filepath.Dir(shadowPath), 0o755); err != nil {
			c.shadowsMu.Unlock()
			return "", doc, err
		}
		if err := os.WriteFile(shadowPath, []byte(doc.Code), 0o644); err != nil {
			c.shadowsMu.Unlock()
			return "", doc, err
		}
		st = &trackedShadow{
			shadowPath: shadowPath,
			shadowURI:  shadowURI,
			version:    1,
			lastCode:   doc.Code,
		}
		c.shadows[goxPath] = st
		c.uriToGox[shadowURI] = goxURI
		c.shadowsMu.Unlock()

		c.notify("textDocument/didOpen", map[string]any{
			"textDocument": map[string]any{
				"uri":        shadowURI,
				"languageId": "go",
				"version":    1,
				"text":       doc.Code,
			},
		})
		return shadowURI, doc, nil
	}

	// If module name changed, open new shadow path
	if st.shadowPath != shadowPath {
		if err := os.MkdirAll(filepath.Dir(shadowPath), 0o755); err != nil {
			c.shadowsMu.Unlock()
			return "", doc, err
		}
		_ = os.WriteFile(shadowPath, []byte(doc.Code), 0o644)
		oldURI := st.shadowURI
		delete(c.uriToGox, oldURI)
		st.shadowPath = shadowPath
		st.shadowURI = shadowURI
		st.version = 1
		st.lastCode = doc.Code
		c.uriToGox[shadowURI] = goxURI
		c.shadowsMu.Unlock()

		c.notify("textDocument/didClose", map[string]any{
			"textDocument": map[string]any{"uri": oldURI},
		})
		c.notify("textDocument/didOpen", map[string]any{
			"textDocument": map[string]any{
				"uri":        shadowURI,
				"languageId": "go",
				"version":    1,
				"text":       doc.Code,
			},
		})
		return shadowURI, doc, nil
	}

	if st.lastCode == doc.Code {
		c.shadowsMu.Unlock()
		return st.shadowURI, doc, nil
	}

	st.version++
	ver := st.version
	st.lastCode = doc.Code
	c.shadowsMu.Unlock()

	c.notify("textDocument/didChange", map[string]any{
		"textDocument": map[string]any{
			"uri":     st.shadowURI,
			"version": ver,
		},
		"contentChanges": []map[string]any{
			{"text": doc.Code},
		},
	})
	return st.shadowURI, doc, nil
}

func (c *goplsClient) Complete(uri string, line, col int) ([]completionItem, error) {
	raw, err := c.call("textDocument/completion", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     map[string]any{"line": line, "character": col},
	}, 4*time.Second)
	if err != nil || len(raw) == 0 || string(raw) == "null" {
		return nil, err
	}

	type rawItem struct {
		Label            string          `json:"label"`
		Kind             int             `json:"kind"`
		Detail           string          `json:"detail"`
		Documentation    json.RawMessage `json:"documentation"`
		InsertText       string          `json:"insertText"`
		InsertTextFormat int             `json:"insertTextFormat"`
		FilterText       string          `json:"filterText"`
		SortText         string          `json:"sortText"`
		TextEdit         *struct {
			NewText string `json:"newText"`
		} `json:"textEdit"`
	}

	var rawItems []rawItem
	var list struct {
		Items []rawItem `json:"items"`
	}
	if err := json.Unmarshal(raw, &list); err == nil && list.Items != nil {
		rawItems = list.Items
	} else if err := json.Unmarshal(raw, &rawItems); err != nil {
		return nil, nil
	}

	out := make([]completionItem, 0, len(rawItems))
	for _, it := range rawItems {
		insert := it.InsertText
		if insert == "" && it.TextEdit != nil {
			insert = it.TextEdit.NewText
		}
		docStr := extractDocString(it.Documentation)
		out = append(out, completionItem{
			Label:            it.Label,
			Kind:             it.Kind,
			Detail:           it.Detail,
			Documentation:    docStr,
			InsertText:       insert,
			InsertTextFormat: it.InsertTextFormat,
			FilterText:       it.FilterText,
			SortText:         it.SortText,
		})
	}
	return out, nil
}

func (c *goplsClient) Hover(uri string, line, col int) (any, error) {
	raw, err := c.call("textDocument/hover", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     map[string]any{"line": line, "character": col},
	}, 4*time.Second)
	if err != nil || len(raw) == 0 || string(raw) == "null" {
		return nil, err
	}
	var res any
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, err
	}
	return res, nil
}

func (c *goplsClient) Definition(uri string, line, col int) (any, error) {
	raw, err := c.call("textDocument/definition", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     map[string]any{"line": line, "character": col},
	}, 4*time.Second)
	if err != nil || len(raw) == 0 || string(raw) == "null" {
		return nil, err
	}

	var locs []map[string]any
	if err := json.Unmarshal(raw, &locs); err == nil {
		return c.remapLocations(locs), nil
	}
	var single map[string]any
	if err := json.Unmarshal(raw, &single); err == nil {
		remapped := c.remapLocations([]map[string]any{single})
		if len(remapped) == 1 {
			return remapped[0], nil
		}
		return remapped, nil
	}
	return nil, nil
}

func (c *goplsClient) remapLocations(locs []map[string]any) []map[string]any {
	c.shadowsMu.Lock()
	defer c.shadowsMu.Unlock()

	out := make([]map[string]any, 0, len(locs))
	for _, loc := range locs {
		u, _ := loc["uri"].(string)
		if goxURI, ok := c.uriToGox[u]; ok {
			loc["uri"] = goxURI
		}
		out = append(out, loc)
	}
	return out
}

func (c *goplsClient) Close() {
	if c.closed.Swap(true) {
		return
	}
	_ = c.stdin.Close()
	if c.cmd.Process != nil {
		_ = c.cmd.Process.Kill()
		_ = c.cmd.Wait()
	}
}

func sanitizePkgName(mod string) string {
	var b strings.Builder
	for _, r := range mod {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "main"
	}
	return b.String()
}

func extractDocString(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var markup struct {
		Value string `json:"value"`
	}
	if json.Unmarshal(raw, &markup) == nil {
		return markup.Value
	}
	return ""
}

func readLSPFrame(r *bufio.Reader) ([]byte, error) {
	contentLen := -1
	for {
		line, err := r.ReadString('\n')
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
	if _, err := io.ReadFull(r, body); err != nil {
		return nil, err
	}
	return body, nil
}
