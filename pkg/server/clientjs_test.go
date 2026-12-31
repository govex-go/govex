package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	goxrt "github.com/govex-go/govex/pkg/runtime"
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

	// Extend client.js check with hover events and data-gox-ignore morph protection.
	for _, want := range []string{
		`delegateHoverEvent("pointerover", "pointerenter");`,
		`delegateHoverEvent("pointerout", "pointerleave");`,
		`delegateHoverEvent("mouseover", "mouseenter");`,
		`delegateHoverEvent("mouseout", "mouseleave");`,
		`if (cur.hasAttribute && cur.hasAttribute("data-gox-ignore")) return null;`,
		`(cur.hasAttribute && cur.hasAttribute("data-gox-ignore")) ||`,
		`(next.hasAttribute && next.hasAttribute("data-gox-ignore"))`,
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

(async () => {
  const first = makeEl({ "data-gox-effect-root": "first" });
  const second = makeEl({ "data-gox-effect-root": "second" });
  let elements = [first, second];
  const calls = [];
  const liveRoot = makeEl({});
  liveRoot.querySelectorAll = (selector) => selector === "[data-gox-effect-root]" ? elements : [];
  let ws;
  const live = {
    ...sandbox,
    document: { ...sandbox.document, getElementById: (id) => id === "gox-root" ? liveRoot : null },
    WebSocket: class { constructor() { ws = this; } },
    __calls: calls,
  };
  live.window = live;
  vm.runInNewContext(fs.readFileSync(process.argv[2], "utf8"), live);
  const code = 'globalThis.__calls.push(el); return () => globalThis.__calls.push(["cleanup", el]);';
  const a = { key: "a", code, root: "first" };
  const b = { key: "b", code, root: "second" };
  const legacy = { key: "legacy", code: 'const el = "legacy"; globalThis.__calls.push(el);' };
  const mount = (effects) => ws.onmessage({ data: JSON.stringify({ type: "mount", effects }) });
  await mount([a, b, legacy]);
  assert.deepEqual(calls, [first, second, "legacy"]);
  await mount([a, b, legacy]);
  assert.equal(calls.length, 3);

  const replacement = makeEl({ "data-gox-effect-root": "second" });
  elements = [replacement];
  await mount([b, legacy]);
  assert.equal(calls.length, 6);
  assert.equal(calls[3][0], "cleanup");
  assert.equal(calls[3][1], first);
  assert.equal(calls[4][1], second);
  assert.equal(calls[5], replacement);
  await mount([]);
  assert.equal(calls[6][1], replacement);
})().catch((error) => {
  console.error(error);
  process.exitCode = 1;
});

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

// Hover events fire when relatedTarget is outside owner, and are suppressed when moving inside owner.
const hoverCases = [
  ["pointerover", "data-gox-js-pointerenter"],
  ["pointerout", "data-gox-js-pointerleave"],
  ["mouseover", "data-gox-js-mouseenter"],
  ["mouseout", "data-gox-js-mouseleave"],
];
for (const [domEvent, attr] of hoverCases) {
  const code = "globalThis.__recorded.push({ self: this, ev: event })";
  const inner = makeEl({});
  const outer = makeEl({});
  const owner = makeEl({ [attr]: code }, {});
  owner.contains = (node) => node === owner || node === inner;
  const child = makeEl({}, { ["[" + attr + "]"]: owner });

  // Transition inside owner must be suppressed.
  listeners.get(domEvent)({ target: child, relatedTarget: inner });
  assert.equal(recorded.length, 0, domEvent + ": child crossing must not fire");

  // Transition from/to outside fires with this === owner.
  const ev = { target: child, relatedTarget: outer };
  listeners.get(domEvent)(ev);
  const got = recorded.pop();
  assert.equal(got.self, owner, domEvent + ": expected this === owner");
  assert.equal(got.ev, ev, domEvent + ": expected event === dispatched event");

  // Null relatedTarget (e.g. leaving viewport) also fires.
  const evNull = { target: child, relatedTarget: null };
  listeners.get(domEvent)(evNull);
  assert.equal(recorded.pop().self, owner, domEvent + ": null relatedTarget should fire");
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

// The DevTools panel keeps its state next to updateDevTools. A copy inside applyPatch would start
// from an empty state on every patch and add another panel, listener and poll timer each time.
func TestClientJSKeepsOneDevToolsPanel(t *testing.T) {
	js := strings.ReplaceAll(string(clientJS), "\r\n", "\n")
	for _, line := range []string{"let dtState = null;", "function updateDevTools(dt) {"} {
		if n := strings.Count(js, line); n != 1 {
			t.Errorf("client.js has %q %d times, want 1", line, n)
		}
		if !strings.Contains(js, "\n  "+line) {
			t.Errorf("%q must be at the top level of client.js", line)
		}
	}
	// Once for the first message, so the panel is there before the first event, and once per patch.
	if n := strings.Count(js, "if (msg.devtools) updateDevTools(msg.devtools);"); n != 2 {
		t.Errorf("client.js updates the panel in %d places, want 2", n)
	}
	for _, want := range []string{
		`cursor: grab;`,
		`handle.addEventListener("pointerdown"`,
		`gox:devtools:pos`,
		`bindDrag(open);`,
		`bindDrag(header);`,
	} {
		if !strings.Contains(js, want) {
			t.Errorf("expected %q in client.js for draggable DevTools", want)
		}
	}
}

// govex dev copies a changed static file without a build, so the page has to load it again by itself.
func TestClientJSRefreshesStaticFilesInDev(t *testing.T) {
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
(async () => {
  const attrs = { "data-gox-static": "", "data-gox-dev": "1" };
  const root = {
    dataset: {}, getAttribute: (k) => attrs[k] ?? null, hasAttribute: (k) => k in attrs,
    setAttribute: () => {}, addEventListener: () => {}, querySelectorAll: () => [],
  };
  const own = { href: "http://localhost/site.css" };
  const other = { href: "https://fonts.example/a.css" };
  let tick, status, reloads = 0;
  const sandbox = {
    console, URL,
    setInterval: (fn) => { tick = fn; },
    fetch: async () => ({ ok: true, json: async () => status }),
    document: {
      hidden: false, getElementById: (id) => (id === "gox-root" ? root : null), querySelector: () => null,
      querySelectorAll: (sel) => (sel.includes("stylesheet") ? [own, other] : []),
    },
    CustomEvent: class {}, addEventListener: () => {}, dispatchEvent: () => {},
    location: { protocol: "http:", pathname: "/", search: "", hash: "", origin: "http://localhost", reload: () => reloads++ },
    history: { state: null },
  };
  sandbox.window = sandbox;
  vm.runInNewContext(fs.readFileSync(process.argv[2], "utf8"), sandbox);

  status = { cssEpoch: 3, changed: "public/site.css" };
  await tick();
  assert.equal(own.href, "http://localhost/site.css", "the first answer is only the starting point");
  status = { cssEpoch: 4, changed: "public/site.css, public/b.css" };
  await tick();
  assert.equal(own.href, "http://localhost/site.css?_gox_css=4");
  assert.equal(other.href, "https://fonts.example/a.css");
  await tick();
  assert.equal(reloads, 0);
  status = { cssEpoch: 5, changed: "public/logo.svg" };
  await tick();
  assert.equal(reloads, 1, "other files need a page reload");
})().catch((err) => { console.error(err); process.exit(1); });
`
	dir := t.TempDir()
	jsPath := filepath.Join(dir, "client.js")
	if err := os.WriteFile(jsPath, clientJS, 0o644); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "static.js")
	if err := os.WriteFile(file, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(node, file, jsPath).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
