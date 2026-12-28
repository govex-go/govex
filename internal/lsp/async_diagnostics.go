package lsp

import (
	"context"
	"path/filepath"
	"sync"

	"github.com/govex-go/govex/internal/diag"
	"github.com/govex-go/govex/internal/modfile"
)

type diagnosticJob struct {
	uri, path, text string
	diags           diag.List
	ctx             context.Context
	cancel          context.CancelFunc
}

// One worker serializes generated project writes. Repeated saves coalesce by
// URI, and invalidation cancels any obsolete running build before publication.
type diagnosticsQueue struct {
	mu              sync.Mutex
	wg              sync.WaitGroup
	pending         map[string]*diagnosticJob
	running         *diagnosticJob
	active, stopped bool
}

func (s *Server) cancelDiagnostics(uri string) {
	q := &s.diagnosticQueue
	q.mu.Lock()
	defer q.mu.Unlock()
	if job := q.pending[uri]; job != nil {
		job.cancel()
		delete(q.pending, uri)
	}
	if q.running != nil && q.running.uri == uri {
		q.running.cancel()
	}
}

func (s *Server) publishDiagnostics(uri, text string, runGoCheck bool) {
	s.cancelDiagnostics(uri)
	path := uriToPath(uri)
	diags := ValidateDocument(path, text)
	s.sendDiagnostics(uri, text, diags)
	if diags.HasErrors() || !runGoCheck || path == "" || modfile.IsModFile(filepath.Base(path)) || s.gopls == nil {
		return
	}
	q := &s.diagnosticQueue
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.stopped {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	job := &diagnosticJob{uri: uri, path: path, text: text, diags: diags, ctx: ctx, cancel: cancel}
	if q.pending == nil {
		q.pending = make(map[string]*diagnosticJob)
	}
	q.pending[uri] = job
	if !q.active {
		q.active = true
		q.wg.Add(1)
		go s.runDiagnosticQueue()
	}
}

func (s *Server) runDiagnosticQueue() {
	q := &s.diagnosticQueue
	defer q.wg.Done()
	for {
		q.mu.Lock()
		var job *diagnosticJob
		for uri, next := range q.pending {
			job = next
			delete(q.pending, uri)
			break
		}
		if job == nil || q.stopped {
			q.active = false
			q.mu.Unlock()
			return
		}
		q.running = job
		q.mu.Unlock()
		extra := s.gopls.typecheckGoInProjectContext(job.ctx, job.path, job.text)
		q.mu.Lock()
		// Publication and cancellation share the lock: if a later edit or
		// close has invalidated this job, it cannot restore stale diagnostics.
		if !q.stopped && job.ctx.Err() == nil && len(extra) != 0 {
			s.sendDiagnostics(job.uri, job.text, append(job.diags, extra...))
		}
		job.cancel()
		q.running = nil
		q.mu.Unlock()
	}
}

func (s *Server) stopDiagnostics() {
	q := &s.diagnosticQueue
	q.mu.Lock()
	q.stopped = true
	for uri, job := range q.pending {
		job.cancel()
		delete(q.pending, uri)
	}
	if q.running != nil {
		q.running.cancel()
	}
	q.mu.Unlock()
	q.wg.Wait()
}
