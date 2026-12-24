package server

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"strings"
	"time"

	goxrt "github.com/govex-go/govex/pkg/runtime"
)

const (
	rpcMaxBodyBytes   = 1 << 20
	rpcLimiterMaxKeys = 4096
	rpcLimiterTTL     = time.Minute
)

type rpcRateEntry struct {
	limiter  *wsRateLimiter
	lastSeen time.Time
}

type rpcRequest struct {
	Name string            `json:"name"`
	Args []json.RawMessage `json:"args"`
}

type rpcResponse struct {
	Result any    `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`
}

func (a *App) handleRPC(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !a.rpcOriginAllowed(r) {
		http.Error(w, "forbidden origin", http.StatusForbidden)
		return
	}
	if !isJSONContentType(r.Header.Get("Content-Type")) {
		writeRPCJSON(w, http.StatusUnsupportedMediaType, rpcResponse{Error: "Content-Type must be application/json"})
		return
	}
	if !a.allowRPC(r) {
		writeRPCJSON(w, http.StatusTooManyRequests, rpcResponse{Error: "rate limit exceeded"})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, rpcMaxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	var req rpcRequest
	if err := dec.Decode(&req); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeRPCJSON(w, http.StatusRequestEntityTooLarge, rpcResponse{Error: "RPC payload too large"})
			return
		}
		writeRPCJSON(w, http.StatusBadRequest, rpcResponse{Error: "invalid RPC payload"})
		return
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		writeRPCJSON(w, http.StatusBadRequest, rpcResponse{Error: "invalid RPC payload"})
		return
	}
	if req.Name == "" || !goxrt.HasServerFunc(req.Name) {
		writeRPCJSON(w, http.StatusNotFound, rpcResponse{Error: "unknown server func"})
		return
	}

	res, err, panicked := callServerFuncSafe(req.Name, req.Args)
	if panicked {
		writeRPCJSON(w, http.StatusInternalServerError, rpcResponse{Error: "server func failed"})
		return
	}
	if err != nil {
		if errors.Is(err, goxrt.ErrInvalidRPCArg) {
			writeRPCJSON(w, http.StatusBadRequest, rpcResponse{Error: "invalid RPC argument"})
			return
		}
		writeRPCJSON(w, http.StatusOK, rpcResponse{Error: err.Error()})
		return
	}
	writeRPCJSON(w, http.StatusOK, rpcResponse{Result: res})
}

func (a *App) rpcOriginAllowed(r *http.Request) bool {
	if a.CheckOrigin == nil && r.Header.Get("Origin") == "" {
		return false
	}
	return a.wsOriginAllowed(r)
}

func isJSONContentType(raw string) bool {
	mediaType, _, err := mime.ParseMediaType(raw)
	return err == nil && strings.EqualFold(mediaType, "application/json")
}

func callServerFuncSafe(name string, args []json.RawMessage) (res any, err error, panicked bool) {
	defer func() {
		if recover() != nil {
			res = nil
			err = nil
			panicked = true
		}
	}()
	res, err = goxrt.CallServerFunc(nil, name, args)
	return res, err, false
}

func (a *App) allowRPC(r *http.Request) bool {
	if a.MaxEventRate <= 0 {
		return true
	}
	host := r.RemoteAddr
	if h, _, err := net.SplitHostPort(r.RemoteAddr); err == nil && h != "" {
		host = h
	}
	now := time.Now()
	a.rpcRateMu.Lock()
	if a.rpcLimiters == nil {
		a.rpcLimiters = make(map[string]*rpcRateEntry)
	}
	if len(a.rpcLimiters) >= rpcLimiterMaxKeys {
		for k, entry := range a.rpcLimiters {
			if now.Sub(entry.lastSeen) > rpcLimiterTTL {
				delete(a.rpcLimiters, k)
			}
		}
		if len(a.rpcLimiters) >= rpcLimiterMaxKeys {
			clear(a.rpcLimiters)
		}
	}
	entry, ok := a.rpcLimiters[host]
	if !ok {
		entry = &rpcRateEntry{
			limiter: newWSRateLimiter(a.MaxEventRate, a.EventBurst),
		}
		a.rpcLimiters[host] = entry
	}
	entry.lastSeen = now
	limiter := entry.limiter
	a.rpcRateMu.Unlock()
	return limiter.allow()
}

func writeRPCJSON(w http.ResponseWriter, status int, payload rpcResponse) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
