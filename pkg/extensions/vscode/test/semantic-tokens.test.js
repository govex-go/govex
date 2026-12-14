// Regression test: flow declarations must produce reactive semantic tokens.
// Run with: node --test pkg/extensions/vscode/test/semantic-tokens.test.js
const test = require("node:test");
const assert = require("node:assert/strict");
const Module = require("node:module");

// extension.js requires the "vscode" host API, which only exists inside VS Code.
// Module-load time only needs constructors (EventEmitter, SemanticTokensLegend, ...).
const vscodeStub = new Proxy({}, {
  get: (target, name) => {
    if (!(name in target)) {
      target[name] = class {
        constructor() {}
      };
    }
    return target[name];
  },
});
const originalLoad = Module._load;
Module._load = function (request, ...rest) {
  if (request === "vscode") return vscodeStub;
  return originalLoad.call(this, request, ...rest);
};
const { collectReactiveSemanticTokens } = require("../extension.js");
Module._load = originalLoad;

test("flow and derived flow declarations produce declaration tokens", () => {
  const src = [
    "component Cart {",
    "  flow cart = store.Cart",
    "  derived flow count = store.CartCount",
    "}",
    "",
  ].join("\n");

  const declTokens = collectReactiveSemanticTokens(src)
    .filter((t) => (t.modMask & 1) === 1)
    .map((t) => ({ line: t.line, col: t.col, len: t.len, typeIdx: t.typeIdx }));

  assert.deepStrictEqual(
    declTokens,
    [
      { line: 1, col: 7, len: 4, typeIdx: 1 },
      { line: 2, col: 15, len: 5, typeIdx: 1 },
    ],
    "flow declarations should produce semantic tokens"
  );
});
