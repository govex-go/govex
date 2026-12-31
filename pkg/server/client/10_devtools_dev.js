  let dtState = null;
  function updateDevTools(dt) {
    if (!dt || typeof document.createElement !== "function") return;
    if (!dtState) dtState = createDevTools();
    dtState.draw(dt);
  }

  // The panel of govex dev --devtools. A shadow root keeps it and the app's styles apart.
  function createDevTools() {
    const host = document.createElement("div");
    host.setAttribute("data-gox-ignore", "1");
    host.style.cssText = "position:fixed;right:12px;bottom:12px;z-index:99999";
    const ui = host.attachShadow({ mode: "open" });
    ui.innerHTML = `<style>
      :host { font: 14px/20px system-ui, -apple-system, "Segoe UI", sans-serif; color: #e6ebf5; }
      button { font: inherit; font-weight: 600; color: inherit; background: none; border: 0; border-radius: 8px; cursor: pointer; }
      :focus-visible { outline: 3px solid #8fb8ff; outline-offset: -3px; }
      .open, section { background: #0b1120; border: 1px solid #3a465e; box-shadow: 0 10px 30px rgba(0, 0, 0, .28); }
      .open { display: flex; align-items: center; gap: 8px; height: 36px; padding: 0 12px; touch-action: none; user-select: none; }
      [hidden] { display: none !important; }
      i { flex: none; width: 8px; height: 8px; background: #4ade80; }
      :host([data-state=building]) i { background: #ffd23f; }
      :host([data-state=error]) i { background: #ff8a75; }
      section { width: min(440px, calc(100vw - 26px)); border-radius: 12px; overflow: hidden; }
      header { display: flex; align-items: center; gap: 8px; padding: 4px 4px 4px 16px; border-bottom: 1px solid #2a3550; cursor: grab; touch-action: none; user-select: none; }
      :host([data-dragging]) .open, :host([data-dragging]) header { cursor: grabbing; }
      header b { flex: 1; }
      header button { width: 36px; height: 36px; padding: 0; }
      header button:hover { background: #1c2740; }
      svg { display: block; margin: auto; }
      div { max-height: 50vh; overflow: auto; padding: 4px 16px; }
      table { width: 100%; border-collapse: collapse; }
      th, td { height: 32px; padding: 0; text-align: right; white-space: nowrap; font-variant-numeric: tabular-nums; }
      th { color: #a3afc4; font-weight: 400; }
      th + th, td { padding-left: 16px; }
      th:first-child { width: 99%; text-align: left; white-space: normal; overflow-wrap: anywhere; }
      tbody th { color: inherit; font-weight: 600; }
      small { margin-left: 8px; color: #a3afc4; font-size: 14px; font-weight: 400; }
      p { margin: 0; padding: 8px 16px 10px; border-top: 1px solid #2a3550; color: #a3afc4; }
    </style>
    <button type="button" class="open" title="Ctrl+Shift+G"><i></i><span>DevTools</span></button>
    <section hidden aria-label="GoVex DevTools">
      <header><i></i><b>DevTools</b><button type="button" aria-label="Close DevTools"><svg width="16" height="16" viewBox="0 0 16 16" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"><path d="M3 3l10 10M13 3L3 13"/></svg></button></header>
      <div tabindex="0" role="group" aria-label="Components"><table><thead><tr><th scope="col">Component</th><th scope="col">Renders</th><th scope="col">Last</th></tr></thead><tbody></tbody></table></div>
      <p></p>
    </section>`;
    const [open, close] = ui.querySelectorAll("button");
    const panel = ui.querySelector("section");
    const header = ui.querySelector("header");
    let pos = null;
    let justDragged = false;
    // pos is where the user left it. A panel that has to move to fit in the window does not
    // change it, so the button is back in its place when the panel closes.
    const place = (x, y) => {
      const maxX = Math.max(8, window.innerWidth - host.offsetWidth - 8);
      const maxY = Math.max(8, window.innerHeight - host.offsetHeight - 8);
      pos = { x, y };
      host.style.left = Math.min(Math.max(8, x), maxX) + "px";
      host.style.top = Math.min(Math.max(8, y), maxY) + "px";
      host.style.right = "auto";
      host.style.bottom = "auto";
    };
    const show = (shown) => {
      panel.hidden = !shown;
      open.hidden = shown;
      if (pos) place(pos.x, pos.y);
    };
    const toggle = () => {
      show(panel.hidden);
      (panel.hidden ? open : close).focus({ preventScroll: true });
      try {
        sessionStorage.setItem("gox:devtools", panel.hidden ? "" : "1");
      } catch {}
    };
    // A save reloads the page, and the panel should still be open after it.
    try {
      show(sessionStorage.getItem("gox:devtools") === "1");
    } catch {}
    open.onclick = () => {
      if (justDragged) {
        justDragged = false;
        return;
      }
      toggle();
    };
    close.onclick = toggle;
    const bindDrag = (handle) => {
      let drag = null;
      handle.addEventListener("pointerdown", (e) => {
        if (e.pointerType === "mouse" && e.button !== 0) return;
        if (handle === header && (e.target === close || close.contains(e.target))) return;
        const rect = host.getBoundingClientRect();
        drag = { id: e.pointerId, startX: e.clientX, startY: e.clientY, origX: rect.left, origY: rect.top, moved: false };
        if (typeof handle.setPointerCapture === "function") {
          try { handle.setPointerCapture(e.pointerId); } catch {}
        }
      });
      handle.addEventListener("pointermove", (e) => {
        if (!drag || e.pointerId !== drag.id) return;
        const dx = e.clientX - drag.startX;
        const dy = e.clientY - drag.startY;
        if (!drag.moved && Math.hypot(dx, dy) < 4) return;
        drag.moved = true;
        host.dataset.dragging = "1";
        place(drag.origX + dx, drag.origY + dy);
      });
      const finish = (e) => {
        if (!drag || e.pointerId !== drag.id) return;
        const moved = drag.moved;
        drag = null;
        delete host.dataset.dragging;
        if (typeof handle.releasePointerCapture === "function") {
          try { handle.releasePointerCapture(e.pointerId); } catch {}
        }
        if (moved) {
          const rect = host.getBoundingClientRect();
          pos = { x: rect.left, y: rect.top };
          if (handle === open) {
            justDragged = true;
            setTimeout(() => { justDragged = false; }, 0);
          }
          try {
            sessionStorage.setItem("gox:devtools:pos", JSON.stringify(pos));
          } catch {}
        }
      };
      handle.addEventListener("pointerup", finish);
      handle.addEventListener("pointercancel", finish);
    };
    bindDrag(open);
    bindDrag(header);
    window.addEventListener("resize", () => { if (pos) place(pos.x, pos.y); });
    panel.onkeydown = (e) => { if (e.key === "Escape") toggle(); };
    document.addEventListener("keydown", (e) => {
      if (e.ctrlKey && e.shiftKey && e.key.toLowerCase() === "g") {
        e.preventDefault();
        toggle();
      }
    });
    document.body.appendChild(host);
    try {
      const saved = JSON.parse(sessionStorage.getItem("gox:devtools:pos") || "null");
      if (saved && typeof saved.x === "number" && typeof saved.y === "number") place(saved.x, saved.y);
    } catch {}

    // A scope is a path such as route:page://Counter:#1.
    const label = (scope) => {
      const part = scope.match(/\/([^/]+):#(\d+)$/);
      if (part) return [part[1], part[2] === "1" ? "" : "#" + part[2]];
      const route = scope.match(/^route:(page|layout):(.+)$/);
      return route ? [route[2], route[1]] : [scope || "App", ""];
    };
    const cell = (row, tag, text) => {
      const el = row.appendChild(document.createElement(tag));
      el.textContent = text;
      return el;
    };
    return {
      draw({ scopes = [], patchBytes, effects }) {
        const list = scopes.slice().sort((a, b) => b.us - a.us || (a.scope < b.scope ? -1 : 1));
        ui.querySelector("tbody").replaceChildren(...list.map((s) => {
          const row = document.createElement("tr");
          const [name, kind] = label(s.scope);
          const head = cell(row, "th", name);
          head.scope = "row";
          head.title = s.scope;
          if (kind) cell(head, "small", kind);
          cell(row, "td", s.renders);
          cell(row, "td", s.us < 100 ? "< 0.1 ms" : (s.us / 1000).toFixed(1) + " ms");
          return row;
        }));
        ui.querySelector("p").textContent = `The page is ${patchBytes.toLocaleString("en")} bytes of HTML` + (effects ? `, with ${effects} client effect${effects > 1 ? "s" : ""}` : "");
        if (pos) place(pos.x, pos.y);
      },
      status(st) {
        host.dataset.state = st.building ? "building" : st.ok ? "ok" : "error";
        const text = st.building ? "Building" : !st.ok ? st.stage || "Build error" : st.lastReadyMs ? "Built in " + (st.lastReadyMs < 1000 ? st.lastReadyMs + " ms" : (st.lastReadyMs / 1000).toFixed(1) + " s") : "DevTools";
        for (const el of ui.querySelectorAll(".open span, header b")) el.textContent = text;
      },
    };
  }

  // govex dev copies a changed static file without a build, so the socket stays open and
  // only /_gox/dev-status tells the page about it.
  let staticEpoch = null;
  function refreshStatic(st) {
    const epoch = st.cssEpoch || 0;
    const known = staticEpoch !== null && staticEpoch !== epoch;
    staticEpoch = epoch;
    if (!known) return;
    if (!(st.changed || "").split(", ").every((f) => f.endsWith(".css"))) return location.reload();
    document.querySelectorAll('link[rel="stylesheet"]').forEach((link) => {
      const url = new URL(link.href, location.origin);
      if (url.origin !== location.origin) return;
      url.searchParams.set("_gox_css", epoch);
      link.href = url.toString();
    });
  }
  if (isDev) {
    setInterval(async () => {
      if (document.hidden) return;
      try {
        const res = await fetch("/_gox/dev-status", { cache: "no-store" });
        if (!res.ok) return;
        const status = await res.json();
        refreshStatic(status);
        if (dtState) dtState.status(status);
      } catch {}
    }, 500);
  }

  runComponents();
  if (isStatic) setState("static");
  else connect();
