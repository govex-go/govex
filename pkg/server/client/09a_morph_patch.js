  // Lightweight DOM morphing (preserves focus & unchanged nodes).
  // Patch nodes are parsed as <template> content, so SVG children are created
  // in the SVG namespace with case-correct attributes (viewBox,
  // preserveAspectRatio) — template parsing already does the createElementNS
  // work, and cloning those nodes preserves the namespace on insertion.
  function morphRoot(container, html) {
    const tpl = document.createElement("template");
    tpl.innerHTML = html.trim();
    morphChildren(container, tpl.content);
  }

  // Changes only the elements a patch touches, so a small change to a large page is
  // quick. Returns false when that is not safe, and then the whole page is compared.
  //
  // The HTML on screen is read once to find the smallest element around each change. An
  // element is used only if the tags and the number of children on the way to it match
  // the document, because browsers repair HTML and scripts add elements.
  function morphChanged(html, parts) {
    // The changes: [from, to) of the old page became [newFrom, newTo) of the new one.
    const edits = [];
    let old = 0;
    let now = 0;
    for (const p of parts) {
      const text = typeof p === "string";
      if (text || p[0] !== old) {
        const last = edits[edits.length - 1];
        if (!last || last.to !== old || last.newTo !== now) edits.push({ from: old, to: old, newFrom: now, newTo: now });
      }
      if (text) {
        now += p.length;
        edits[edits.length - 1].newTo = now;
      } else {
        if (p[0] < old) return false;
        if (p[0] !== old) edits[edits.length - 1].to = p[0];
        old = p[1];
        now += p[1] - p[0];
      }
    }
    if (old < shownHTML.length) {
      const last = edits[edits.length - 1];
      if (last && last.to === old && last.newTo === now) last.to = shownHTML.length;
      else edits.push({ from: old, to: shownHTML.length, newFrom: now, newTo: now });
    }

    // Where a position of the old page is in the new one. An edit at exactly this position
    // counts for the start of an element and not for its end.
    const moved = (pos, end) => {
      let lo = 0;
      let hi = edits.length;
      while (lo < hi) {
        const mid = (lo + hi) >> 1;
        if (end ? edits[mid].to < pos : edits[mid].to <= pos) lo = mid + 1;
        else hi = mid;
      }
      return lo ? pos + edits[lo - 1].newTo - edits[lo - 1].to : pos;
    };
    const found = elementsAround(shownHTML, edits, (from, to) => html.slice(moved(from), moved(to, true)));
    if (!found) return false;
    const tagJobs = [];
    for (const el of found.tags) {
      const cur = locate(el);
      if (!cur || el.changes.some(([name, , had]) => had !== cur.hasAttribute(name))) return false;
      tagJobs.push([cur, el.changes]);
    }
    const jobs = [];
    for (const el of found.elements) {
      const cur = locate(el);
      if (!cur) return false;
      const svg = cur.namespaceURI === "http://www.w3.org/2000/svg" && cur.localName !== "svg";
      const tpl = document.createElement("template");
      const part = html.slice(moved(el.from), moved(el.to, true));
      tpl.innerHTML = svg ? `<svg>${part}</svg>` : part;
      const box = svg ? tpl.content.firstChild : tpl.content;
      const next = box && box.firstChild;
      if (!next || tpl.content.childNodes.length !== 1 || box.childNodes.length !== 1 || next.nodeName !== cur.nodeName || childKey(next) !== childKey(cur)) return false;
      jobs.push([cur, next]);
    }
    for (const [cur, changes] of tagJobs) {
      for (const [name, value] of changes) {
        if (value === null) cur.removeAttribute(name);
        else cur.setAttribute(name, value);
      }
    }
    for (const [cur, next] of jobs) morphNode(cur, next);

    syncFields("input, textarea, select");
    return true;
  }

  // A field can need its value back although its HTML stayed the same, for example
  // when a handler clears the text that was just typed.
  function syncFields(selector) {
    for (const el of root.querySelectorAll(selector)) {
      if (instanceOf(el)) continue;
      const next = el.cloneNode(true);
      if (el.__goxServerVal !== undefined) {
        if (el.tagName === "TEXTAREA" && !el.hasAttribute("value")) next.textContent = el.__goxServerVal;
        else if (el.hasAttribute("value") || el.__goxServerVal !== "") next.setAttribute("value", el.__goxServerVal);
      }
      morphNode(el, next);
    }
  }

  const VOID = /^(area|base|br|col|embed|hr|img|input|link|meta|source|track|wbr)$/;

  // Elements whose attributes also change what they hold or do.
  const NOT_BY_TAG = /^(input|textarea|select|option|script|style|template)$/;

  // Reads the attributes of a start tag, or null when the HTML parser should do it.
  function readTag(text, tag) {
    const start = /^<[a-zA-Z][^\s/>]*/.exec(text);
    if (!start || start[0].slice(1).toLowerCase() !== tag || text.includes("&")) return null;
    const attrs = new Map();
    const next = /\s+([a-zA-Z][\w.-]*)(?:="([^"]*)")?|\s*\/?>$/y;
    next.lastIndex = start[0].length;
    while (next.lastIndex < text.length) {
      const m = next.exec(text);
      if (!m) return null;
      if (m[1] === undefined) break;
      if (attrs.has(m[1])) return null;
      attrs.set(m[1], m[2] || "");
    }
    return next.lastIndex === text.length ? attrs : null;
  }

  // The attributes that differ between two versions of a start tag, as name, new value
  // (null to remove it) and whether the old tag had it.
  function tagChanges(old, now, tag) {
    if (NOT_BY_TAG.test(tag)) return null;
    const a = readTag(old, tag);
    const b = a && readTag(now, tag);
    if (!b || old.endsWith("/>") !== now.endsWith("/>") || a.get("data-gox-key") !== b.get("data-gox-key")) return null;
    const out = [];
    for (const [name, value] of b) if (a.get(name) !== value) out.push([name, value, a.has(name)]);
    for (const name of a.keys()) if (!b.has(name)) out.push([name, null, true]);
    return out;
  }

  // Finds what the edits touch: start tags in which only attributes changed, and for the
  // other edits the smallest element around each, in page order and without elements
  // inside one another. newText gives the new version of a range of html. Returns null when
  // an edit is not inside an element, or when comparing the whole page is simpler.
  function elementsAround(html, edits, newText) {
    const tags = /<!--|<(\/?)([a-zA-Z][^\s/>]*)(?:"[^"]*"|'[^']*'|[^"'>])*>/g;
    const stack = [{ children: 0 }];
    const byTag = [];
    const open = []; // Edits that need an element around them
    let next = 0; // First edit not looked at yet
    let elements = [];
    let m;
    const rest = (to) => {
      while (next < edits.length && edits[next].from < to) open.push(edits[next++]);
    };
    const close = (to) => {
      const el = stack.pop();
      el.to = to;
      let wanted = false;
      for (const e of open) {
        // Strictly inside, so an insertion beside an element belongs to its parent.
        if (!e.done && el.from < e.from && e.to < to) e.done = wanted = true;
      }
      if (!wanted) return;
      elements = elements.filter((f) => f.from < el.from);
      elements.push(el);
    };
    while ((m = tags.exec(html))) {
      if (m[0] === "<!--") return null;
      const tag = m[2].toLowerCase();
      const end = tags.lastIndex;
      if (m[1]) {
        rest(end);
        if (open.length > 64 || stack.length < 2 || stack[stack.length - 1].tag !== tag) return null;
        close(end);
        continue;
      }
      const parent = stack[stack.length - 1];
      const el = { tag, parent, from: m.index, index: parent.children++, children: 0 };
      rest(m.index + 1);
      if (next < edits.length && edits[next].from < end) {
        let after = next;
        while (after < edits.length && edits[after].from < end && edits[after].to < end) after++;
        const whole = after === edits.length || edits[after].from >= end;
        const changes = whole && tagChanges(m[0], newText(m.index, end), tag);
        if (changes) {
          el.changes = changes;
          byTag.push(el);
          next = after;
        } else {
          rest(end);
        }
      }
      stack.push(el);
      if (VOID.test(tag) || m[0].endsWith("/>")) {
        close(end);
      } else if (/^(script|style|textarea|title)$/.test(tag)) {
        const close = new RegExp(`</${tag}`, "gi");
        close.lastIndex = end;
        const found = close.exec(html);
        if (!found) return null;
        tags.lastIndex = found.index;
      }
    }
    rest(Infinity);
    return stack.length === 1 && open.every((e) => e.done) ? { tags: byTag, elements } : null;
  }

