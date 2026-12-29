const vscode = require("vscode");
const { spawn } = require("child_process");
const crypto = require("crypto");
const fs = require("fs");
const os = require("os");
const path = require("path");

let proc = null;
let diagCollection = null;
let nextId = 1;
const pending = new Map();
let readBuf = Buffer.alloc(0);

// Virtual document store for VS Code's native HTML and CSS language servers
const virtualContents = new Map();
const virtualChanged = new vscode.EventEmitter();
const tempJSFiles = new Set();

const SEMANTIC_TOKEN_TYPES = ["goxState", "goxDerived"];
const SEMANTIC_TOKEN_MODIFIERS = ["declaration", "readonly"];
const SEMANTIC_LEGEND = new vscode.SemanticTokensLegend(
  SEMANTIC_TOKEN_TYPES,
  SEMANTIC_TOKEN_MODIFIERS
);

function findGoxBinary() {
  const custom = vscode.workspace.getConfiguration("govex").get("binaryPath");
  if (typeof custom === "string" && custom.trim()) {
    const p = custom.trim();
    try {
      if (fs.statSync(p).isFile()) return p;
    } catch {}
  }

  const isWin = process.platform === "win32";
  const names = isWin ? ["govex.exe", "gox.exe"] : ["govex", "gox"];
  const home = os.homedir();
  const candidates = (process.env.PATH || "").split(path.delimiter).filter(Boolean);

  if (process.env.GOBIN) candidates.push(process.env.GOBIN);
  if (process.env.GOPATH) {
    for (const gp of process.env.GOPATH.split(path.delimiter).filter(Boolean)) {
      candidates.push(path.join(gp, "bin"));
    }
  }
  candidates.push(path.join(home, "go", "bin"));

  if (isWin) {
    const localApp = process.env.LOCALAPPDATA || path.join(home, "AppData", "Local");
    candidates.push(
      path.join(localApp, "govex", "bin"),
      path.join(home, "scoop", "shims")
    );
  } else {
    candidates.push(
      path.join(home, ".local", "bin"),
      "/usr/local/bin",
      "/opt/homebrew/bin",
      "/home/linuxbrew/.linuxbrew/bin",
      "/usr/bin"
    );
  }

  const seen = new Set();
  for (const name of names) {
    for (const dir of candidates) {
      if (!dir || seen.has(dir + "|" + name)) continue;
      seen.add(dir + "|" + name);
      const full = path.join(dir, name);
      try {
        if (fs.statSync(full).isFile()) return full;
      } catch {}
    }
  }
  return names[0];
}

function sendRPC(msg) {
  if (!proc || !proc.stdin || proc.stdin.destroyed) return;
  const body = Buffer.from(JSON.stringify(msg), "utf8");
  const header = Buffer.from(`Content-Length: ${body.length}\r\n\r\n`, "utf8");
  proc.stdin.write(Buffer.concat([header, body]));
}

function sendRequest(method, params) {
  const id = nextId++;
  return new Promise((resolve) => {
    const timer = setTimeout(() => {
      pending.delete(id);
      resolve(null);
    }, 6000);
    pending.set(id, (res) => {
      clearTimeout(timer);
      resolve(res);
    });
    sendRPC({ jsonrpc: "2.0", id, method, params });
  });
}

function sendNotification(method, params) {
  sendRPC({ jsonrpc: "2.0", method, params });
}

function handleData(chunk) {
  readBuf = Buffer.concat([readBuf, chunk]);
  while (true) {
    const sep = readBuf.indexOf("\r\n\r\n");
    if (sep === -1) return;
    const headerStr = readBuf.slice(0, sep).toString("utf8");
    const match = headerStr.match(/Content-Length:\s*(\d+)/i);
    if (!match) {
      readBuf = readBuf.slice(sep + 4);
      continue;
    }
    const len = parseInt(match[1], 10);
    if (readBuf.length < sep + 4 + len) return;

    const bodyStr = readBuf.slice(sep + 4, sep + 4 + len).toString("utf8");
    readBuf = readBuf.slice(sep + 4 + len);

    let msg;
    try {
      msg = JSON.parse(bodyStr);
    } catch {
      continue;
    }

    if (msg.id !== undefined && pending.has(msg.id)) {
      const cb = pending.get(msg.id);
      pending.delete(msg.id);
      cb(msg.result);
    } else if (msg.method === "textDocument/publishDiagnostics" && msg.params) {
      applyDiagnostics(msg.params.uri, msg.params.diagnostics || []);
    }
  }
}

function applyDiagnostics(uriStr, items) {
  if (!diagCollection) return;
  const uri = vscode.Uri.parse(uriStr);
  const diags = items.map((d) => {
    const start = new vscode.Position(d.range.start.line, d.range.start.character);
    const end = new vscode.Position(d.range.end.line, d.range.end.character);
    let sev = vscode.DiagnosticSeverity.Error;
    if (d.severity === 2) sev = vscode.DiagnosticSeverity.Warning;
    else if (d.severity === 3) sev = vscode.DiagnosticSeverity.Information;
    else if (d.severity === 4) sev = vscode.DiagnosticSeverity.Hint;
    const diag = new vscode.Diagnostic(new vscode.Range(start, end), d.message, sev);
    diag.code = d.code;
    diag.source = d.source || "vex";
    if (Array.isArray(d.tags) && d.tags.length > 0) {
      diag.tags = d.tags.map((t) =>
        t === 1 ? vscode.DiagnosticTag.Unnecessary : t
      );
    }
    return diag;
  });
  diagCollection.set(uri, diags);
}

function startServer() {
  const bin = findGoxBinary();
  try {
    proc = spawn(bin, ["lsp"], { stdio: ["pipe", "pipe", "ignore"] });
  } catch {
    return;
  }
  proc.on("error", () => {
    proc = null;
  });
  proc.stdout.on("data", handleData);
  sendRequest("initialize", { capabilities: {} });
}

// --- Embedded Language Zone Detection & Virtual Document Masking ---

function maskKeepRanges(text, ranges) {
  const chars = Array.from(text, (ch) => (ch === "\n" || ch === "\r" ? ch : " "));
  for (const [start, end] of ranges) {
    for (let i = start; i < end && i < text.length; i++) {
      chars[i] = text[i];
    }
  }
  return chars.join("");
}

function buildMaskedHTML(text, htmlRanges, goBlockRanges, jsRanges) {
  const chars = Array.from(text, (ch) => (ch === "\n" || ch === "\r" ? ch : " "));
  for (const [start, end] of htmlRanges) {
    for (let i = start; i < end && i < text.length; i++) {
      chars[i] = text[i];
    }
  }
  // Blank out `@js(...)` regions inside HTML attributes so HTML parser stays clean
  for (const [start, end] of jsRanges) {
    const s = Math.max(0, start - 4);
    for (let i = s; i <= end && i < text.length; i++) {
      if (chars[i] !== "\n" && chars[i] !== "\r") chars[i] = " ";
    }
  }
  // Blank out Go statements inside `@go(...)` while preserving JSX `<tag>...</tag>` lines
  for (const [start, end] of goBlockRanges) {
    let i = start;
    while (i < end && i < text.length) {
      let lineEnd = text.indexOf("\n", i);
      if (lineEnd === -1 || lineEnd > end) lineEnd = end;
      const lineStr = text.slice(i, lineEnd);
      if (!lineStr.trimStart().startsWith("<")) {
        for (let k = i; k < lineEnd; k++) {
          if (chars[k] !== "\n" && chars[k] !== "\r") chars[k] = " ";
        }
      }
      i = lineEnd + 1;
    }
  }
  return chars.join("");
}

function buildMaskedJS(text, jsRanges) {
  const chars = Array.from(text, (ch) => (ch === "\n" || ch === "\r" ? ch : " "));
  for (const [start, end] of jsRanges) {
    for (let i = start; i < end && i < text.length; i++) {
      chars[i] = text[i];
    }
    // Replace `$var` / `$err.Error()` inside JS range with same-length valid JS identifier
    const slice = text.slice(start, end);
    const dollarRe = /\$([a-zA-Z_][a-zA-Z0-9_]*(?:\.[a-zA-Z_][a-zA-Z0-9_]*)*(?:\(\))?)/g;
    let m;
    while ((m = dollarRe.exec(slice)) !== null) {
      const absStart = start + m.index;
      for (let k = 0; k < m[0].length; k++) {
        const c = m[0][k];
        chars[absStart + k] = /[a-zA-Z0-9_]/.test(c) ? c : "_";
      }
    }
    if (end < chars.length && chars[end] === " ") {
      chars[end] = ";";
    }
  }
  return chars.join("");
}

function findMatchingParen(text, openIdx) {
  let depth = 1;
  let inStr = null;
  for (let i = openIdx + 1; i < text.length; i++) {
    const ch = text[i];
    if (inStr) {
      if (ch === "\\" && inStr !== "`") {
        i++;
        continue;
      }
      if (ch === inStr) inStr = null;
      continue;
    }
    if (ch === '"' || ch === "'" || ch === "`") {
      inStr = ch;
      continue;
    }
    if (ch === "(") depth++;
    else if (ch === ")") {
      depth--;
      if (depth === 0) return i;
    }
  }
  return text.length;
}

function extractZones(text) {
  const cssRanges = [];
  const jsRanges = [];
  const goBlockRanges = [];
  const htmlRanges = [];

  // 1. @style(...)
  const styleRe = /@style\s*\(/g;
  let m;
  while ((m = styleRe.exec(text)) !== null) {
    const openIdx = m.index + m[0].length - 1;
    const closeIdx = findMatchingParen(text, openIdx);
    cssRanges.push([openIdx + 1, closeIdx]);
  }

  // 2. @js(...) and @js[Type](...)
  const jsRe = /@js(?:\[[^\]]*\])?\s*\(/g;
  while ((m = jsRe.exec(text)) !== null) {
    const openIdx = m.index + m[0].length - 1;
    const closeIdx = findMatchingParen(text, openIdx);
    jsRanges.push([openIdx + 1, closeIdx]);
  }

  // 3. @go(...) inside HTML
  const goRe = /@go\s*\(/g;
  while ((m = goRe.exec(text)) !== null) {
    const openIdx = m.index + m[0].length - 1;
    const closeIdx = findMatchingParen(text, openIdx);
    goBlockRanges.push([openIdx + 1, closeIdx]);
  }

  // 4. return (...) HTML views and app.head (...) blocks
  const retRe = /\b(?:return|head)\s*\(/g;
  while ((m = retRe.exec(text)) !== null) {
    const openIdx = m.index + m[0].length - 1;
    const closeIdx = findMatchingParen(text, openIdx);
    htmlRanges.push([openIdx + 1, closeIdx]);
  }

  return { cssRanges, jsRanges, goBlockRanges, htmlRanges };
}

function inRanges(ranges, pos) {
  for (let i = 0; i < ranges.length; i++) {
    if (pos >= ranges[i][0] && pos < ranges[i][1]) return true;
  }
  return false;
}

function buildLineStarts(text) {
  const starts = [0];
  for (let i = 0; i < text.length; i++) {
    if (text.charCodeAt(i) === 10) starts.push(i + 1);
  }
  return starts;
}

function offsetToLineCol(lineStarts, offset) {
  let lo = 0;
  let hi = lineStarts.length - 1;
  while (lo <= hi) {
    const mid = (lo + hi) >> 1;
    if (lineStarts[mid] <= offset) lo = mid + 1;
    else hi = mid - 1;
  }
  return { line: hi, col: offset - lineStarts[hi] };
}

function isJsxOpenTagStart(text, ltIdx) {
  if (ltIdx + 1 >= text.length || !/[a-zA-Z]/.test(text[ltIdx + 1])) return false;
  let k = ltIdx - 1;
  while (k >= 0 && (text[k] === " " || text[k] === "\t")) k--;
  if (k < 0) return true;
  const prev = text[k];
  if (prev === "\n" || prev === "\r" || prev === "(" || prev === "{" || prev === ">" || prev === ";" || prev === ",") {
    return true;
  }
  if (prev === ">" && k > 0 && text[k - 1] === "=") return true;
  if (k >= 5 && text.slice(k - 5, k + 1) === "return" && (k === 5 || !/[a-zA-Z0-9_]/.test(text[k - 6]))) {
    return true;
  }
  return false;
}

function collectReactiveSemanticTokens(text) {
  const { cssRanges, jsRanges, goBlockRanges, htmlRanges } = extractZones(text);
  const stateVars = new Set();
  const derivedVars = new Set();
  const declOffsets = new Map();

  // `flow` and `derived flow` declarations are reactive derived values.
  const declRe = /^[ \t]*(state|derived[ \t]+flow|derived|flow)[ \t]+([a-zA-Z_][a-zA-Z0-9_]*)\b/gm;
  let m;
  while ((m = declRe.exec(text)) !== null) {
    const kwOffset = m.index + m[0].indexOf(m[1]);
    if (inRanges(cssRanges, kwOffset) || inRanges(jsRanges, kwOffset)) continue;
    if (inRanges(htmlRanges, kwOffset) && !inRanges(goBlockRanges, kwOffset)) continue;
    const name = m[2];
    const nameOffset = m.index + m[0].length - name.length;
    if (m[1] === "state") stateVars.add(name);
    else derivedVars.add(name);
    declOffsets.set(nameOffset, m[1]);
  }

  if (stateVars.size === 0 && derivedVars.size === 0) return [];

  const lineStarts = buildLineStarts(text);
  const tokens = [];
  const pushToken = (offset, len, kind, isDecl) => {
    const { line, col } = offsetToLineCol(lineStarts, offset);
    const typeIdx = kind === "derived" ? 1 : 0;
    let modMask = isDecl ? 1 : 0;
    if (kind === "derived") modMask |= 2;
    tokens.push({ line, col, len, typeIdx, modMask });
  };

  let inHtmlTagHeader = false;
  let goJsxTagDepth = 0;
  let inGoJsxTagHeader = false;
  let jsxExprDepth = 0;

  let i = 0;
  while (i < text.length) {
    if (inRanges(cssRanges, i)) {
      i++;
      continue;
    }

    const ch = text[i];

    // Inside @js(...) / @js[T](...)
    if (inRanges(jsRanges, i)) {
      if (ch === '"' || ch === "'" || ch === "`") {
        const quote = ch;
        i++;
        while (i < text.length) {
          if (text[i] === "\\" && quote !== "`") {
            i += 2;
            continue;
          }
          if (text[i] === quote) {
            i++;
            break;
          }
          i++;
        }
        continue;
      }
      if (ch === "/" && text[i + 1] === "/") {
        const nl = text.indexOf("\n", i + 2);
        i = nl === -1 ? text.length : nl + 1;
        continue;
      }
      if (ch === "/" && text[i + 1] === "*") {
        const end = text.indexOf("*/", i + 2);
        i = end === -1 ? text.length : end + 2;
        continue;
      }
      if (ch === "$" && i + 1 < text.length && /[a-zA-Z_]/.test(text[i + 1])) {
        let j = i + 2;
        while (j < text.length && /[a-zA-Z0-9_]/.test(text[j])) j++;
        const ident = text.slice(i + 1, j);
        if (derivedVars.has(ident)) pushToken(i + 1, ident.length, "derived", false);
        else if (stateVars.has(ident)) pushToken(i + 1, ident.length, "state", false);
        i = j;
        continue;
      }
      i++;
      continue;
    }

    const inHtml = inRanges(htmlRanges, i) && !inRanges(goBlockRanges, i);
    const inMarkup =
      (inHtml && jsxExprDepth === 0) || (!inHtml && goJsxTagDepth > 0 && jsxExprDepth === 0);

    if (inMarkup) {
      const inHeader = inHtml ? inHtmlTagHeader : inGoJsxTagHeader;
      if (text.startsWith("<!--", i)) {
        const end = text.indexOf("-->", i + 4);
        i = end === -1 ? text.length : end + 3;
        continue;
      }
      if (inHeader && ch === '"') {
        i++;
        while (i < text.length) {
          if (text[i] === "\\") {
            i += 2;
            continue;
          }
          if (text[i] === '"') {
            i++;
            break;
          }
          i++;
        }
        continue;
      }
      if (ch === "{") {
        jsxExprDepth = 1;
        i++;
        continue;
      }
      if (inHeader) {
        if (ch === "/" && text[i + 1] === ">") {
          if (inHtml) {
            inHtmlTagHeader = false;
          } else {
            inGoJsxTagHeader = false;
            if (goJsxTagDepth > 0) goJsxTagDepth--;
          }
          i += 2;
          continue;
        }
        if (ch === ">") {
          if (inHtml) inHtmlTagHeader = false;
          else inGoJsxTagHeader = false;
          i++;
          continue;
        }
        i++;
        continue;
      }
      if (ch === "<") {
        if (text[i + 1] === "/" && /[a-zA-Z]/.test(text[i + 2] || "")) {
          const closeGt = text.indexOf(">", i + 2);
          if (!inHtml && goJsxTagDepth > 0) goJsxTagDepth--;
          i = closeGt === -1 ? text.length : closeGt + 1;
          continue;
        }
        if (/[a-zA-Z]/.test(text[i + 1] || "")) {
          if (inHtml) {
            inHtmlTagHeader = true;
          } else {
            inGoJsxTagHeader = true;
            goJsxTagDepth++;
          }
          i += 2;
          while (i < text.length && /[a-zA-Z0-9_.-]/.test(text[i])) i++;
          continue;
        }
      }
      i++;
      continue;
    }

    // Go code or JSX `{ ... }` expression
    if (ch === '"' || ch === "'" || ch === "`") {
      const quote = ch;
      i++;
      while (i < text.length) {
        if (text[i] === "\\" && quote !== "`") {
          i += 2;
          continue;
        }
        if (text[i] === quote) {
          i++;
          break;
        }
        i++;
      }
      continue;
    }
    if (ch === "/" && text[i + 1] === "/") {
      const nl = text.indexOf("\n", i + 2);
      i = nl === -1 ? text.length : nl + 1;
      continue;
    }
    if (ch === "/" && text[i + 1] === "*") {
      const end = text.indexOf("*/", i + 2);
      i = end === -1 ? text.length : end + 2;
      continue;
    }

    if (jsxExprDepth > 0) {
      if (ch === "{") {
        jsxExprDepth++;
        i++;
        continue;
      }
      if (ch === "}") {
        jsxExprDepth--;
        i++;
        continue;
      }
    }

    if (!inHtml && jsxExprDepth === 0 && ch === "<" && isJsxOpenTagStart(text, i)) {
      inGoJsxTagHeader = true;
      goJsxTagDepth++;
      i += 2;
      while (i < text.length && /[a-zA-Z0-9_.-]/.test(text[i])) i++;
      continue;
    }

    if (/[a-zA-Z_]/.test(ch)) {
      let j = i + 1;
      while (j < text.length && /[a-zA-Z0-9_]/.test(text[j])) j++;
      const ident = text.slice(i, j);
      const isDerived = derivedVars.has(ident);
      const isState = !isDerived && stateVars.has(ident);
      if (isDerived || isState) {
        const prevCh = i > 0 ? text[i - 1] : "";
        let nextIdx = j;
        while (nextIdx < text.length && (text[nextIdx] === " " || text[nextIdx] === "\t")) nextIdx++;
        const isStructKey = text[nextIdx] === ":" && text[nextIdx + 1] !== "=";
        if (prevCh !== "." && !isStructKey) {
          const kind = isDerived ? "derived" : "state";
          pushToken(i, ident.length, kind, declOffsets.has(i));
        }
      }
      i = j;
      continue;
    }

    i++;
  }

  return tokens;
}

function findEnclosingRange(offset, ranges) {
  for (const r of ranges) {
    if (offset >= r[0] && offset <= r[1]) return r;
  }
  return null;
}

function hasUnclosedBraceInSlice(slice) {
  let depth = 0;
  let inStr = null;
  for (let i = 0; i < slice.length; i++) {
    const ch = slice[i];
    if (inStr) {
      if (ch === "\\" && inStr !== "`") {
        i++;
        continue;
      }
      if (ch === inStr) inStr = null;
      continue;
    }
    if (ch === '"' || ch === "'" || ch === "`") {
      inStr = ch;
      continue;
    }
    if (ch === "{") depth++;
    else if (ch === "}" && depth > 0) depth--;
  }
  return depth > 0;
}

function detectCursorZone(text, offset) {
  const zones = extractZones(text);
  const { cssRanges, jsRanges, goBlockRanges, htmlRanges } = zones;

  if (findEnclosingRange(offset, cssRanges)) {
    return { zone: "css", ...zones };
  }
  if (findEnclosingRange(offset, jsRanges)) {
    return { zone: "js", ...zones };
  }

  const enclosingHTML = findEnclosingRange(offset, htmlRanges);
  if (enclosingHTML) {
    const enclosingGo = findEnclosingRange(offset, goBlockRanges);
    if (enclosingGo) {
      const goBefore = text.slice(enclosingGo[0], offset);
      // Inside a JSX element `<tag ...>` within `@go(...)`
      const lastLt = goBefore.lastIndexOf("<");
      const lastGt = goBefore.lastIndexOf(">");
      if (lastLt > lastGt) {
        return { zone: "html", ...zones };
      }
      // Inside a JSX line `{expr}` interpolation vs Go statement
      const lineStart = text.lastIndexOf("\n", offset - 1) + 1;
      const lineBefore = text.slice(lineStart, offset);
      if (lineBefore.trimStart().startsWith("<")) {
        if (hasUnclosedBraceInSlice(lineBefore)) {
          return { zone: "go", ...zones };
        }
        return { zone: "html", ...zones };
      }
      return { zone: "go", ...zones };
    }

    // Slice ONLY from the start of the enclosing `return (` HTML block, not file offset 0!
    const htmlBefore = text.slice(enclosingHTML[0], offset);
    if (hasUnclosedBraceInSlice(htmlBefore)) {
      return { zone: "go", ...zones };
    }
    return { zone: "html", ...zones };
  }

  return { zone: "go", ...zones };
}

async function openVirtualDoc(doc, ext, langId, maskedText) {
  const vUri = vscode.Uri.parse(
    `gox-embedded://${ext}/${encodeURIComponent(doc.uri.path)}.${ext}`
  );
  virtualContents.set(vUri.toString(), maskedText);
  virtualChanged.fire(vUri);
  let vDoc = await vscode.workspace.openTextDocument(vUri);
  if (vDoc.languageId !== langId) {
    vDoc = await vscode.languages.setTextDocumentLanguage(vDoc, langId);
  }
  return vDoc.uri;
}

async function forwardVirtualCompletion(doc, pos, ext, langId, maskedText, triggerChar) {
  try {
    const targetUri = await openVirtualDoc(doc, ext, langId, maskedText);
    const res = await vscode.commands.executeCommand(
      "vscode.executeCompletionItemProvider",
      targetUri,
      pos,
      triggerChar
    );
    if (!res) return [];
    return Array.isArray(res) ? res : res.items || [];
  } catch {
    return [];
  }
}

async function forwardVirtualHover(doc, pos, ext, langId, maskedText) {
  try {
    const targetUri = await openVirtualDoc(doc, ext, langId, maskedText);
    const res = await vscode.commands.executeCommand(
      "vscode.executeHoverProvider",
      targetUri,
      pos
    );
    if (Array.isArray(res) && res.length > 0) return res[0];
    return null;
  } catch {
    return null;
  }
}

// TypeScript's JS language server (`tsserver`) requires a real `file://` URI on disk
async function openSyncedTempJS(doc, jsText) {
  const tmpDir = path.join(os.tmpdir(), "gox-lsp-js");
  fs.mkdirSync(tmpDir, { recursive: true });
  const hash = crypto.createHash("sha1").update(doc.uri.path).digest("hex").slice(0, 12);
  const tmpPath = path.join(tmpDir, `${hash}.js`);
  const jsUri = vscode.Uri.file(tmpPath);

  const existing = vscode.workspace.textDocuments.find(
    (d) => d.uri.fsPath === tmpPath
  );
  fs.writeFileSync(tmpPath, jsText, "utf8");
  tempJSFiles.add(tmpPath);

  if (existing && existing.getText() !== jsText) {
    await new Promise((resolve) => {
      const timer = setTimeout(() => {
        disp.dispose();
        resolve();
      }, 150);
      const disp = vscode.workspace.onDidChangeTextDocument((ev) => {
        if (ev.document.uri.fsPath === tmpPath) {
          clearTimeout(timer);
          disp.dispose();
          resolve();
        }
      });
    });
  } else {
    await vscode.workspace.openTextDocument(jsUri);
  }
  return jsUri;
}

async function forwardJSCompletion(doc, pos, jsRanges, triggerChar) {
  try {
    const jsText = buildMaskedJS(doc.getText(), jsRanges);
    const jsUri = await openSyncedTempJS(doc, jsText);
    const res = await vscode.commands.executeCommand(
      "vscode.executeCompletionItemProvider",
      jsUri,
      pos,
      triggerChar
    );
    if (!res) return [];
    return Array.isArray(res) ? res : res.items || [];
  } catch {
    return [];
  }
}

async function forwardJSHover(doc, pos, jsRanges) {
  try {
    const jsText = buildMaskedJS(doc.getText(), jsRanges);
    const jsUri = await openSyncedTempJS(doc, jsText);
    const res = await vscode.commands.executeCommand(
      "vscode.executeHoverProvider",
      jsUri,
      pos
    );
    if (Array.isArray(res) && res.length > 0) return res[0];
    return null;
  } catch {
    return null;
  }
}

// --- Built-in Fallbacks for Instant Web/DOM JS & HTML/GoX Completions + Hovers ---

const JS_MEMBERS = {
  console: [
    ["log", "console.log(...data)", "Prints a message to the browser console"],
    ["error", "console.error(...data)", "Prints an error message to the browser console"],
    ["warn", "console.warn(...data)", "Prints a warning message to the browser console"],
    ["info", "console.info(...data)", "Prints an informational message to the browser console"],
    ["table", "console.table(data)", "Displays tabular data as a table"],
    ["clear", "console.clear()", "Clears the console"],
  ],
  window: [
    ["alert", "window.alert(message)", "Displays an alert dialog with a message"],
    ["prompt", "window.prompt(message, defaultVal)", "Prompts the user for text input"],
    ["confirm", "window.confirm(message)", "Displays a modal OK/Cancel confirmation dialog"],
    ["scrollTo", "window.scrollTo(x, y)", "Scrolls to a particular set of coordinates in the document"],
    ["location", "window.location: Location", "Current URL Location object"],
    ["localStorage", "window.localStorage: Storage", "Persistent key/value browser storage"],
    ["sessionStorage", "window.sessionStorage: Storage", "Per-tab session key/value storage"],
    ["navigator", "window.navigator: Navigator", "Browser Navigator API (clipboard, userAgent, etc.)"],
    ["document", "window.document: Document", "DOM Document reference"],
    ["setTimeout", "window.setTimeout(fn, delayMs)", "Schedules a callback after a delay"],
    ["setInterval", "window.setInterval(fn, intervalMs)", "Repeats a callback every intervalMs"],
    ["fetch", "window.fetch(input, init)", "Starts an async network request returning a Promise<Response>"],
  ],
  document: [
    ["body", "document.body: HTMLElement", "The <body> element of the current document"],
    ["head", "document.head: HTMLHeadElement", "The <head> element of the current document"],
    ["title", "document.title: string", "Gets or sets the current document title"],
    ["querySelector", "document.querySelector(selector)", "Returns the first Element matching a CSS selector"],
    ["querySelectorAll", "document.querySelectorAll(selector)", "Returns all Elements matching a CSS selector"],
    ["getElementById", "document.getElementById(id)", "Returns an Element by its id attribute"],
    ["createElement", "document.createElement(tagName)", "Creates an HTML element specified by tagName"],
    ["documentElement", "document.documentElement: HTMLElement", "Root <html> element"],
  ],
  "document.body": [
    ["classList", "Element.classList: DOMTokenList", "Manipulate CSS classes (toggle, add, remove)"],
    ["style", "HTMLElement.style: CSSStyleDeclaration", "Inline style properties of <body>"],
    ["innerHTML", "Element.innerHTML: string", "HTML markup inside <body>"],
  ],
  classList: [
    ["add", "classList.add(...tokens)", "Adds CSS classes to the element"],
    ["remove", "classList.remove(...tokens)", "Removes CSS classes from the element"],
    ["toggle", "classList.toggle(token, force?)", "Toggles a CSS class on/off"],
    ["contains", "classList.contains(token)", "Returns true if class is present"],
    ["replace", "classList.replace(oldToken, newToken)", "Replaces an existing class with a new one"],
  ],
  navigator: [
    ["clipboard", "navigator.clipboard: Clipboard", "System clipboard API (writeText, readText)"],
    ["userAgent", "navigator.userAgent: string", "Browser user-agent string"],
    ["language", "navigator.language: string", "Preferred user language"],
    ["share", "navigator.share(data)", "Invokes the native Web Share dialog"],
  ],
  clipboard: [
    ["writeText", "navigator.clipboard.writeText(text)", "Copies text to the system clipboard (returns Promise<void>)"],
    ["readText", "navigator.clipboard.readText()", "Reads text from the system clipboard (returns Promise<string>)"],
  ],
  localStorage: [
    ["getItem", "localStorage.getItem(key)", "Reads a value by key (or null)"],
    ["setItem", "localStorage.setItem(key, value)", "Stores a key/value pair"],
    ["removeItem", "localStorage.removeItem(key)", "Removes a key from storage"],
    ["clear", "localStorage.clear()", "Clears all stored keys"],
  ],
  JSON: [
    ["stringify", "JSON.stringify(value)", "Serializes a JS value to a JSON string"],
    ["parse", "JSON.parse(text)", "Parses a JSON string into a JS value"],
  ],
  Math: [
    ["floor", "Math.floor(x)", "Rounds down to nearest integer"],
    ["ceil", "Math.ceil(x)", "Rounds up to nearest integer"],
    ["round", "Math.round(x)", "Rounds to nearest integer"],
    ["max", "Math.max(...values)", "Returns the largest of the given numbers"],
    ["min", "Math.min(...values)", "Returns the smallest of the given numbers"],
    ["random", "Math.random()", "Pseudo-random float in [0, 1)"],
  ],
};
JS_MEMBERS.sessionStorage = JS_MEMBERS.localStorage;

const JS_GLOBALS = [
  ["window", "Window", "Global browser Window object", vscode.CompletionItemKind.Variable],
  ["document", "Document", "Global DOM Document object", vscode.CompletionItemKind.Variable],
  ["navigator", "Navigator", "Browser Navigator API", vscode.CompletionItemKind.Variable],
  ["console", "Console", "Browser debugging console", vscode.CompletionItemKind.Variable],
  ["localStorage", "Storage", "Persistent browser Storage", vscode.CompletionItemKind.Variable],
  ["sessionStorage", "Storage", "Session browser Storage", vscode.CompletionItemKind.Variable],
  ["fetch", "fetch(input, init)", "Browser Fetch API", vscode.CompletionItemKind.Function],
  ["JSON", "JSON", "JSON parse/stringify utilities", vscode.CompletionItemKind.Module],
  ["Math", "Math", "Built-in Math utilities", vscode.CompletionItemKind.Module],
];

function extractGoVarsForJS(text) {
  const vars = new Set();
  const stateRe = /^\s*(?:state|derived)\s+([a-zA-Z_][a-zA-Z0-9_]*)/gm;
  const declRe = /^\s*([a-zA-Z_][a-zA-Z0-9_]*)\s*:=/gm;
  let m;
  while ((m = stateRe.exec(text)) !== null) vars.add(m[1]);
  while ((m = declRe.exec(text)) !== null) vars.add(m[1]);
  return Array.from(vars);
}

function provideFallbackJSCompletions(doc, pos) {
  const before = doc.lineAt(pos.line).text.slice(0, pos.character);
  // 1. Injected Go `$var`
  if (/\$$/.test(before) || /\$[a-zA-Z0-9_]*$/.test(before)) {
    return extractGoVarsForJS(doc.getText()).map((v) => {
      const ci = new vscode.CompletionItem("$" + v, vscode.CompletionItemKind.Variable);
      ci.detail = "Go variable injected across Go ↔ JS boundary";
      ci.insertText = before.endsWith("$") ? v : "$" + v;
      return ci;
    });
  }

  // 2. Member access chain (`console.`, `window.`, `document.body.`, `navigator.clipboard.`, `.classList.`)
  const chainMatch = before.match(/([a-zA-Z_][a-zA-Z0-9_]*(?:\.[a-zA-Z_][a-zA-Z0-9_]*)*)\.([a-zA-Z0-9_]*)$/);
  if (chainMatch) {
    const chain = chainMatch[1];
    const parts = chain.split(".");
    const last = parts[parts.length - 1];
    const entries = JS_MEMBERS[chain] || JS_MEMBERS[last];
    if (entries) {
      return entries.map(([name, detail, desc]) => {
        const isFn = detail.includes("(");
        const ci = new vscode.CompletionItem(
          name,
          isFn ? vscode.CompletionItemKind.Method : vscode.CompletionItemKind.Property
        );
        ci.detail = detail;
        ci.documentation = new vscode.MarkdownString(desc);
        return ci;
      });
    }
  }

  // 3. Top-level globals + `$var`
  const items = JS_GLOBALS.map(([name, detail, desc, kind]) => {
    const ci = new vscode.CompletionItem(name, kind);
    ci.detail = detail;
    ci.documentation = new vscode.MarkdownString(desc);
    return ci;
  });
  for (const v of extractGoVarsForJS(doc.getText())) {
    const ci = new vscode.CompletionItem("$" + v, vscode.CompletionItemKind.Variable);
    ci.detail = "Inject Go variable " + v;
    items.push(ci);
  }
  return items;
}

function provideFallbackJSHover(doc, pos) {
  const range = doc.getWordRangeAtPosition(pos, /[a-zA-Z_][a-zA-Z0-9_$.]*/);
  if (!range) return null;
  const word = doc.getText(range);
  if (word.startsWith("$")) {
    return new vscode.Hover(
      new vscode.MarkdownString(`**GoVex Bridge Variable** \`${word}\`\n\nSerialized as JSON from Go to the browser inside \`@js(...)\`.`)
    );
  }
  const parts = word.split(".");
  const last = parts[parts.length - 1];
  for (const entries of Object.values(JS_MEMBERS)) {
    for (const [name, detail, desc] of entries) {
      if (name === last || detail.startsWith(word)) {
        return new vscode.Hover(new vscode.MarkdownString(`\`\`\`ts\n${detail}\n\`\`\`\n${desc}`));
      }
    }
  }
  for (const [name, detail, desc] of JS_GLOBALS) {
    if (name === last) {
      return new vscode.Hover(new vscode.MarkdownString(`\`\`\`ts\n${detail}\n\`\`\`\n${desc}`));
    }
  }
  return null;
}

const HTML_SELF_CLOSING = new Set(["input", "img", "br", "hr", "meta", "link"]);
const HTML_TAGS = [
  ["div", "Generic block container"],
  ["span", "Inline text container"],
  ["main", "Main page content"],
  ["section", "Thematic section"],
  ["header", "Introductory / top bar container"],
  ["footer", "Footer container"],
  ["nav", "Navigation links container"],
  ["h1", "Top-level heading"],
  ["h2", "Section heading"],
  ["h3", "Subsection heading"],
  ["p", "Paragraph"],
  ["a", "Hyperlink"],
  ["button", "Clickable button"],
  ["form", "Interactive form"],
  ["input", "Form input control"],
  ["textarea", "Multi-line text input"],
  ["label", "Form label"],
  ["ul", "Unordered list"],
  ["ol", "Ordered list"],
  ["li", "List item"],
  ["img", "Image element"],
  ["table", "Data table"],
];

const HTML_ATTRS = [
  ["class", `class="$0"`, "CSS class list"],
  ["id", `id="$0"`, "Unique element identifier"],
  ["style", `style={$0}`, "GoX typed style (`styles.Style`) or inline CSS string"],
  ["bind", `bind={$0}`, "GoX buffered two-way state binding (`state x = ...`)"],
  ["onClick", `onClick={$0}`, "Go handler or client-only `@js(...)` click action"],
  ["onSubmit", `onSubmit={$0}`, "Go form submit handler"],
  ["onChange", `onChange={$0}`, "Change event handler"],
  ["onInput", `onInput={$0}`, "Input event handler"],
  ["placeholder", `placeholder="$0"`, "Input placeholder text"],
  ["type", `type="$0"`, "Input or button type (`text`, `submit`, `button`, `checkbox`)"],
  ["href", `href="$0"`, "Link destination URL"],
  ["disabled", `disabled`, "Disables interactive element"],
  ["key", `key={$0}`, "Explicit child component reconciliation key"],
];

function provideFallbackHTMLCompletions(doc, pos) {
  const line = doc.lineAt(pos.line).text.slice(0, pos.character);

  // Inside `<tag ...` attribute position
  const lastLt = line.lastIndexOf("<");
  const lastGt = line.lastIndexOf(">");
  if (lastLt > lastGt) {
    const tagSlice = line.slice(lastLt + 1);
    if (/\s/.test(tagSlice)) {
      return HTML_ATTRS.map(([name, snippet, desc]) => {
        const ci = new vscode.CompletionItem(name, vscode.CompletionItemKind.Property);
        ci.detail = desc;
        ci.insertText = new vscode.SnippetString(snippet);
        return ci;
      });
    }
    // Typing tag name right after `<`
    return HTML_TAGS.map(([tag, desc]) => {
      const ci = new vscode.CompletionItem(tag, vscode.CompletionItemKind.Keyword);
      ci.detail = desc;
      const snip = HTML_SELF_CLOSING.has(tag) ? `${tag} $0 />` : `${tag}>$0</${tag}>`;
      ci.insertText = new vscode.SnippetString(snip);
      return ci;
    });
  }

  // Inside HTML body (e.g. blank line or `@`): offer common HTML tags + GoX directives
  return HTML_TAGS.map(([tag, desc]) => {
    const ci = new vscode.CompletionItem(tag, vscode.CompletionItemKind.Snippet);
    ci.detail = `<${tag}> — ${desc}`;
    const snip = HTML_SELF_CLOSING.has(tag) ? `<${tag} $0 />` : `<${tag}>$0</${tag}>`;
    ci.insertText = new vscode.SnippetString(snip);
    return ci;
  });
}

function provideFallbackHTMLHover(doc, pos) {
  const range = doc.getWordRangeAtPosition(pos, /[a-zA-Z0-9_-]+/);
  if (!range) return null;
  const word = doc.getText(range);
  for (const [attr, _snip, desc] of HTML_ATTRS) {
    if (attr === word) {
      return new vscode.Hover(new vscode.MarkdownString(`**Attribute** \`${attr}\`\n\n${desc}`));
    }
  }
  for (const [tag, desc] of HTML_TAGS) {
    if (tag === word) {
      return new vscode.Hover(new vscode.MarkdownString(`**HTML Element** \`<${tag}>\`\n\n${desc}`));
    }
  }
  return null;
}

function mergeDedupItems(primary, fallback) {
  const seen = new Set();
  const out = [];
  for (const list of [primary, fallback]) {
    for (const it of list) {
      const key = typeof it.label === "string" ? it.label : it.label && it.label.label;
      if (!key || seen.has(key)) continue;
      seen.add(key);
      out.push(it);
    }
  }
  return out;
}

const lspKindMap = {
  1: vscode.CompletionItemKind.Text,
  2: vscode.CompletionItemKind.Method,
  3: vscode.CompletionItemKind.Function,
  4: vscode.CompletionItemKind.Constructor,
  5: vscode.CompletionItemKind.Field,
  6: vscode.CompletionItemKind.Variable,
  7: vscode.CompletionItemKind.Class,
  8: vscode.CompletionItemKind.Interface,
  9: vscode.CompletionItemKind.Module,
  10: vscode.CompletionItemKind.Property,
  11: vscode.CompletionItemKind.Unit,
  12: vscode.CompletionItemKind.Value,
  13: vscode.CompletionItemKind.Enum,
  14: vscode.CompletionItemKind.Keyword,
  15: vscode.CompletionItemKind.Snippet,
  16: vscode.CompletionItemKind.Color,
  17: vscode.CompletionItemKind.File,
  18: vscode.CompletionItemKind.Reference,
  20: vscode.CompletionItemKind.EnumMember,
  21: vscode.CompletionItemKind.Constant,
  22: vscode.CompletionItemKind.Struct,
  24: vscode.CompletionItemKind.Operator,
  25: vscode.CompletionItemKind.TypeParameter,
};

function toVSCodeCompletionItem(it) {
  const ci = new vscode.CompletionItem(it.label);
  ci.detail = it.detail;
  if (it.documentation) {
    ci.documentation = new vscode.MarkdownString(it.documentation);
  }
  if (it.filterText) ci.filterText = it.filterText;
  if (it.sortText) ci.sortText = it.sortText;
  if (it.insertText) {
    ci.insertText =
      it.insertTextFormat === 2
        ? new vscode.SnippetString(it.insertText)
        : it.insertText;
  }
  if (it.kind && lspKindMap[it.kind] !== undefined) {
    ci.kind = lspKindMap[it.kind];
  }
  if (Array.isArray(it.additionalTextEdits) && it.additionalTextEdits.length > 0) {
    ci.additionalTextEdits = it.additionalTextEdits
      .filter((e) => e && e.range && e.range.start && e.range.end && typeof e.newText === "string")
      .map(
        (e) =>
          new vscode.TextEdit(
            new vscode.Range(
              new vscode.Position(e.range.start.line, e.range.start.character),
              new vscode.Position(e.range.end.line, e.range.end.character)
            ),
            e.newText
          )
      );
  }
  return ci;
}

function activate(context) {
  diagCollection = vscode.languages.createDiagnosticCollection("gox");
  context.subscriptions.push(diagCollection);

  // Register virtual document provider for native HTML and CSS completion/hover forwarding
  context.subscriptions.push(
    vscode.workspace.registerTextDocumentContentProvider("gox-embedded", {
      onDidChange: virtualChanged.event,
      provideTextDocumentContent(uri) {
        return virtualContents.get(uri.toString()) || "";
      },
    })
  );

  startServer();

  context.subscriptions.push(
    vscode.languages.registerDocumentFormattingEditProvider(["gox", "gox-mod"], {
      async provideDocumentFormattingEdits(doc, _options, token) {
        if (!proc) return [];
        const version = doc.version;
        const text = doc.getText();
        const result = await sendRequest("textDocument/formatting", {
          textDocument: { uri: doc.uri.toString() },
          options: { tabSize: 4, insertSpaces: true },
        });
        if (
          !Array.isArray(result) ||
          (token && token.isCancellationRequested) ||
          doc.version !== version ||
          doc.getText() !== text
        ) {
          return [];
        }
        return result
          .filter((e) => e && e.range && typeof e.newText === "string")
          .map(
            (e) =>
              new vscode.TextEdit(
                new vscode.Range(
                  new vscode.Position(e.range.start.line, e.range.start.character),
                  new vscode.Position(e.range.end.line, e.range.end.character)
                ),
                e.newText
              )
          );
      },
    })
  );

  const isGoxDoc = (doc) =>
    doc && (doc.languageId === "gox" || doc.languageId === "gox-mod");

  const syncOpen = (doc) => {
    if (!isGoxDoc(doc)) return;
    sendNotification("textDocument/didOpen", {
      textDocument: { uri: doc.uri.toString(), text: doc.getText() },
    });
  };

  vscode.workspace.textDocuments.forEach(syncOpen);

  context.subscriptions.push(
    vscode.languages.registerDocumentSemanticTokensProvider(
      { language: "gox" },
      {
        provideDocumentSemanticTokens(doc) {
          const builder = new vscode.SemanticTokensBuilder(SEMANTIC_LEGEND);
          for (const tok of collectReactiveSemanticTokens(doc.getText())) {
            builder.push(tok.line, tok.col, tok.len, tok.typeIdx, tok.modMask);
          }
          return builder.build();
        },
      },
      SEMANTIC_LEGEND
    ),
    vscode.workspace.onDidOpenTextDocument(syncOpen),
    vscode.workspace.onDidChangeTextDocument((ev) => {
      if (!isGoxDoc(ev.document)) return;
      sendNotification("textDocument/didChange", {
        textDocument: { uri: ev.document.uri.toString(), version: ev.document.version },
        contentChanges: [{ text: ev.document.getText() }],
      });
    }),
    vscode.workspace.onDidSaveTextDocument((doc) => {
      if (!isGoxDoc(doc)) return;
      sendNotification("textDocument/didSave", {
        textDocument: { uri: doc.uri.toString() },
      });
    }),
    vscode.languages.registerCompletionItemProvider(
      ["gox", "gox-mod"],
      {
        async provideCompletionItems(doc, pos, _token, ctx) {
          const text = doc.getText();
          const offset = doc.offsetAt(pos);
          const triggerChar = ctx ? ctx.triggerCharacter : undefined;
          const info = detectCursorZone(text, offset);
          const { zone, cssRanges, jsRanges, goBlockRanges, htmlRanges } = info;

          const results = [];
          const curLine = doc.lineAt(pos.line).text.slice(0, pos.character);
          const lastLt = curLine.lastIndexOf("<");
          const lastGt = curLine.lastIndexOf(">");
          const inJSXOpenTag = zone === "html" && lastLt > lastGt;
          const tagSlice = inJSXOpenTag ? curLine.slice(lastLt + 1) : "";
          const isQualifiedTag = inJSXOpenTag && !/\s/.test(tagSlice) && tagSlice.includes(".");

          if (zone === "css") {
            const masked = maskKeepRanges(text, cssRanges);
            results.push(
              ...(await forwardVirtualCompletion(doc, pos, "css", "css", masked, triggerChar))
            );
          } else if (zone === "js") {
            const tsItems = await forwardJSCompletion(doc, pos, jsRanges, triggerChar);
            const fbItems = provideFallbackJSCompletions(doc, pos);
            results.push(...mergeDedupItems(tsItems, fbItems));
          } else if (zone === "html" && !isQualifiedTag) {
            const masked = buildMaskedHTML(text, htmlRanges, goBlockRanges, jsRanges);
            const htmlItems = await forwardVirtualCompletion(doc, pos, "html", "html", masked, triggerChar);
            const fbItems = provideFallbackHTMLCompletions(doc, pos);
            results.push(...mergeDedupItems(htmlItems, fbItems));
          }

          // Query `gox lsp` (proxies `gopls` for Go zone + GoX directives/from-imports/JSX component tags)
          if (zone === "go" || inJSXOpenTag || curLine.includes("@")) {
            const res = await sendRequest("textDocument/completion", {
              textDocument: { uri: doc.uri.toString() },
              position: { line: pos.line, character: pos.character },
            });
            if (res && Array.isArray(res.items)) {
              const lspItems = res.items.map(toVSCodeCompletionItem);
              if (isQualifiedTag) {
                return lspItems;
              }
              return mergeDedupItems(lspItems, results);
            }
          }

          return results;
        },
      },
      "@",
      '"',
      "{",
      ".",
      "<",
      " ",
      ":",
      "$"
    ),
    vscode.languages.registerHoverProvider(["gox", "gox-mod"], {
      async provideHover(doc, pos) {
        const text = doc.getText();
        const offset = doc.offsetAt(pos);
        const { zone, cssRanges, jsRanges, goBlockRanges, htmlRanges } = detectCursorZone(
          text,
          offset
        );

        if (zone === "css") {
          return forwardVirtualHover(doc, pos, "css", "css", maskKeepRanges(text, cssRanges));
        }
        if (zone === "html") {
          const lspHover = await sendRequest("textDocument/hover", {
            textDocument: { uri: doc.uri.toString() },
            position: { line: pos.line, character: pos.character },
          });
          if (lspHover && lspHover.contents) {
            const md = typeof lspHover.contents === "string" ? lspHover.contents : lspHover.contents.value || "";
            if (md) return new vscode.Hover(new vscode.MarkdownString(md));
          }
          return (
            (await forwardVirtualHover(
              doc,
              pos,
              "html",
              "html",
              buildMaskedHTML(text, htmlRanges, goBlockRanges, jsRanges)
            )) || provideFallbackHTMLHover(doc, pos)
          );
        }
        if (zone === "js") {
          return (await forwardJSHover(doc, pos, jsRanges)) || provideFallbackJSHover(doc, pos);
        }

        const res = await sendRequest("textDocument/hover", {
          textDocument: { uri: doc.uri.toString() },
          position: { line: pos.line, character: pos.character },
        });
        if (!res || !res.contents) return null;
        let md = "";
        if (typeof res.contents === "string") {
          md = res.contents;
        } else if (res.contents.value) {
          md = res.contents.value;
        } else if (Array.isArray(res.contents)) {
          md = res.contents
            .map((c) => (typeof c === "string" ? c : c.value || ""))
            .join("\n\n");
        }
        if (!md) return null;
        return new vscode.Hover(new vscode.MarkdownString(md));
      },
    }),
    vscode.languages.registerDefinitionProvider(["gox", "gox-mod"], {
      async provideDefinition(doc, pos) {
        const res = await sendRequest("textDocument/definition", {
          textDocument: { uri: doc.uri.toString() },
          position: { line: pos.line, character: pos.character },
        });
        if (!res) return null;
        const locs = Array.isArray(res) ? res : [res];
        return locs
          .filter((l) => l && l.uri && l.range)
          .map(
            (l) =>
              new vscode.Location(
                vscode.Uri.parse(l.uri),
                new vscode.Range(
                  new vscode.Position(l.range.start.line, l.range.start.character),
                  new vscode.Position(l.range.end.line, l.range.end.character)
                )
              )
          );
      },
    })
  );
}

function deactivate() {
  if (proc) {
    sendNotification("exit", {});
    proc.kill();
    proc = null;
  }
  for (const tmp of tempJSFiles) {
    try {
      fs.unlinkSync(tmp);
    } catch {}
  }
  tempJSFiles.clear();
}

module.exports = { activate, deactivate, detectCursorZone, extractZones, collectReactiveSemanticTokens };
