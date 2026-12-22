package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	goxrt "github.com/newoxanamerym/GoVex/pkg/runtime"
)

func TestClientJSBindsThisAndEvent(t *testing.T) {
	app := New("test", func(ctx *goxrt.Context) goxrt.Component { return nil })
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/_gox/client.js", nil))
	body := rec.Body.String()

	for _, want := range []string{
		`function runJS(code, vars, wantReturn, target, event)`,
		`new Function("__v", "event", body)`,
		`return target ? fn.call(target, vars, event) : fn(vars, event);`,
		`runJS(jsTarget.getAttribute("data-gox-js-click"), {}, false, jsTarget, e);`,
		`runJS(jsTarget.getAttribute("data-gox-js-input"), {}, false, jsTarget, e);`,
		`runJS(jsTarget.getAttribute("data-gox-js-change"), {}, false, jsTarget, e);`,
		`runJS(jsTarget.getAttribute(jsAttr), {}, false, jsTarget, e);`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected %q in /_gox/client.js", want)
		}
	}

	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("this test needs Node in CI")
		}
		t.Skip("Node is not installed")
	}

	script := `
const assert = require("node:assert/strict");
const fs = require("node:fs");
const vm = require("node:vm");

const listeners = new Map();
const makeEl = (attrs, closestMap) => ({
  dataset: {},
  getAttribute: (k) => (Object.hasOwn(attrs, k) ? attrs[k] : null),
  hasAttribute: (k) => Object.hasOwn(attrs, k),
  setAttribute: (k, v) => { attrs[k] = String(v); },
  removeAttribute: (k) => { delete attrs[k]; },
  closest: (sel) => (closestMap && Object.hasOwn(closestMap, sel) ? closestMap[sel] : null),
  addEventListener: (type, fn) => { listeners.set(type, fn); },
  contains: () => true,
  querySelectorAll: () => [],
});

const root = makeEl({ "data-gox-static": "" });
const codebox = makeEl({ "data-codebox": "1" });
const recorded = [];
const sandbox = {
  console,
  document: {
    getElementById: (id) => (id === "gox-root" ? root : null),
    querySelector: () => null,
    querySelectorAll: () => [],
  },
  CustomEvent: class { constructor(type, init) { this.type = type; this.detail = init && init.detail; } },
  addEventListener: () => {},
  dispatchEvent: () => {},
  location: { protocol: "http:", pathname: "/", search: "", hash: "", origin: "http://localhost" },
  history: { state: null },
  __recorded: recorded,
};
sandbox.window = sandbox;
vm.runInNewContext(fs.readFileSync(process.argv[2], "utf8"), sandbox);

const cases = [
  ["click", "data-gox-js-click"],
  ["input", "data-gox-js-input"],
  ["change", "data-gox-js-change"],
  ["keydown", "data-gox-js-keydown"],
  ["keyup", "data-gox-js-keyup"],
  ["focusin", "data-gox-js-focus"],
  ["focusout", "data-gox-js-blur"],
];

for (const [domEvent, attr] of cases) {
  const code = "globalThis.__recorded.push({ self: this, box: this.closest('[data-codebox]'), ev: event })";
  const owner = makeEl({ [attr]: code }, { "[data-codebox]": codebox });
  const child = makeEl({}, { ["[" + attr + "]"]: owner });
  const ev = { target: child, isComposing: false };
  listeners.get(domEvent)(ev);
  const got = recorded.pop();
  assert.equal(got.self, owner, domEvent + ": expected this === owner");
  assert.equal(got.box, codebox, domEvent + ": expected this.closest('[data-codebox]')");
  assert.equal(got.ev, ev, domEvent + ": expected event === dispatched event");
}
`
	dir := t.TempDir()
	jsPath := filepath.Join(dir, "client.js")
	testPath := filepath.Join(dir, "check.js")
	if err := os.WriteFile(jsPath, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(testPath, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(node, testPath, jsPath).CombinedOutput(); err != nil {
		t.Fatalf("node check failed: %v\n%s", err, out)
	}
}
