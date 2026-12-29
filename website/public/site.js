// Browser-only parts of the site: theme, copy buttons, the outline marker, and the
// message log that reports GoVex's own WebSocket traffic. The pages work without it.
(() => {
  "use strict";

  // Theme. The class goes on <body>, so it is set as soon as the parser creates it.
  const saved = (() => { try { return localStorage.getItem("theme"); } catch { return null; } })();
  const dark = saved ? saved === "dark" : matchMedia("(prefers-color-scheme: dark)").matches;
  if (dark) {
    const waiting = new MutationObserver(() => {
      if (!document.body) return;
      document.body.classList.add("dark");
      waiting.disconnect();
    });
    waiting.observe(document.documentElement, { childList: true });
  }
  window.siteTheme = () => {
    const on = document.body.classList.toggle("dark");
    try { localStorage.setItem("theme", on ? "dark" : "light"); } catch {}
  };

  // Message log. Wrapping the constructor lets the page watch the framework's socket.
  const keep = 4;
  const sent = new Map();
  let entries = [];
  let synced = false;
  let lastBinds = {};
  let wireBytes = 0; // Everything sent or received on the socket, for <move-timer>
  const size = (text) => {
    const n = new Blob([text]).size;
    return n < 1000 ? `${n} B` : `${(n / 1000).toFixed(1)} kB`;
  };
  const log = (entry) => {
    entries = [...entries, entry].slice(-keep);
    document.querySelectorAll("wire-log").forEach((el) => el.draw());
  };
  const changed = (binds = {}) => {
    // A field that was never sent before counts as changed only if it left its initial value.
    const before = (k) => {
      if (k in lastBinds) return lastBinds[k];
      const el = document.querySelector(`[data-gox-bind="${CSS.escape(k)}"]`);
      return el ? el.defaultValue : undefined;
    };
    const diff = Object.entries(binds).filter(([k, v]) => String(before(k)) !== String(v));
    lastBinds = { ...lastBinds, ...binds };
    return diff.map(([k, v]) => `${k.split("@")[0]} = ${String(v).replace(/\s+/g, " ").slice(0, 40)}`).join(", ");
  };
  const outgoing = (text) => {
    const msg = JSON.parse(text);
    if (msg.seq) sent.set(msg.seq, performance.now());
    const diff = changed(msg.binds);
    if (msg.type === "bind") return `bind ${diff}`;
    if (msg.type === "js_result") return `answer ${JSON.stringify(msg.value ?? msg.error)}`;
    if (msg.type !== "event") return "";
    const what = typeof msg.value === "string" && msg.value !== "" ? `key ${JSON.stringify(msg.value)}` : `event ${msg.id}`;
    return diff ? `${what}, ${diff}` : what;
  };
  const incoming = (text) => {
    const msg = JSON.parse(text);
    if (msg.nav) {
      entries = [];
      lastBinds = {};
      return null;
    }
    if (msg.type === "js_eval") return { what: `ask ${msg.code}` };
    if (msg.type !== "patch") return null;
    if (!synced) {
      // The first patch after connecting repeats what the page already shows.
      synced = true;
      return null;
    }
    if (!sent.has(msg.ack)) return { what: msg.ack ? `patch, ack ${msg.ack}` : "patch from another tab" };
    const ms = Math.max(1, Math.round(performance.now() - sent.get(msg.ack)));
    sent.clear();
    return { what: `patch, ack ${msg.ack}`, time: `${ms} ms` };
  };
  const quietly = (fn) => { try { fn(); } catch {} };
  const Socket = window.WebSocket;
  window.WebSocket = class extends Socket {
    constructor(...args) {
      super(...args);
      synced = false;
      this.addEventListener("message", (e) => quietly(() => {
        wireBytes += new Blob([e.data]).size;
        const entry = incoming(e.data);
        if (entry) log({ ...entry, up: false, size: size(e.data) });
      }));
    }
    send(data) {
      super.send(data);
      quietly(() => {
        wireBytes += new Blob([data]).size;
        const what = outgoing(data);
        if (what) log({ what, up: true, size: size(data) });
      });
    }
  };

  const arrows = { true: "M5 12h14M13 6l6 6-6 6", false: "M19 12H5M11 6l-6 6 6 6" };
  customElements.define("wire-log", class extends HTMLElement {
    connectedCallback() {
      // A shadow root keeps the rows out of reach of the framework's DOM patches.
      this.shadow = this.shadowRoot || this.attachShadow({ mode: "open" });
      this.draw();
    }
    draw() {
      const rows = Number(this.getAttribute("rows")) || keep;
      const shown = entries.slice(-rows);
      const list = document.createElement("ol");
      for (let i = 0; i < rows; i++) {
        const entry = shown[i];
        const li = document.createElement("li");
        if (entry) {
          li.innerHTML = `<svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="${arrows[entry.up]}"/></svg><b></b><code></code><span></span><span></span>`;
          if (entry.up) li.className = "up";
          const [, who, what, bytes, time] = li.children;
          who.textContent = entry.up ? "Browser" : "Server";
          what.textContent = entry.what;
          bytes.textContent = entry.size;
          time.textContent = entry.time || "";
        } else if (i === 0) {
          li.className = "none";
          li.textContent = "Use the app to see what is sent";
        }
        list.append(li);
      }
      const style = document.createElement("style");
      style.textContent = `
        ol { margin: 0; padding: 0; list-style: none; font: 15px/24px var(--text); color: var(--mute); }
        li { display: flex; align-items: center; gap: 12px; height: 41px; padding: 0 20px; box-sizing: border-box; }
        li + li { border-top: 1px solid var(--rule); }
        svg { flex-shrink: 0; color: var(--body); } .up svg { color: var(--link); }
        b { flex: 0 0 60px; font-weight: 600; color: var(--ink); }
        code { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font: 14px/24px var(--mono); color: var(--body); }
        span { flex: 0 0 60px; text-align: right; font-variant-numeric: tabular-nums; white-space: nowrap; }
        @media (max-width: 479px) { li { padding: 0 16px; gap: 10px; } span:last-child { display: none; } }`;
      this.shadow.replaceChildren(style, list);
    }
  });

  // Time from a move in a .side to the change it causes there, and the bytes on the socket
  // in between. With recorded="...", a static copy of the site shows that value instead.
  customElements.define("move-timer", class extends HTMLElement {
    connectedCallback() {
      this.shadow = this.shadowRoot || this.attachShadow({ mode: "open" });
      const copy = this.closest(".side");
      const result = copy?.querySelector(".side-body:not(.static-only)");
      if (!copy || !result || this.watching) return this.draw();
      this.watching = true;
      let start = 0, bytes = 0;
      copy.addEventListener("input", () => {
        if (!start) [start, bytes] = [performance.now(), wireBytes];
      }, true);
      new MutationObserver(() => {
        if (!start) return;
        const ms = performance.now() - start;
        this.shown = true;
        this.draw(ms < 10 ? ms.toFixed(1) + " ms" : Math.round(ms) + " ms", wireBytes - bytes);
        start = 0;
      }).observe(result, { subtree: true, childList: true, characterData: true });
      this.draw();
    }
    draw(time, bytes) {
      const static_ = document.getElementById("gox-root")?.dataset.goxState === "static";
      const recorded = this.getAttribute("recorded");
      const b = document.createElement("b"), note = document.createElement("span"), size = document.createElement("small");
      if (time) {
        b.textContent = time;
        note.textContent = "last move, measured in this tab";
        size.textContent = bytes ? `${size_(bytes)} on the network` : "nothing sent";
      } else if (static_ && recorded) {
        b.textContent = recorded;
        note.textContent = this.getAttribute("note") || "";
      } else {
        b.textContent = "...";
        note.textContent = "move a slider to measure";
      }
      const style = document.createElement("style");
      style.textContent = `
        div { display: flex; align-items: baseline; gap: 12px; padding: 16px 32px; }
        b { font: 700 28px/34px var(--mono); color: var(--ink); font-variant-numeric: tabular-nums; }
        span { flex: 1; font: 15px/22px var(--text); color: var(--body); }
        small { font: 15px/22px var(--text); color: var(--mute); }
        @media (max-width: 479px) { div { padding: 14px 20px; } span { font-size: 0; } }`;
      const row = document.createElement("div");
      row.append(b, note, size);
      this.shadow.replaceChildren(style, row);
    }
  });
  const size_ = (n) => (n < 1000 ? `${n} B` : `${(n / 1000).toFixed(1)} kB`);

  // Keep the mobile menu's visual and accessibility states together.
  const setMenuOpen = (open) => {
    document.body.classList.toggle("menu-open", open);
    document.querySelector(".menu-btn")?.setAttribute("aria-expanded", String(open));
  };
  window.siteMenu = () => setMenuOpen(!document.body.classList.contains("menu-open"));

  // Copy buttons, and closing the phone menu when a link in it is used.
  const copy = async (text) => {
    try {
      await navigator.clipboard.writeText(text);
      return true;
    } catch {
      return false;
    }
  };
  document.addEventListener("click", async (e) => {
    if (e.target.closest(".site-nav a, .brand")) setMenuOpen(false);
    const button = e.target.closest("[data-copy], [data-copy-from]");
    if (!button) return;
    const from = button.dataset.copyFrom;
    const ok = await copy(from ? document.getElementById(from).textContent : button.dataset.copy);
    const label = button.querySelector("span");
    button.classList.toggle("copied", ok);
    if (label) label.textContent = ok ? "Copied" : "Press Ctrl+C";
    setTimeout(() => {
      button.classList.remove("copied");
      if (label) label.textContent = "Copy";
    }, 1600);
  });

  // Search box. The server renders the results, and this keeps one of them selected.
  let picked = 0;
  let opener = null;
  const options = () => [...document.querySelectorAll("#search-hits [role=option]")];
  const searching = () => document.body.classList.contains("search-open");
  const pick = () => {
    const field = document.getElementById("site-search");
    if (!field || !searching()) return;
    const all = options();
    picked = Math.max(0, Math.min(picked, all.length - 1));
    const set = (el, name, value) => { if (el.getAttribute(name) !== value) el.setAttribute(name, value); };
    all.forEach((el, i) => set(el, "aria-selected", String(i === picked)));
    set(field, "aria-activedescendant", all[picked]?.id ?? "");
  };
  const setSearchOpen = (open) => {
    const field = document.getElementById("site-search");
    if (!field || open === searching() || document.getElementById("gox-root")?.dataset.goxState === "static") return;
    if (open) opener = document.activeElement;
    document.body.classList.toggle("search-open", open);
    if (!open) return opener?.focus({ preventScroll: true });
    setMenuOpen(false);
    picked = 0;
    field.focus();
    field.select();
    pick();
  };
  document.addEventListener("click", (e) => {
    if (e.target.closest("[data-search-open]")) setSearchOpen(true);
    else if (e.target.closest("[data-search-close], #search-hits a") || e.target.matches(".search-box")) setSearchOpen(false);
  });
  document.addEventListener("input", (e) => { if (e.target.id === "site-search") picked = 0; });
  document.addEventListener("keydown", (e) => {
    const typing = e.target.matches?.("input, textarea, select, [contenteditable]");
    if (((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") || (e.key === "/" && !typing)) {
      e.preventDefault();
      return setSearchOpen(!searching());
    }
    if (!searching()) return;
    if (e.key === "Escape") setSearchOpen(false);
    else if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      const n = options().length;
      picked = n ? (picked + (e.key === "ArrowDown" ? 1 : n - 1)) % n : 0;
      pick();
      options()[picked]?.scrollIntoView({ block: "nearest" });
    } else if (e.key === "Enter" && e.target.id === "site-search") options()[picked]?.click();
    else if (e.key === "Tab") {
      // The field and the close button are the only stops in the box.
      const close = document.querySelector("[data-search-close]");
      (e.target === close ? document.getElementById("site-search") : close).focus();
    } else return;
    e.preventDefault();
  });

  document.addEventListener("keydown", (e) => {
    if (e.key === "Escape") setMenuOpen(false);
    // The pixel wall uses these keys, so they must not scroll the page as well.
    if ((e.key.startsWith("Arrow") || e.key === " ") && e.target.matches?.("[data-arrow-keys]")) e.preventDefault();
  });

  // Sliders draw their filled part from a custom property.
  const fill = () => {
    for (const el of document.querySelectorAll('input[type="range"]')) {
      const at = `${((el.value - el.min) / (el.max - el.min)) * 100}%`;
      if (el.style.getPropertyValue("--fill") !== at) el.style.setProperty("--fill", at);
    }
  };

  // Outline: mark the last heading that has scrolled past the header.
  const mark = () => {
    const links = [...document.querySelectorAll(".outline a")];
    let here = links[0];
    for (const a of links) {
      const heading = document.getElementById(decodeURIComponent(a.hash.slice(1)));
      if (heading && heading.getBoundingClientRect().top < 140) here = a;
    }
    for (const a of links) if (a.classList.contains("here") !== (a === here)) a.classList.toggle("here", a === here);
  };

  document.addEventListener("DOMContentLoaded", () => {
    fill();
    mark();
    if (/Mac|iP(hone|ad)/.test(navigator.platform)) document.documentElement.classList.add("mac");
    // The static copy of the site marks itself once the page has loaded.
    addEventListener("load", () => document.querySelectorAll("move-timer").forEach((t) => t.shown || t.draw()));
    document.addEventListener("input", fill);
    document.addEventListener("scroll", mark, { passive: true });
    new MutationObserver(() => {
      fill();
      mark();
      pick();
    }).observe(document.getElementById("gox-root"), { subtree: true, childList: true, attributes: true, attributeFilter: ["style", "value", "class"] });
  });
})();
