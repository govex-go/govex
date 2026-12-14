package runtime

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
)

// ErrInvalidRPCArg wraps errors produced while decoding untrusted client RPC arguments.
var ErrInvalidRPCArg = errors.New("invalid server func argument")

// ServerFuncHandler executes a registered `server func` RPC with raw JSON arguments.
type ServerFuncHandler func(ctx *Context, rawArgs []json.RawMessage) (any, error)

var serverFuncs struct {
	mu sync.RWMutex
	m  map[string]ServerFuncHandler
}

// RegisterServerFunc registers a compiled `server func` under its qualified name (e.g. "app.SaveNote").
func RegisterServerFunc(name string, fn ServerFuncHandler) {
	if name == "" || fn == nil {
		return
	}
	serverFuncs.mu.Lock()
	if serverFuncs.m == nil {
		serverFuncs.m = make(map[string]ServerFuncHandler)
	}
	serverFuncs.m[name] = fn
	serverFuncs.mu.Unlock()
}

// HasServerFunc reports whether a `server func` RPC with name is registered.
func HasServerFunc(name string) bool {
	serverFuncs.mu.RLock()
	_, ok := serverFuncs.m[name]
	serverFuncs.mu.RUnlock()
	return ok
}

// CallServerFunc invokes a registered `server func` RPC by name.
func CallServerFunc(ctx *Context, name string, rawArgs []json.RawMessage) (any, error) {
	serverFuncs.mu.RLock()
	fn := serverFuncs.m[name]
	serverFuncs.mu.RUnlock()
	if fn == nil {
		return nil, fmt.Errorf("unknown server func %q", name)
	}
	return fn(ctx, rawArgs)
}

// DecodeRPCArg strictly decodes a single untrusted JSON RPC argument into T.
func DecodeRPCArg[T any](raw json.RawMessage) (T, error) {
	var zero T
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var v T
	if err := dec.Decode(&v); err != nil {
		return zero, fmt.Errorf("%w: %v", ErrInvalidRPCArg, err)
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return zero, fmt.Errorf("%w: unexpected trailing data", ErrInvalidRPCArg)
	}
	return v, nil
}
