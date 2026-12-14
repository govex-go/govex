package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	goxrt "github.com/newoxanamerym/GoVex/pkg/runtime"
)

func TestServerFuncRPCEndpoint(t *testing.T) {
	goxrt.RegisterServerFunc("test.Add", func(_ *goxrt.Context, rawArgs []json.RawMessage) (any, error) {
		if len(rawArgs) != 2 {
			return nil, goxrt.ErrInvalidRPCArg
		}
		a, err := goxrt.DecodeRPCArg[int](rawArgs[0])
		if err != nil {
			return nil, err
		}
		b, err := goxrt.DecodeRPCArg[int](rawArgs[1])
		if err != nil {
			return nil, err
		}
		return a + b, nil
	})

	app := New("RPCTest", func(ctx *goxrt.Context) goxrt.Component {
		return &rapidClickCounterComp{ctx: ctx}
	})

	// 1. GET is rejected with 405.
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/_gox/rpc", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET /_gox/rpc status = %d, want 405", rec.Code)
	}

	// 2. Cross-origin POST is rejected with 403.
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "https://app.example.com/_gox/rpc", strings.NewReader(`{"name":"test.Add","args":[1,2]}`))
	req.Host = "app.example.com"
	req.Header.Set("Origin", "https://evil.example")
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin POST /_gox/rpc status = %d, want 403", rec.Code)
	}

	// 3. Unknown server func returns 404.
	rec = httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/_gox/rpc", strings.NewReader(`{"name":"test.Missing","args":[]}`)))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown RPC status = %d, want 404", rec.Code)
	}

	// 4. Untrusted invalid arg type returns 400.
	rec = httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/_gox/rpc", strings.NewReader(`{"name":"test.Add","args":["bad",2]}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid arg type status = %d, want 400", rec.Code)
	}

	// 5. Unknown JSON field in envelope returns 400.
	rec = httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/_gox/rpc", strings.NewReader(`{"name":"test.Add","args":[1,2],"extra":true}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown field status = %d, want 400", rec.Code)
	}

	// 6. Valid call returns 200 with result.
	rec = httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/_gox/rpc", bytes.NewBufferString(`{"name":"test.Add","args":[20,22]}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("valid RPC status = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
	var resp rpcResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Error != "" || resp.Result != float64(42) {
		t.Fatalf("unexpected RPC response: %+v", resp)
	}
}
