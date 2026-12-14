package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	goxrt "github.com/newoxanamerym/GoVex/pkg/runtime"
)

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
	if !a.checkSameOrigin(r) {
		http.Error(w, "forbidden origin", http.StatusForbidden)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	var req rpcRequest
	if err := dec.Decode(&req); err != nil {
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

	res, err := goxrt.CallServerFunc(nil, req.Name, req.Args)
	if err != nil {
		status := http.StatusOK
		if errors.Is(err, goxrt.ErrInvalidRPCArg) {
			status = http.StatusBadRequest
		}
		writeRPCJSON(w, status, rpcResponse{Error: err.Error()})
		return
	}
	writeRPCJSON(w, http.StatusOK, rpcResponse{Result: res})
}

func writeRPCJSON(w http.ResponseWriter, status int, payload rpcResponse) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
