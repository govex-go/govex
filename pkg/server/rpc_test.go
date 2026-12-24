package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	goxrt "github.com/govex-go/govex/pkg/runtime"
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

	newRPCReq := func(body string) *http.Request {
		req := httptest.NewRequest(http.MethodPost, "https://app.example.com/_gox/rpc", strings.NewReader(body))
		req.Host = "app.example.com"
		req.Header.Set("Origin", "https://app.example.com")
		req.Header.Set("Content-Type", "application/json")
		return req
	}

	// 2. Cross-origin POST is rejected with 403.
	rec = httptest.NewRecorder()
	req := newRPCReq(`{"name":"test.Add","args":[1,2]}`)
	req.Header.Set("Origin", "https://evil.example")
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin POST /_gox/rpc status = %d, want 403", rec.Code)
	}

	// 3. Unknown server func returns 404.
	rec = httptest.NewRecorder()
	app.ServeHTTP(rec, newRPCReq(`{"name":"test.Missing","args":[]}`))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown RPC status = %d, want 404", rec.Code)
	}

	// 4. Untrusted invalid arg type returns 400.
	rec = httptest.NewRecorder()
	app.ServeHTTP(rec, newRPCReq(`{"name":"test.Add","args":["bad",2]}`))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid arg type status = %d, want 400", rec.Code)
	}

	// 5. Unknown JSON field in envelope returns 400.
	rec = httptest.NewRecorder()
	app.ServeHTTP(rec, newRPCReq(`{"name":"test.Add","args":[1,2],"extra":true}`))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown field status = %d, want 400", rec.Code)
	}

	// 6. Valid call returns 200 with result.
	rec = httptest.NewRecorder()
	app.ServeHTTP(rec, newRPCReq(`{"name":"test.Add","args":[20,22]}`))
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

func TestServerFuncRPCHostileInputsAndGuards(t *testing.T) {
	goxrt.RegisterServerFunc("test.Panic", func(_ *goxrt.Context, _ []json.RawMessage) (any, error) {
		panic("secret internal db credentials")
	})
	goxrt.RegisterServerFunc("test.Typed", func(_ *goxrt.Context, rawArgs []json.RawMessage) (any, error) {
		if len(rawArgs) != 1 {
			return nil, goxrt.ErrInvalidRPCArg
		}
		return goxrt.DecodeRPCArg[int](rawArgs[0])
	})

	app := New("RPCSecurity", func(ctx *goxrt.Context) goxrt.Component {
		return &rapidClickCounterComp{ctx: ctx}
	})
	app.MaxEventRate = 2
	app.EventBurst = 2

	post := func(ip, origin, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "https://app.example.com/_gox/rpc", strings.NewReader(body))
		req.Host = "app.example.com"
		req.RemoteAddr = ip + ":12345"
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		req.Header.Set("Content-Type", "application/json")
		app.ServeHTTP(rec, req)
		return rec
	}

	// 1. Wrong arg type returns 400 with generic error (no Go type/json leak).
	rec := post("10.0.0.1", "https://app.example.com", `{"name":"test.Typed","args":["wrong"]}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("wrong arg type status = %d, want 400", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "int") || strings.Contains(rec.Body.String(), "json:") {
		t.Fatalf("error leaked internal decode details: %s", rec.Body.String())
	}

	// 2. Oversized payload (> 1 MiB) / giant array returns 413.
	giant := `{"name":"test.Typed","args":[` + strings.Repeat("1,", 600000) + `1]}`
	rec = post("10.0.0.2", "https://app.example.com", giant)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized payload status = %d, want 413", rec.Code)
	}

	// 3. Deeply nested JSON (exceeds encoding/json maxNestingDepth) returns 400 cleanly.
	deep := `{"name":"test.Typed","args":[` + strings.Repeat("[", 11000) + `1` + strings.Repeat("]", 11000) + `]}`
	rec = post("10.0.0.3", "https://app.example.com", deep)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("deeply nested JSON status = %d, want 400", rec.Code)
	}

	// 4. Panic inside server func returns 500 with generic error (never leaks panic value).
	rec = post("10.0.0.4", "https://app.example.com", `{"name":"test.Panic","args":[]}`)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("panic status = %d, want 500", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "secret") {
		t.Fatalf("panic response leaked internal value: %s", rec.Body.String())
	}

	// 5. Rate limiting blocks bursty callers with 429.
	if r1 := post("10.0.0.5", "https://app.example.com", `{"name":"test.Typed","args":[1]}`); r1.Code != http.StatusOK {
		t.Fatalf("1st RPC status = %d, want 200", r1.Code)
	}
	if r2 := post("10.0.0.5", "https://app.example.com", `{"name":"test.Typed","args":[2]}`); r2.Code != http.StatusOK {
		t.Fatalf("2nd RPC status = %d, want 200", r2.Code)
	}
	if r3 := post("10.0.0.5", "https://app.example.com", `{"name":"test.Typed","args":[3]}`); r3.Code != http.StatusTooManyRequests {
		t.Fatalf("3rd rapid RPC status = %d, want 429", r3.Code)
	}
}

func TestServerFuncRPCOriginAndContentType(t *testing.T) {
	goxrt.RegisterServerFunc("test.Echo", func(_ *goxrt.Context, rawArgs []json.RawMessage) (any, error) {
		if len(rawArgs) != 1 {
			return nil, goxrt.ErrInvalidRPCArg
		}
		return goxrt.DecodeRPCArg[string](rawArgs[0])
	})

	const validBody = `{"name":"test.Echo","args":["ok"]}`

	newApp := func() *App {
		return New("RPCCSRFTest", func(ctx *goxrt.Context) goxrt.Component {
			return &rapidClickCounterComp{ctx: ctx}
		})
	}

	send := func(app *App, origin, contentType string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "https://app.example.com/_gox/rpc", strings.NewReader(validBody))
		req.Host = "app.example.com"
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		app.ServeHTTP(rec, req)
		return rec
	}

	t.Run("missing origin rejected", func(t *testing.T) {
		rec := send(newApp(), "", "application/json")
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403", rec.Code)
		}
	})

	t.Run("null origin rejected", func(t *testing.T) {
		rec := send(newApp(), "null", "application/json")
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403", rec.Code)
		}
	})

	t.Run("missing or non-json content-type rejected", func(t *testing.T) {
		app := newApp()
		for _, ct := range []string{
			"",
			"text/plain",
			"text/plain; charset=utf-8",
			"application/x-www-form-urlencoded",
			"multipart/form-data; boundary=abc",
			"invalid/type; ;",
		} {
			rec := send(app, "https://app.example.com", ct)
			if rec.Code != http.StatusUnsupportedMediaType {
				t.Fatalf("Content-Type %q: status = %d, want 415", ct, rec.Code)
			}
		}
	})

	t.Run("json content-type with charset accepted", func(t *testing.T) {
		rec := send(newApp(), "https://app.example.com", "Application/JSON; charset=utf-8")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("allowed origins still rejects empty origin", func(t *testing.T) {
		app := newApp()
		app.AllowedOrigins = []string{"https://client.example.com"}
		if rec := send(app, "", "application/json"); rec.Code != http.StatusForbidden {
			t.Fatalf("empty origin status = %d, want 403", rec.Code)
		}
		if rec := send(app, "https://client.example.com", "application/json"); rec.Code != http.StatusOK {
			t.Fatalf("allowed origin status = %d, want 200", rec.Code)
		}
	})

	t.Run("custom CheckOrigin hook can explicitly allow empty origin", func(t *testing.T) {
		app := newApp()
		app.CheckOrigin = func(r *http.Request) bool { return true }
		if rec := send(app, "", "application/json"); rec.Code != http.StatusOK {
			t.Fatalf("custom CheckOrigin status = %d, want 200", rec.Code)
		}
		if rec := send(app, "", "text/plain"); rec.Code != http.StatusUnsupportedMediaType {
			t.Fatalf("custom CheckOrigin with text/plain status = %d, want 415", rec.Code)
		}
	})
}
