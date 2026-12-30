// GoX Micro-Runtime (~3 KB) — WebSocket bridge, buffered bind, @js exec/eval & DOM morphing
(() => {
  const root = document.getElementById("gox-root");
  if (!root) return;
  const ssrMeta = document.querySelector('meta[name="gox-ssr"]');
  const initialSSRHash = (ssrMeta && ssrMeta.getAttribute("content")) || "";

  const isStatic = root.hasAttribute("data-gox-static"); // Exported page without a server
  const isDev = root.getAttribute("data-gox-dev") === "1";
  const transitionMode = root.getAttribute("data-gox-transitions") || "none";
  const transitionsEnabled = transitionMode === "fade" || transitionMode === "slide";
  let trackViewport = root.getAttribute("data-gox-viewport") === "1";
  let lastSentVP = "";
  let vpTimer = null;
  const proto = location.protocol === "https:" ? "wss:" : "ws:";
  let ws = null;
  let retryDelay = 150;
  let hasConnectedOnce = false;
  let activeTransition = null;
  let clientSeq = 0;
  let lastAck = 0;
  let lastEventSeq = 0;
  let restoredSeq = 0; // The last event whose ack put the fields back
  let pageHTML = ""; // The page as the server last described it; partial patches build on it
  let shownHTML = null; // The page on screen, which is behind pageHTML while a view transition starts
  let pageGen = 0; // Version of the page on screen, sent with every event

  // The first patch in a frame is applied at once. Others that arrive before the browser draws
  // wait and are applied together, because each one costs script time and nobody would see it.
  // At most 8 wait: the server remembers the handlers of the last 16 pages only.
  let waiting = null; // Those patches as one: { before, parts, count, apply }
  let frameDrawn = null; // The animation frame that is on its way

  // Patches that do more than change the page keep their place in the order of messages.
  const NEVER_WAITS = ["css", "title", "head", "url", "nav", "target", "events", "effects"];

  function applyWaiting() {
    const patch = waiting;
    waiting = null;
    if (patch) patch.apply();
  }

  function waitForFrame() {
    if (frameDrawn !== null || typeof requestAnimationFrame !== "function") return;
    frameDrawn = requestAnimationFrame(() => {
      frameDrawn = null;
      if (!waiting) return;
      waitForFrame();
      applyWaiting();
    });
  }

  // Two patches as one: second describes its page with ranges of the page that first makes.
  function joinParts(first, second) {
    const out = [];
    let i = 0;
    let at = 0; // Where first[i] starts in the page between the two
    for (const p of second) {
      if (typeof p === "string") {
        out.push(p);
        continue;
      }
      if (p[0] < at) i = at = 0;
      for (; i < first.length; i++) {
        const q = first[i];
        const text = typeof q === "string";
        const size = text ? q.length : q[1] - q[0];
        const from = Math.max(p[0] - at, 0);
        const to = Math.min(p[1] - at, size);
        if (from < to) out.push(text ? q.slice(from, to) : [q[0] + from, q[0] + to]);
        if (p[1] < at + size) break;
        at += size;
      }
    }
    return out;
  }
  const debounceTimers = new Map();
  const pendingEls = new Map();

  const pendingIntents = new Map(); // Sent events in seq order, until the server acknowledges them
  const confirmedText = new Map(); // Text to put back before applying a server patch

  function restoreEchoes() {
    for (const [el, text] of confirmedText) el.textContent = text;
    confirmedText.clear();
  }

  function showEcho(el, value) {
    if (el.textContent === value) return;
    confirmedText.set(el, el.textContent);
    el.textContent = value;
  }

  // Replay only the clicks or edits still pending for this flow and item.
  function pendingValue(key, text) {
    let value;
    for (const intent of pendingIntents.values()) {
      if (intent.key !== key) continue;
      value = intent.apply(value ?? text, intent.arg, goxIntentBits);
    }
    return value;
  }

  function drawEchoes() {
    if (!pendingIntents.size) return;
    const predicted = new Map();
    for (const el of root.querySelectorAll("[data-gox-echo-value]")) {
      if (instanceOf(el) || el.children.length) continue;
      const key = el.dataset.goxEchoValue;
      if (!predicted.has(key)) {
        try {
          const value = pendingValue(key, el.textContent);
          if (value === undefined) continue;
          predicted.set(key, value);
        } catch {
          continue; // A script may have replaced the number this intent reads.
        }
      }
      showEcho(el, predicted.get(key));
    }
    for (const el of root.querySelectorAll("[data-gox-echo-view]")) {
      if (instanceOf(el) || el.children.length) continue;
      const [id, key] = el.dataset.goxEchoView.split(" ");
      if (predicted.has(key) && Object.hasOwn(goxIntents, id)) {
        showEcho(el, goxIntents[id](predicted.get(key), "", goxIntentBits));
      }
    }
  }

  function predictEvent(el, event, payload) {
    if (pageGen < 0 || typeof goxIntents === "undefined") return;
    const binding = el.getAttribute("data-gox-echo-" + event);
    if (!binding) return;
    const [id, key] = binding.split(" ");
    if (!key || !Object.hasOwn(goxIntents, id)) return;
    restoreEchoes();
    pendingIntents.set(payload.seq, { key, apply: goxIntents[id], arg: payload.value ?? "" });
    drawEchoes();
  }

  // Mark an event's trigger as pending until the server acknowledges its seq,
  // so apps can show loading/disabled states with [data-gox-pending] in pure CSS.
  function markPending(el, seq) {
    if (isStatic) return; // Nothing will answer
    clearPending(el);
    pendingEls.set(el, seq);
    el.setAttribute("data-gox-pending", "1");
  }

  function clearPending(el) {
    if (!pendingEls.delete(el)) return;
    el.removeAttribute("data-gox-pending");
  }

  function clearPendingThroughAck() {
    for (const [el, seq] of pendingEls) {
      if (seq <= lastAck) clearPending(el);
    }
  }

  function clearAllPending() {
    for (const el of pendingEls.keys()) {
      el.removeAttribute("data-gox-pending");
    }
    pendingEls.clear();
  }

  function clearAllDebounces() {
    for (const timer of debounceTimers.values()) {
      clearTimeout(timer);
    }
    debounceTimers.clear();
  }

  // Mirrors the WebSocket lifecycle on #gox-root as data-gox-state, so apps can show an
  // offline or reconnecting banner in pure CSS, and announces each change on window.
  function setState(state) {
    if (root.dataset.goxState === state) return;
    root.dataset.goxState = state;
    window.dispatchEvent(new CustomEvent("gox:connection", { detail: { state } }));
  }

  const headMarker = "gox-head";
  let lastAppliedHead = null;
  function applyHead(html) {
    if (html === lastAppliedHead) return;
    lastAppliedHead = html;
    const existing = [];
    for (const node of Array.from(document.head.childNodes)) {
      if (node.nodeType === Node.COMMENT_NODE && node.nodeValue === headMarker) {
        const next = node.nextSibling;
        if (next && next.nodeType === Node.ELEMENT_NODE) {
          existing.push({ comment: node, el: next, html: next.outerHTML, keep: false });
        } else {
          node.remove();
        }
      }
    }

    if (!html) {
      for (const entry of existing) {
        entry.comment.remove();
        entry.el.remove();
      }
      return;
    }

    const byHTML = new Map();
    for (const entry of existing) {
      let list = byHTML.get(entry.html);
      if (!list) {
        list = [];
        byHTML.set(entry.html, list);
      }
      list.push(entry);
    }

    const tpl = document.createElement("template");
    tpl.innerHTML = html;
    const toInsert = [];
    for (const el of Array.from(tpl.content.children)) {
      const list = byHTML.get(el.outerHTML);
      if (list && list.length > 0) {
        list.shift().keep = true;
      } else {
        toInsert.push(el);
      }
    }

    for (const entry of existing) {
      if (!entry.keep) {
        entry.comment.remove();
        entry.el.remove();
      }
    }
    for (const el of toInsert) {
      document.head.appendChild(document.createComment(headMarker));
      document.head.appendChild(el);
    }
  }

  // SPA navigation accessibility (#94): an SPA transition has no full page
  // load, so the new <title> must be announced via a polite live region and
  // keyboard focus must leave the clicked nav link for the new page content.
  // The region lives outside #gox-root (SSR shell, recreated by
  // ensureRouteLiveRegion when missing) so DOM morphing never removes it.
  let suppressNextRouteFocus = false;
  let routeAnnounceTimer = null;

  function ensureRouteLiveRegion() {
    let region = document.getElementById("gox-route-live-region");
    if (!region) {
      region = document.createElement("div");
      region.id = "gox-route-live-region";
      region.className = "gox-visually-hidden";
      region.setAttribute("role", "status");
      region.setAttribute("aria-live", "polite");
      region.setAttribute("aria-atomic", "true");
      (document.body || root).appendChild(region);
    }
    return region;
  }

  function announceRoute(title) {
    const text = (title || "").trim();
    if (!text) return;
    const region = ensureRouteLiveRegion();
    if (routeAnnounceTimer) clearTimeout(routeAnnounceTimer);
    // Clear, then set after a tick, so assistive tech treats a repeat of the
    // same title on a revisit as a fresh announcement instead of no change.
    region.textContent = "";
    routeAnnounceTimer = setTimeout(() => {
      routeAnnounceTimer = null;
      region.textContent = text;
    }, 50);
  }

  function isNaturallyFocusable(el) {
    if (!el || el.disabled) return false;
    const tag = el.tagName;
    if (tag === "BUTTON" || tag === "SELECT" || tag === "TEXTAREA") return true;
    if (tag === "INPUT" && el.type !== "hidden") return true;
    if ((tag === "A" || tag === "AREA") && el.hasAttribute("href")) return true;
    return !!el.isContentEditable;
  }

  // Move focus to the start of the new page content on SPA navigation only
  // (never on ordinary state patches, where morphing preserves focus).
  // Priority: an explicit [data-gox-focus-target] opt-in (value "none"
  // opts out), then <main>, then the primary <h1>, then #gox-root itself.
  // Targets get tabindex="-1" only when needed, so nothing new enters the
  // tab order and skip-to-content links keep working exactly as authored.
  function focusRouteTarget() {
    let target = root.querySelector("[data-gox-focus-target]");
    if (target && (target.getAttribute("data-gox-focus-target") || "").trim().toLowerCase() === "none") {
      return;
    }
    if (!target) {
      target = root.querySelector("main") || root.querySelector("h1") || root;
    }
    if (!target.hasAttribute("tabindex") && !isNaturallyFocusable(target)) {
      target.setAttribute("tabindex", "-1");
    }
    try {
      // applyRouteScroll owns the scroll position.
      target.focus({ preventScroll: true });
    } catch {}
  }

  // SPA scroll management. Route content arrives asynchronously over the
  // WebSocket, so the browser's own restoration would run against the old
  // page. Forward navigation goes to the #hash target or the top, and
  // back/forward returns to the position stored in that history entry.
  let pendingScroll = null;
  let currentPath = location.pathname;
  let scrollTimer = null;
  if ("scrollRestoration" in history && !isStatic) history.scrollRestoration = "manual";

  // The URL of a page of this app, or null when href is invalid or leads elsewhere.
  function routeURL(href) {
    try {
      const url = new URL(href, location.origin);
      return url.origin === location.origin ? url : null;
    } catch {
      return null;
    }
  }

  function saveScroll() {
    if (scrollTimer) {
      clearTimeout(scrollTimer);
      scrollTimer = null;
    }
    history.replaceState({ ...(history.state || {}), goxY: window.scrollY }, "");
  }

  window.addEventListener(
    "scroll",
    () => {
      // While a navigation is in flight the URL is already the new route's,
      // but the scroll position still belongs to the old one.
      if (pendingScroll || isStatic) return;
      if (scrollTimer) clearTimeout(scrollTimer);
      scrollTimer = setTimeout(() => {
        scrollTimer = null;
        if (!pendingScroll) saveScroll();
      }, 150);
    },
    { passive: true }
  );

  function scrollToHash(hash) {
    if (!hash || hash === "#") return false;
    let id = hash.slice(1);
    try {
      id = decodeURIComponent(id);
    } catch {}
    const el = document.getElementById(id);
    if (!el) return false;
    el.scrollIntoView();
    return true;
  }

  function applyRouteScroll() {
    const want = pendingScroll || { hash: location.hash };
    pendingScroll = null;
    if (typeof want.y === "number") {
      window.scrollTo(0, want.y);
    } else if (!scrollToHash(want.hash)) {
      window.scrollTo(0, 0);
    }
  }

  // The fresh page load (or reload) of an entry that was scrolled before.
  if (history.state && typeof history.state.goxY === "number") {
    window.scrollTo(0, history.state.goxY);
  }

  let routeFrame = 0;
  function handleRouteNavigation(title) {
    const text = typeof title === "string" && title.trim() !== "" ? title : document.title;
    announceRoute(text);
    let moveFocus = true;
    if (suppressNextRouteFocus) {
      suppressNextRouteFocus = false;
      moveFocus = false;
    }
    const finish = () => {
      routeFrame = 0;
      applyRouteScroll();
      if (moveFocus) focusRouteTarget();
    };
    if (typeof requestAnimationFrame === "function") {
      if (routeFrame && typeof cancelAnimationFrame === "function") cancelAnimationFrame(routeFrame);
      routeFrame = requestAnimationFrame(finish);
    } else {
      finish();
    }
  }

  const activeEffects = new Map();
  let declaredEffects = [];
  function syncClientEffects(effects) {
    if (Array.isArray(effects)) declaredEffects = effects;
    if (declaredEffects.length === 0 && activeEffects.size === 0) return;
    const roots = new Map(Array.from(root.querySelectorAll("[data-gox-effect-root]"), (el) =>
      [el.getAttribute("data-gox-effect-root"), el]
    ));
    const next = new Map();
    for (const fx of declaredEffects) {
      if (!fx || typeof fx.key !== "string" || typeof fx.code !== "string") continue;
      next.set(fx.key, { code: fx.code, el: roots.get(fx.root) || null });
    }
    for (const [key, entry] of activeEffects) {
      const replacement = next.get(key);
      if (replacement?.code === entry.code && replacement.el === entry.el) continue;
      if (typeof entry.cleanup === "function") {
        try { entry.cleanup(); } catch (err) { console.error("GoVex effect cleanup:", err); }
      }
      activeEffects.delete(key);
    }
    for (const [key, { code, el }] of next) {
      if (activeEffects.has(key)) continue;
      let cleanup = null;
      try {
        let runEffect;
        try {
          runEffect = new Function("el", code);
        } catch (err) {
          // Existing snippets may already declare a local named el.
          if (!(err instanceof SyntaxError)) throw err;
          runEffect = new Function(code);
        }
        const result = runEffect(el);
        if (typeof result === "function") cleanup = result;
      } catch (err) {
        console.error("GoVex effect error:", err);
      }
      activeEffects.set(key, { code, el, cleanup });
    }
  }
  if (!isStatic) window.addEventListener("beforeunload", () => syncClientEffects([]));

  const clientSessionID = (() => {
    try {
      const b = new Uint8Array(16);
      crypto.getRandomValues(b);
      return Array.from(b, (x) => x.toString(16).padStart(2, "0")).join("");
    } catch {
      return Math.random().toString(36).slice(2) + Date.now().toString(36);
    }
  })();

  function connect() {
    const isReconnect = hasConnectedOnce;
    setState(isReconnect ? "reconnecting" : "connecting");
    const loc = encodeURIComponent(location.pathname + location.search);
    const ssrHash = !isReconnect ? initialSSRHash : "";
    const ssrParam = ssrHash ? `&ssr=${encodeURIComponent(ssrHash)}` : "";
    const wsPath = `/_gox/ws?partial=2&path=${loc}${ssrParam}&sid=${encodeURIComponent(clientSessionID)}${isReconnect && !isDev ? "&recover=1" : ""}`;
    ws = new WebSocket(`${proto}//${location.host}${wsPath}`);

    ws.onopen = () => {
      retryDelay = 150;
      if (isReconnect) {
        clearAllPending();
        pageGen = -1; // The buttons on screen belong to the old session until the first patch
        if (isDev) {
          // Dev server restarted (e.g. govex dev binary swap) — reload cleanly for fresh CSS + state
          location.reload();
          return;
        }
        // Production reconnect: preserve half-filled DOM inputs in memory without browser storage or page reload
        send({ type: "recover", binds: collectBinds(root) });
      }
      hasConnectedOnce = true;
      givenBack.clear(); // The new session starts every component from the beginning
      waitingForServer.splice(0).forEach(repeatOnServer);
      setState("connected");
      if (trackViewport) sendViewport(true);
    };

    const dispatchServerEvents = (events) => {
      if (!Array.isArray(events)) return;
      for (const ev of events) {
        if (!ev || typeof ev.name !== "string" || !ev.name) continue;
        window.dispatchEvent(new CustomEvent("gox:" + ev.name, { detail: ev.payload }));
      }
    };
    const readViewport = () => {
      const touch =
        "ontouchstart" in window ||
        (navigator && navigator.maxTouchPoints > 0) ||
        (window.matchMedia && window.matchMedia("(pointer: coarse)").matches);
      return { width: window.innerWidth || 0, height: window.innerHeight || 0, touch: !!touch };
    };
    const sendViewport = (force) => {
      if (!trackViewport || !ws || ws.readyState !== 1) return;
      const vp = readViewport();
      const key = `${vp.width}x${vp.height}:${vp.touch ? 1 : 0}`;
      if (!force && key === lastSentVP) return;
      lastSentVP = key;
      send({ type: "viewport", viewport: vp });
    };
    let darkSynced = false;
    const applyDark = (d) => {
      darkSynced = true;
      const enabled = !!d.enabled;
      if (document.body) document.body.classList.toggle("dark", enabled);
      try {
        if (d.persist) localStorage.setItem("gox-dark", enabled ? "1" : "0");
        else localStorage.removeItem("gox-dark");
      } catch {}
    };
    const hasSavedDark = () => {
      try {
        const saved = localStorage.getItem("gox-dark");
        if (saved === "1" || saved === "0") return true;
      } catch {}
      return !!(document.body && document.body.classList.contains("dark"));
    };
    const syncInitialDark = (trackDark) => {
      if (darkSynced) return;
      darkSynced = true;
      let enabled = false;
      let hasSaved = false;
      try {
        const saved = localStorage.getItem("gox-dark");
        if (saved === "1" || saved === "0") {
          enabled = saved === "1";
          hasSaved = true;
        } else if (document.body && document.body.classList.contains("dark")) {
          enabled = true;
          hasSaved = true;
        } else if (trackDark && window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches) {
          enabled = true;
        }
      } catch {}
      if ((trackDark || hasSaved) && document.body) {
        document.body.classList.toggle("dark", enabled);
      }
      send({ type: "dark", dark: enabled });
    };

    if (!window.__goxVPListener) {
      window.__goxVPListener = true;
      window.addEventListener("resize", () => {
        if (!trackViewport) return;
        if (vpTimer) clearTimeout(vpTimer);
        vpTimer = setTimeout(() => sendViewport(false), 150);
      });
    }

    ws.onmessage = async (ev) => {
      let msg;
      try {
        msg = JSON.parse(ev.data);
      } catch {
        return;
      }
      const canWait = msg.type === "patch" && frameDrawn !== null && !document.hidden && !NEVER_WAITS.some((k) => k in msg);
      if (!canWait) applyWaiting();

      if (typeof msg.ack === "number" && msg.ack > lastAck) {
        lastAck = msg.ack;
        clearPendingThroughAck();
        for (const seq of pendingIntents.keys()) {
          if (seq <= lastAck) pendingIntents.delete(seq);
        }
      }
      if (msg.type === "ack") {
        restoreEchoes();
        drawEchoes();
        // Nothing changed in the HTML, but a handler may have put back a bound value. A
        // sent value alone is not enough: "-" in a number field must stay while typing.
        if (lastEventSeq > restoredSeq && lastAck >= lastEventSeq) {
          restoredSeq = lastEventSeq;
          syncFields("[data-gox-bind]");
        }
        return;
      }
      if (msg.type === "mount") {
        if (typeof msg.gen === "number") {
          pageGen = msg.gen;
        }
        if (typeof msg.viewport === "boolean") {
          const prev = trackViewport;
          trackViewport = msg.viewport;
          if (trackViewport && !prev) sendViewport(true);
        }
        if (msg.dark && typeof msg.dark.enabled === "boolean") {
          applyDark(msg.dark);
        } else if (msg.trackDark || hasSavedDark()) {
          syncInitialDark(!!msg.trackDark);
        }
        dispatchServerEvents(msg.events);
        syncClientEffects(msg.effects);
        if (msg.devtools) updateDevTools(msg.devtools);
        return;
      }

      if (msg.type === "patch") {
        if (typeof msg.viewport === "boolean") {
          const prev = trackViewport;
          trackViewport = msg.viewport;
          if (trackViewport && !prev) sendViewport(true);
        }
        if (msg.dark && typeof msg.dark.enabled === "boolean") {
          applyDark(msg.dark);
        } else if ((msg.trackDark || hasSavedDark()) && !darkSynced) {
          syncInitialDark(!!msg.trackDark);
        }
        // A patch describes the page as new text and [from, to) ranges of the page before.
        // keep is short for one change: the lengths to reuse before and after msg.html.
        let before = pageHTML;
        const changed = msg.html || "";
        let parts = msg.keep
          ? [[0, msg.keep[0]], changed, [before.length - msg.keep[1], before.length]]
          : msg.parts;
        const html = parts
          ? parts.map((p) => (typeof p === "string" ? p : before.slice(p[0], p[1]))).join("")
          : changed;
        pageHTML = html;
        if (msg.url && !routeURL(msg.url)) {
          // Not a page of this app. Only full web addresses are followed: a target such as
          // "javascript:..." or "//host" may come from a visitor.
          if (/^https?:\/\//i.test(msg.url)) location[msg.replace ? "replace" : "assign"](msg.url);
          else console.error("GoVex: cannot navigate to " + msg.url);
          return;
        }
        if (canWait && waiting) {
          before = waiting.before;
          parts = parts && waiting.parts && joinParts(waiting.parts, parts);
        }
        const applyPatch = () => {
          restoreEchoes();
          if (msg.nav) pendingIntents.clear();
          pageGen = msg.gen || 0;
          if (typeof msg.title === "string" && msg.title !== "" && document.title !== msg.title) {
            document.title = msg.title;
          }
          if (typeof msg.head === "string") {
            applyHead(msg.head);
          }
          if (typeof msg.url === "string" && msg.url !== "") {
            const cur = location.pathname + location.search + location.hash;
            if (msg.replace) {
              history.replaceState(null, "", msg.url);
            } else if (cur !== msg.url) {
              saveScroll();
              history.pushState(null, "", msg.url);
            }
            currentPath = location.pathname;
          }
          let styleEl = document.getElementById("gox-dynamic-styles");
          prevDynamicCSS = styleEl ? styleEl.textContent : "";
          if (typeof msg.css === "string") {
            if (!styleEl) {
              styleEl = document.createElement("style");
              styleEl.id = "gox-dynamic-styles";
              document.head.appendChild(styleEl);
            }
            if (styleEl.textContent !== msg.css) {
              styleEl.textContent = msg.css;
            }
          }
          const target = msg.target
            ? root.querySelector(`[data-gox-id="${CSS.escape(msg.target)}"]`) || root
            : root;
          const quick = parts && !msg.nav && target === root && shownHTML === before;
          if (!quick || stopped || !morphChanged(html, parts)) morphRoot(target, html);
          prevDynamicCSS = "";
          stopped = false;
          shownHTML = html;
          runComponents();
          drawEchoes();
          if (msg.nav) {
            handleRouteNavigation(msg.title);
          }
          dispatchServerEvents(msg.events);
          syncClientEffects(msg.effects);
          if (msg.devtools) updateDevTools(msg.devtools);
        };

        if (canWait) {
          waiting = { before, parts, count: waiting ? waiting.count + 1 : 1, apply: applyPatch };
          if (waiting.count >= 8) applyWaiting();
          return;
        }
        waitForFrame();

        const reduceMotion =
          typeof window.matchMedia === "function" &&
          window.matchMedia("(prefers-reduced-motion: reduce)").matches;

        if (msg.nav && transitionsEnabled && !reduceMotion) {
          if (typeof document.startViewTransition === "function") {
            if (activeTransition) {
              try {
                activeTransition.skipTransition();
              } catch {}
            }
            const vt = document.startViewTransition(applyPatch);
            activeTransition = vt;
            // A transition skipped by a newer navigation or a hidden tab rejects ready.
            if (vt && vt.ready && typeof vt.ready.catch === "function") vt.ready.catch(() => {});
            if (vt && vt.finished && typeof vt.finished.finally === "function") {
              vt.finished.finally(() => {
                if (activeTransition === vt) {
                  activeTransition = null;
                }
              });
            }
          } else {
            applyPatch();
            if (typeof root.animate === "function") {
              const frames =
                transitionMode === "slide"
                  ? [
                      { opacity: 0.72, transform: "translateX(12px)" },
                      { opacity: 1, transform: "translateX(0)" },
                    ]
                  : [{ opacity: 0.72 }, { opacity: 1 }];
              root.animate(frames, {
                duration: 180,
                easing: "cubic-bezier(0.22, 1, 0.36, 1)",
              });
            }
          }
        } else {
          applyPatch();
        }
      } else if (msg.type === "js_exec") {
        runJS(msg.code, msg.vars || {}, false);
      } else if (msg.type === "js_eval") {
        try {
          const val = await runJS(msg.code, msg.vars || {}, true);
          send({ type: "js_result", id: msg.id, value: val ?? null });
        } catch (err) {
          send({ type: "js_result", id: msg.id, error: String(err) });
        }
      } else if (msg.type === "error") {
        // A handler or render panicked server-side. The session stays alive, so
        // surface the failure for apps without touching the page state.
        const message = typeof msg.message === "string" && msg.message ? msg.message : "Something went wrong.";
        root.setAttribute("data-gox-error", message);
        window.dispatchEvent(new CustomEvent("gox:error", { detail: { message } }));
      }
    };

    ws.onclose = async () => {
      clearAllPending();
      applyWaiting();
      restoreEchoes();
      pendingIntents.clear();
      if (isDev) {
        // In `govex dev`, if the rebuild failed, reload immediately to show the Error Overlay
        try {
          const res = await fetch("/_gox/dev-status", { cache: "no-store" });
          if (res.ok) {
            const data = await res.json();
            if (data && data.ok === false && data.error) {
              location.reload();
              return;
            }
          }
        } catch {}
      }
      if (hasConnectedOnce) setState("reconnecting");
      // Equal jitter: wait between half and all of the backoff, so clients dropped by one
      // server restart do not all reconnect in the same instant. The 4000 ms cap still holds.
      setTimeout(connect, retryDelay / 2 + Math.random() * (retryDelay / 2));
      retryDelay = Math.min(retryDelay * 1.5, 4000);
    };
  }

  function send(payload, element, event) {
    if (ws && ws.readyState === WebSocket.OPEN) {
      if (payload.type === "event") {
        payload.gen = pageGen;
        lastEventSeq = payload.seq;
      }
      ws.send(JSON.stringify(payload));
      if (element) predictEvent(element, event, payload);
    }
  }

  // Safely evaluates @js(...) by replacing $var references with __v["var"] lookups
  function runJS(code, vars, wantReturn, target, event) {
    const transformed = code.replace(
      /\$([a-zA-Z_][a-zA-Z0-9_]*(?:\.[a-zA-Z_][a-zA-Z0-9_]*)*(?:\(\))?)/g,
      (_, name) => `__v[${JSON.stringify(name)}]`
    );
    const body = wantReturn ? `return (${transformed});` : `${transformed};`;
    const fn = new Function("__v", "event", body);
    return target ? fn.call(target, vars, event) : fn(vars, event);
  }

  // ---- Components that run in the browser ----
  //
  // The server marks them with data-gox-client and sends their first HTML. components.js
  // has the same component as JavaScript, so its events are handled here and the server
  // is not asked. Patches leave these elements alone.
  //
  // JavaScript cannot always do what Go does, such as count past 2^53. The component then
  // throws a RangeError, and everything the visitor did so far is repeated on the server,
  // which runs the component from then on.

  const components = typeof goxComponents === "undefined" ? {} : goxComponents;
  const childComponents = typeof goxChildComponents === "undefined" ? {} : goxChildComponents;
  const instances = new Map(); // By element
  const givenBack = new Set(); // IDs of components the server runs after all
  const waitingForServer = []; // Given back while there was no connection
  const MAX_STEPS = 500; // Also in session_events.go
  let rendering = null; // The instance whose HTML is being applied
  let stopped = false; // The page shows something the server does not know about

  function instanceOf(el) {
    const owner = instances.size > 0 && el.closest("[data-gox-client]");
    return (owner && instances.get(owner)) || null;
  }

  function runComponents() {
    for (const el of instances.keys()) if (!root.contains(el)) instances.delete(el);
    const shown = new Set();
    for (const el of root.querySelectorAll("[data-gox-client]")) {
      const name = el.getAttribute("data-gox-client");
      const id = el.getAttribute("data-gox-client-id");
      shown.add(id);
      if (instances.has(el) || givenBack.has(id) || !Object.hasOwn(components, name)) continue;
      const inst = { el, id, name, steps: [], lost: false, handlers: {}, binders: {}, childMap: {} };
      const makeCtx = (scope) => {
        const prefix = scope ? scope + "_" : "";
        let childNext = 0;
        const c = {
          NextEventID: () => (scope ? `evt_${id}_${prefix}${++childNext}` : `evt_${id}_${++inst.next}`),
          RegisterHandler: (key, fn) => { inst.handlers[key] = fn; },
          RegisterBinder: (key, fn) => { inst.binders[c.BindKey(key)] = fn; },
          RegisterStyle: addRule,
          BindKey: (key) => (scope ? `${key}@${id}_${scope}` : `${key}@${id}`),
          ExecJS: (code, vars) => { runJS(code, vars || {}, false); },
          EvalJS: (code, vars, zero) => {
            try {
              const val = runJS(code, vars || {}, true);
              return [val === undefined || val === null ? zero : val, null];
            } catch (err) {
              return [zero, err];
            }
          },
          CallServer: async (rpcName, args, wantTuple) => {
            const resp = await fetch("/_gox/rpc", {
              method: "POST",
              headers: { "Content-Type": "application/json" },
              body: JSON.stringify({ name: rpcName, args: args || [] }),
            });
            const data = await resp.json();
            if (data && data.error) {
              if (wantTuple) return [null, new Error(data.error)];
              throw new Error(data.error);
            }
            const res = data ? data.result : null;
            return wantTuple ? [res, null] : res;
          },
          RenderChild: (w, key, propsSig, childKey, argsFn) => {
            const def = childComponents[childKey];
            if (!def) throw new RangeError("missing client child component: " + childKey);
            const slot = scope ? `${scope}_${key}` : String(key);
            let entry = inst.childMap[slot];
            if (!entry || entry.propsSig !== propsSig || entry.childKey !== childKey) {
              const childCtx = makeCtx(slot);
              const props = argsFn ? argsFn() : [];
              entry = { propsSig, childKey, ctx: childCtx, comp: def.mount($rt, def.styles, childCtx, ...props) };
              inst.childMap[slot] = entry;
            }
            entry.ctx._reset?.();
            entry.comp.render(w);
          },
          _reset: () => { childNext = 0; },
        };
        return c;
      };
      const ctx = makeCtx("");
      try {
        $rt.start();
        const { styles, mount } = components[name];
        // The values the server passed to the constructor, for a component with parameters.
        const props = el.hasAttribute("data-gox-client-props") ? JSON.parse(el.getAttribute("data-gox-client-props")) : [];
        inst.props = el.getAttribute("data-gox-client-props");
        inst.comp = mount($rt, styles, ctx, ...props);
        // The element already shows this HTML. Rendering sets the handlers.
        const tpl = document.createElement("template");
        tpl.innerHTML = renderLocally(inst);
        if (tpl.content.childNodes.length !== 1) continue; // Only a single element can be told apart from the page
      } catch (err) {
        if (!(err instanceof RangeError)) console.error(err);
        continue;
      }
      instances.set(el, inst);
    }
    for (const id of givenBack) if (!shown.has(id)) givenBack.delete(id);
  }

  // Rules the server did not send, because its copy of the component never showed the
  // element that needs them.
  const rules = new Set();
  function addRule(key, css) {
    if (!css || rules.has(key)) return;
    rules.add(key);
    let el = document.getElementById("gox-client-styles");
    if (!el) {
      el = document.createElement("style");
      el.id = "gox-client-styles";
      document.head.appendChild(el);
    }
    el.append(css);
  }

  function renderLocally(inst) {
    inst.handlers = {};
    inst.binders = {};
    inst.next = 0;
    const w = { s: "" };
    inst.comp.render(w);
    return w.s;
  }

  function finishLocalRender(inst) {
    $rt.start();
    const html = renderLocally(inst);
    const tpl = document.createElement("template");
    tpl.innerHTML = html.trim();
    const next = tpl.content.firstElementChild;
    for (const name of ["data-gox-client", "data-gox-client-id", "data-gox-client-props"]) {
      if (inst.el.hasAttribute(name)) next.setAttribute(name, inst.el.getAttribute(name));
    }
    rendering = inst;
    try {
      morphNode(inst.el, next);
    } finally {
      rendering = null;
    }
  }

  // Handles an event in the browser. Returns false when el does not belong to a component
  // that runs here.
  function runLocally(el, id, value) {
    const inst = instanceOf(el);
    if (!inst) return false;
    const step = { binds: collectBinds(inst.el), id: id || "", value: value === undefined ? null : value };
    remember(inst, step);
    let maybePromise;
    try {
      $rt.start();
      for (const [key, val] of Object.entries(step.binds)) inst.binders[key]?.(val);
      if (id) maybePromise = inst.handlers[id]?.(step.value === null ? [] : [step.value]);
      if (maybePromise && typeof maybePromise.then === "function") {
        maybePromise.then(
          () => {
            try {
              finishLocalRender(inst);
            } catch (err) {
              if (!(err instanceof RangeError)) console.error(err);
              giveBack(inst, err);
            }
          },
          (err) => {
            if (!(err instanceof RangeError)) console.error(err);
            giveBack(inst, err);
          }
        );
        return true;
      }
      finishLocalRender(inst);
    } catch (err) {
      if (!(err instanceof RangeError)) console.error(err);
      giveBack(inst, err);
      return true;
    }
    return true;
  }

  function remember(inst, step) {
    const last = inst.steps[inst.steps.length - 1];
    // Dragging a slider makes many steps that only set a number. The last one is enough.
    const plain = (s) => !s.id && Object.values(s.binds).every((v) => /^(\d{1,15}|true|false)$/.test(v));
    if (last && plain(last) && plain(step)) inst.steps.pop();
    inst.steps.push(step);
    if (inst.steps.length > MAX_STEPS) inst.lost = true;
    if (inst.lost) inst.steps = [];
  }

  function giveBack(inst, err) {
    if (isStatic) {
      // There is no server to ask, so the page keeps what it shows.
      console.error(`GoVex: ${inst.name} cannot do this in the browser: ${err.message}`);
      instances.delete(inst.el);
      return;
    }
    if (inst.lost || JSON.stringify(inst.steps).length > 100000) {
      console.warn(`GoVex: ${inst.name} starts again, because too much happened to repeat it on the server`);
      inst.steps = [];
    }
    instances.delete(inst.el);
    stopped = true;
    if (ws && ws.readyState === WebSocket.OPEN) repeatOnServer(inst);
    else waitingForServer.push(inst);
  }

  function repeatOnServer(inst) {
    givenBack.add(inst.id);
    send({ type: "replay", steps: inst.steps });
  }

  function readControlValue(el) {
    return el.type === "checkbox" ? String(el.checked) : el.value;
  }

  // Collect all buffered [data-gox-bind] values and stamp sync tracking metadata
  function collectBinds(scope, seq) {
    const binds = {};
    scope.querySelectorAll("[data-gox-bind]").forEach((el) => {
      const key = el.getAttribute("data-gox-bind");
      if (!key || (scope === root && instanceOf(el))) return;
      const val = readControlValue(el);
      binds[key] = val;
      el.__goxLastSent = val;
      if (seq > 0) {
        el.__goxSentSeq = seq;
      }
    });
    return binds;
  }

  function dispatchInputOrLiveBind(target) {
    if (!root.contains(target)) return;
    if (runLocally(target, target.getAttribute("data-gox-on-input"), readControlValue(target))) return;
    const seq = ++clientSeq;
    const val = readControlValue(target);
    target.__goxLastSent = val;
    target.__goxSentSeq = seq;

    if (target.hasAttribute("data-gox-on-input")) {
      const id = target.getAttribute("data-gox-on-input");
      markPending(target, seq);
      send({ type: "event", id, value: val, seq, binds: collectBinds(root, seq) }, target, "input");
      return;
    }
    if (target.hasAttribute("data-gox-live")) {
      send({ type: "bind", seq, binds: collectBinds(root, seq) });
    }
  }

  // Delegated click handler (client-only @js, SPA links, and server events)
  root.addEventListener("click", (e) => {
    const jsTarget = e.target.closest("[data-gox-js-click]");
    if (jsTarget && root.contains(jsTarget)) {
      runJS(jsTarget.getAttribute("data-gox-js-click"), {}, false, jsTarget, e);
    }

    const link = e.target.closest("a[data-gox-link]");
    if (link && root.contains(link) && !isStatic) {
      // The browser handles links to other sites, new tabs and downloads.
      const native = link.hasAttribute("download") || !/^(_self)?$/i.test(link.target);
      const url = native ? null : routeURL(link.getAttribute("href") || "/");
      if (url && !e.defaultPrevented && e.button === 0 && !e.metaKey && !e.ctrlKey && !e.shiftKey && !e.altKey) {
        e.preventDefault();
        const href = url.pathname + url.search;
        const replace = link.getAttribute("data-gox-replace") === "1";
        const cur = location.pathname + location.search;
        if (cur === href) {
          // Same page: only the fragment can differ, so the server has nothing to render.
          if (url.hash !== location.hash) {
            saveScroll();
            history[replace ? "replaceState" : "pushState"](null, "", href + url.hash);
          }
          if (!scrollToHash(url.hash)) window.scrollTo(0, 0);
          return;
        }
        const samePath = url.pathname === location.pathname;
        // <router.Link noFocus> opts this navigation out of focus movement
        // (the route title is still announced). Same-URL clicks produce no
        // nav patch, so only arm the flag when the URL actually changes.
        suppressNextRouteFocus = link.hasAttribute("data-gox-no-focus");
        saveScroll();
        // A query-only change re-renders the same page and keeps its scroll position.
        if (!samePath) pendingScroll = { hash: url.hash };
        history[replace ? "replaceState" : "pushState"](null, "", href + url.hash);
        currentPath = url.pathname;
        send({ type: "navigate", path: href });
        return;
      }
    }

    const srvTarget = e.target.closest("[data-gox-on-click]");
    if (srvTarget && root.contains(srvTarget)) {
      const id = srvTarget.getAttribute("data-gox-on-click");
      if (runLocally(srvTarget, id)) return;
      const seq = ++clientSeq;
      markPending(srvTarget, seq);
      send({ type: "event", id, seq, binds: collectBinds(root, seq) }, srvTarget, "click");
    }
  });

  window.addEventListener("popstate", (e) => {
    if (isStatic) return;
    // Back/forward always moves focus to the restored page content.
    suppressNextRouteFocus = false;
    const y = e.state && typeof e.state.goxY === "number" ? e.state.goxY : undefined;
    if (location.pathname === currentPath) {
      if (y !== undefined) window.scrollTo(0, y);
    } else {
      pendingScroll = { y, hash: location.hash };
    }
    currentPath = location.pathname;
    send({ type: "navigate", path: location.pathname + location.search });
  });

  // Delegated form submit handler
  root.addEventListener("submit", (e) => {
    const form = e.target.closest("[data-gox-on-submit]");
    if (!form || !root.contains(form)) return;
    e.preventDefault();
    clearAllDebounces();
    const id = form.getAttribute("data-gox-on-submit");
    if (runLocally(form, id)) return;
    const seq = ++clientSeq;
    markPending(form, seq);
    send({ type: "event", id, seq, binds: collectBinds(root, seq) }, form, "submit");
  });

  // Delegated input handler for client @js, onInput={...}, and debounced bind:live={...}
  root.addEventListener("input", (e) => {
    const jsTarget = e.target.closest("[data-gox-js-input]");
    if (jsTarget && root.contains(jsTarget)) {
      runJS(jsTarget.getAttribute("data-gox-js-input"), {}, false, jsTarget, e);
    }

    const target = e.target.closest("[data-gox-on-input], [data-gox-live]");
    if (!target || !root.contains(target)) return;

    const isDiscrete =
      target.tagName === "SELECT" ||
      (target.tagName === "INPUT" && (target.type === "checkbox" || target.type === "radio"));
    if (isDiscrete && !target.hasAttribute("data-gox-on-input")) {
      return;
    }

    const prevTimer = debounceTimers.get(target);
    if (prevTimer) {
      clearTimeout(prevTimer);
      debounceTimers.delete(target);
    }

    let delay = 150;
    if (isDiscrete || instanceOf(target)) {
      delay = 0;
    } else if (target.hasAttribute("data-gox-live")) {
      const parsed = Number.parseInt(target.getAttribute("data-gox-live") || "150", 10);
      if (Number.isFinite(parsed) && parsed >= 0) {
        delay = parsed;
      }
    }

    if (delay === 0) {
      dispatchInputOrLiveBind(target);
      return;
    }
    const timer = setTimeout(() => {
      debounceTimers.delete(target);
      dispatchInputOrLiveBind(target);
    }, delay);
    debounceTimers.set(target, timer);
  });

  // Delegated change handler for client @js, onChange={...}, and immediate live sync on commit/select/checkbox
  root.addEventListener("change", (e) => {
    const t = e.target;
    if (t && t.tagName === "INPUT" && t.type === "file" &&
        (t.hasAttribute("data-gox-on-upload") || t.hasAttribute("data-gox-upload-to"))) {
      const files = t.files ? Array.from(t.files) : [];
      t.value = "";
      performUpload(t, files, "data-gox-on-upload");
      return;
    }
    const jsTarget = e.target.closest("[data-gox-js-change]");
    if (jsTarget && root.contains(jsTarget)) {
      runJS(jsTarget.getAttribute("data-gox-js-change"), {}, false, jsTarget, e);
    }

    const target = e.target.closest("[data-gox-on-change], [data-gox-live]");
    if (!target || !root.contains(target)) return;

    const prevTimer = debounceTimers.get(target);
    if (prevTimer) {
      clearTimeout(prevTimer);
      debounceTimers.delete(target);
    }

    const val = readControlValue(target);
    if (runLocally(target, target.getAttribute("data-gox-on-change"), val)) return;
    if (target.hasAttribute("data-gox-on-change")) {
      const id = target.getAttribute("data-gox-on-change");
      const seq = ++clientSeq;
      target.__goxLastSent = val;
      target.__goxSentSeq = seq;
      markPending(target, seq);
      send({ type: "event", id, value: val, seq, binds: collectBinds(root, seq) }, target, "change");
      return;
    }
    if (target.hasAttribute("data-gox-live") && target.__goxLastSent !== val) {
      const seq = ++clientSeq;
      target.__goxLastSent = val;
      target.__goxSentSeq = seq;
      send({ type: "bind", seq, binds: collectBinds(root, seq) });
    }
  });

  // Delegated keyboard and focus handlers for client @js and onKeyDown/onKeyUp/onFocus/onBlur.
  // Key events pass ev.key as the handler argument. focus/blur do not bubble, so the
  // delegated listeners use focusin/focusout and map them to the onFocus/onBlur attributes.
  function delegateEvent(domEvent, name, withKey) {
    const jsAttr = "data-gox-js-" + name;
    const srvAttr = "data-gox-on-" + name;
    root.addEventListener(domEvent, (e) => {
      if (!e.target || typeof e.target.closest !== "function") return;
      if (withKey && e.isComposing) return;

      const jsTarget = e.target.closest("[" + jsAttr + "]");
      if (jsTarget && root.contains(jsTarget)) {
        runJS(jsTarget.getAttribute(jsAttr), {}, false, jsTarget, e);
      }

      const target = e.target.closest("[" + srvAttr + "]");
      if (!target || !root.contains(target)) return;
      clearAllDebounces();
      const id = target.getAttribute(srvAttr);
      if (runLocally(target, id, withKey ? e.key : undefined)) return;
      const seq = ++clientSeq;
      const payload = { type: "event", id, seq, binds: collectBinds(root, seq) };
      if (withKey) payload.value = e.key;
      markPending(target, seq);
      send(payload, target, name);
    });
  }
  delegateEvent("keydown", "keydown", true);
  delegateEvent("keyup", "keyup", true);
  delegateEvent("focusin", "focus", false);
  delegateEvent("focusout", "blur", false);

  // Delegated hover handlers (pointerenter/pointerleave/mouseenter/mouseleave).
  // These events do not bubble, so listen to their bubbling counterparts and filter
  // out transitions between descendants using relatedTarget containment.
  function delegateHoverEvent(domEvent, name) {
    const jsAttr = "data-gox-js-" + name;
    const srvAttr = "data-gox-on-" + name;
    root.addEventListener(domEvent, (e) => {
      if (!e.target || typeof e.target.closest !== "function") return;
      const rel = e.relatedTarget;

      const jsTarget = e.target.closest("[" + jsAttr + "]");
      if (jsTarget && root.contains(jsTarget) && (!rel || !jsTarget.contains(rel))) {
        runJS(jsTarget.getAttribute(jsAttr), {}, false, jsTarget, e);
      }

      const target = e.target.closest("[" + srvAttr + "]");
      if (!target || !root.contains(target) || (rel && target.contains(rel))) return;
      clearAllDebounces();
      const id = target.getAttribute(srvAttr);
      if (runLocally(target, id, undefined)) return;
      const seq = ++clientSeq;
      send({ type: "event", id, seq, binds: collectBinds(root, seq) }, target, name);
    });
  }
  delegateHoverEvent("pointerover", "pointerenter");
  delegateHoverEvent("pointerout", "pointerleave");
  delegateHoverEvent("mouseover", "mouseenter");
  delegateHoverEvent("mouseout", "mouseleave");

  // Built-in (onUpload / onDropFiles -> /_gox/upload) and custom (upload:to + upload:onDone) file uploads.
  async function performUpload(target, files, handlerAttr) {
    if (!files || !files.length) return;
    const errID = target.getAttribute("data-gox-on-upload-error");
    const emitUploadError = (msg) => {
      if (!errID) return;
      const seq = ++clientSeq;
      send({ type: "event", id: errID, value: msg, seq, binds: collectBinds(root, seq) }, target, "upload-error");
    };
    const maxBytes = Number(target.getAttribute("data-gox-upload-max-bytes") || "0");
    if (maxBytes > 0) {
      for (let i = 0; i < files.length; i++) {
        if (files[i].size > maxBytes) {
          emitUploadError(`file "${files[i].name}" exceeds max size (${maxBytes} bytes)`);
          return;
        }
      }
    }
    const customURL = target.getAttribute("data-gox-upload-to");
    // The same number as maxUploadFiles in upload.go.
    if (!customURL && files.length > 64) {
      emitUploadError("too many files (max 64)");
      return;
    }
    const doneID = target.getAttribute("data-gox-on-upload-done");
    const handlerID = target.getAttribute(handlerAttr);
    const fd = new FormData();
    if (!customURL) {
      if (!handlerID) return;
      fd.append("sid", clientSessionID);
      fd.append("id", handlerID);
    }
    if (target.dataset) {
      for (const [k, v] of Object.entries(target.dataset)) {
        if (k.startsWith("upload") && k.length > 6) {
          const field = k.slice(6, 7).toLowerCase() + k.slice(7);
          fd.append(field, v);
        }
      }
    }
    for (let i = 0; i < files.length; i++) {
      fd.append("files", files[i], files[i].name);
    }
    try {
      const url = customURL || `/_gox/upload?sid=${encodeURIComponent(clientSessionID)}`;
      const progID = target.getAttribute("data-gox-on-upload-progress");
      if (progID && typeof XMLHttpRequest === "function") {
        let lastSent = 0;
        const emitProgress = (loaded, total) => {
          const pct = total > 0 ? Math.min(100, Math.round((loaded / total) * 100)) : 0;
          const seq = ++clientSeq;
          send({ type: "event", id: progID, value: `${pct}:${loaded}:${total}`, seq, binds: collectBinds(root, seq) }, target, "upload-progress");
        };
        await new Promise((resolve) => {
          const xhr = new XMLHttpRequest();
          xhr.open("POST", url);
          xhr.upload.onprogress = (ev) => {
            if (!ev.lengthComputable) return;
            const now = Date.now();
            if (now - lastSent < 80 && ev.loaded < ev.total) return;
            lastSent = now;
            emitProgress(ev.loaded, ev.total);
          };
          xhr.onload = () => {
            if (xhr.status >= 200 && xhr.status < 300) {
              if (customURL && doneID) {
                const seq = ++clientSeq;
                send({ type: "event", id: doneID, seq, binds: collectBinds(root, seq) }, target, "upload-done");
              }
            } else {
              emitUploadError((xhr.responseText || `upload failed (HTTP ${xhr.status})`).trim());
            }
            resolve();
          };
          xhr.onerror = () => {
            emitUploadError("upload network error");
            resolve();
          };
          xhr.send(fd);
        });
        return;
      }
      const res = await fetch(url, { method: "POST", body: fd });
      if (!res.ok) {
        const txt = await res.text().catch(() => "");
        emitUploadError((txt || `upload failed (HTTP ${res.status})`).trim());
        return;
      }
      if (customURL && doneID) {
        const seq = ++clientSeq;
        send({ type: "event", id: doneID, seq, binds: collectBinds(root, seq) }, target, "upload-done");
      }
    } catch (err) {
      emitUploadError(err && err.message ? err.message : "upload network error");
    }
  }

  root.addEventListener("dragover", (e) => {
    if (!e.target || typeof e.target.closest !== "function") return;
    const zone = e.target.closest("[data-gox-on-dropfiles], [data-gox-upload-to]");
    if (zone && e.dataTransfer && Array.prototype.includes.call(e.dataTransfer.types || [], "Files")) {
      e.preventDefault();
    }
  });

  root.addEventListener("drop", (e) => {
    if (!e.target || typeof e.target.closest !== "function") return;
    const zone = e.target.closest("[data-gox-on-dropfiles], [data-gox-upload-to]");
    if (!zone || !e.dataTransfer || !e.dataTransfer.files || !e.dataTransfer.files.length) return;
    e.preventDefault();
    performUpload(zone, Array.from(e.dataTransfer.files), "data-gox-on-dropfiles");
  });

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

  // The document's node for an element found in the HTML, or null when the two differ.
  let prevDynamicCSS = "";
  let activeLeavingCount = 0;

  function parseCSSTimeList(val) {
    if (!val) return [0];
    return val.split(",").map((part) => {
      const s = part.trim();
      if (s.endsWith("ms")) return parseFloat(s) || 0;
      if (s.endsWith("s")) return (parseFloat(s) || 0) * 1000;
      return 0;
    });
  }

  function maxCSSTotalMs(durs, delays) {
    const d = parseCSSTimeList(durs);
    const l = parseCSSTimeList(delays);
    let max = 0;
    const n = Math.max(d.length, l.length);
    for (let i = 0; i < n; i++) {
      const dur = d[i % d.length];
      const del = l[i % l.length];
      if (dur > 0 && dur + del > max) max = dur + del;
    }
    return max;
  }

  function hasLeavingRule(node, cssText) {
    const check = (el) => {
      if (!el.classList || el.classList.length === 0) return false;
      for (let i = 0; i < el.classList.length; i++) {
        const cls = el.classList[i];
        if (cls.startsWith("gx-") && cssText.includes("." + cls + "[data-gox-leaving]")) {
          return true;
        }
      }
      return false;
    };
    if (check(node)) return true;
    const desc = node.querySelectorAll ? node.querySelectorAll("[class*='gx-']") : [];
    for (let i = 0; i < desc.length; i++) {
      if (check(desc[i])) return true;
    }
    return false;
  }

  function exitDurationMs(node) {
    const els = [node];
    if (node.querySelectorAll) {
      const desc = node.querySelectorAll("[class*='gx-']");
      for (let i = 0; i < desc.length; i++) els.push(desc[i]);
    }
    let maxMs = 0;
    for (let i = 0; i < els.length; i++) {
      let cs;
      try {
        cs = getComputedStyle(els[i]);
      } catch {
        continue;
      }
      const tm = maxCSSTotalMs(cs.transitionDuration, cs.transitionDelay);
      const am = maxCSSTotalMs(cs.animationDuration, cs.animationDelay);
      if (tm > maxMs) maxMs = tm;
      if (am > maxMs) maxMs = am;
    }
    return Math.min(maxMs, 5000);
  }

  function removeChildWithExit(fromParent, node) {
    if (!node || node.nodeType !== Node.ELEMENT_NODE || node.__goxLeaving) {
      fromParent.removeChild(node);
      return;
    }
    if (window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches) {
      fromParent.removeChild(node);
      return;
    }
    const curStyleEl = document.getElementById("gox-dynamic-styles");
    const curCSS = curStyleEl ? curStyleEl.textContent : "";
    const cssText = prevDynamicCSS && prevDynamicCSS !== curCSS ? prevDynamicCSS + "\n" + curCSS : curCSS;
    if (!cssText.includes("[data-gox-leaving]") || !hasLeavingRule(node, cssText)) {
      fromParent.removeChild(node);
      return;
    }
    const prevKeep = prevDynamicCSS && prevDynamicCSS !== curCSS ? prevDynamicCSS : "";
    let tempStyle = null;
    if (prevKeep) {
      tempStyle = document.getElementById("gox-leaving-styles");
      if (!tempStyle) {
        tempStyle = document.createElement("style");
        tempStyle.id = "gox-leaving-styles";
        document.head.appendChild(tempStyle);
      }
      if (activeLeavingCount === 0) {
        tempStyle.textContent = prevKeep;
      } else if (!tempStyle.textContent.includes(prevKeep)) {
        tempStyle.textContent += "\n" + prevKeep;
      }
    }
    node.__goxLeaving = true;
    node.removeAttribute("data-gox-key");
    node.style.pointerEvents = "none";
    if (document.activeElement && node.contains(document.activeElement) && typeof document.activeElement.blur === "function") {
      document.activeElement.blur();
    }
    node.setAttribute("aria-hidden", "true");
    void node.offsetWidth;
    node.setAttribute("data-gox-leaving", "");
    const maxMs = exitDurationMs(node);
    if (maxMs <= 0) {
      if (node.parentNode) node.parentNode.removeChild(node);
      if (tempStyle && activeLeavingCount === 0) tempStyle.remove();
      return;
    }
    activeLeavingCount++;
    setTimeout(() => {
      if (node.parentNode) node.parentNode.removeChild(node);
      activeLeavingCount = Math.max(0, activeLeavingCount - 1);
      if (activeLeavingCount === 0) {
        const ls = document.getElementById("gox-leaving-styles");
        if (ls) ls.remove();
      }
    }, maxMs + 34);
  }

  function locate(el) {
    if (el.node !== undefined) return el.node;
    el.node = null;
    let cur = root;
    if (el.parent) {
      const parent = locate(el.parent);
      if (!parent) return null;
      el.parent.nodes ||= Array.from(parent.children).filter((c) => !c.__goxLeaving);
      cur = el.parent.nodes[el.index];
      if (!cur || cur.localName.toLowerCase() !== el.tag) return null;
    }
    if (cur.hasAttribute && cur.hasAttribute("data-gox-ignore")) return null;
    let liveChildCount = 0;
    for (let i = 0; i < cur.children.length; i++) {
      if (!cur.children[i].__goxLeaving) liveChildCount++;
    }
    if (liveChildCount !== el.children || instances.has(cur)) return null;
    return (el.node = cur);
  }

  // The morphing key of a child element, or null for text nodes and unkeyed
  // elements (empty keys count as unkeyed).
  function childKey(node) {
    if (!node || node.nodeType !== Node.ELEMENT_NODE) return null;
    // A component that runs in the browser keeps its state with its element.
    return node.getAttribute("data-gox-key") || node.getAttribute("data-gox-client-id") || null;
  }

  function morphChildren(fromParent, toParent) {
    const fromNodes = Array.from(fromParent.childNodes).filter((n) => !n.__goxLeaving);
    const toNodes = Array.from(toParent.childNodes);

    // Keyed morphing: when incoming children carry data-gox-key, existing DOM
    // nodes are matched by key and moved with insertBefore instead of being
    // recreated positionally, so list inserts, removals and reorders keep DOM
    // identity — focus, selection and half-typed input state stay attached to
    // the right item. Non-keyed siblings keep positional matching among
    // themselves; duplicate keys fall back to plain positional morphing.
    if (toNodes.some((n) => childKey(n) !== null)) {
      const toKeys = new Set();
      let duplicated = false;
      for (const n of toNodes) {
        const k = childKey(n);
        if (k === null) continue;
        if (toKeys.has(k)) {
          duplicated = true;
          break;
        }
        toKeys.add(k);
      }
      if (!duplicated) {
        morphKeyedChildren(fromParent, fromNodes, toNodes);
        return;
      }
    }

    const max = Math.max(fromNodes.length, toNodes.length);

    for (let i = 0; i < max; i++) {
      const cur = fromNodes[i];
      const next = toNodes[i];

      if (!cur && next) {
        fromParent.appendChild(next.cloneNode(true));
      } else if (cur && !next) {
        removeChildWithExit(fromParent, cur);
      } else if (cur && next) {
        morphNode(cur, next);
      }
    }
  }

  // Reconciles keyed children: reuses live nodes, inserts fresh clones in
  // order, and removes the old children that are no longer wanted.
  function morphKeyedChildren(fromParent, fromNodes, toNodes) {
    const reusable = new Map();
    const unkeyed = [];
    for (const node of fromNodes) {
      const k = childKey(node);
      if (k === null) {
        unkeyed.push(node);
      } else if (!reusable.has(k)) {
        reusable.set(k, node);
      }
    }

    const placed = new Set();
    let cursor = null; // last child already sitting at its final position
    for (const next of toNodes) {
      const k = childKey(next);
      let live = null;
      if (k !== null) {
        live = reusable.get(k) || null;
      } else {
        while (unkeyed.length > 0) {
          const cand = unkeyed.shift();
          if (cand.parentNode === fromParent) {
            live = cand;
            break;
          }
        }
      }

      if (!live) {
        const fresh = next.cloneNode(true);
        fromParent.insertBefore(fresh, cursor ? cursor.nextSibling : fromParent.firstChild);
        cursor = fresh;
        continue;
      }

      placed.add(live);
      const after = morphNode(live, next);
      const anchor = cursor ? cursor.nextSibling : fromParent.firstChild;
      if (after !== anchor) {
        fromParent.insertBefore(after, anchor);
      }
      cursor = after;
    }

    for (const node of fromNodes) {
      if (!placed.has(node) && node.parentNode === fromParent) {
        removeChildWithExit(fromParent, node);
      }
    }
  }

  function morphNode(cur, next) {
    if (cur.nodeType !== next.nodeType || cur.nodeName !== next.nodeName) {
      return replaceNode(cur, next);
    }

    if (cur.nodeType === Node.TEXT_NODE) {
      if (cur.textContent !== next.textContent) {
        cur.textContent = next.textContent;
      }
      return cur;
    }

    if (cur.nodeType === Node.ELEMENT_NODE) {
      if (
        (cur.hasAttribute && cur.hasAttribute("data-gox-ignore")) ||
        (next.hasAttribute && next.hasAttribute("data-gox-ignore"))
      ) {
        return cur;
      }
      const inst = instances.get(cur);
      if (inst && inst !== rendering) {
        // New values for the parameters make a new instance on the server, so the page
        // takes its HTML and the browser starts the component again from it.
        if (
          next.getAttribute("data-gox-client-id") === inst.id &&
          next.getAttribute("data-gox-client") === inst.name &&
          next.getAttribute("data-gox-client-props") === inst.props
        )
          return cur;
        instances.delete(cur);
      }
      const isTextControl =
        cur.tagName === "TEXTAREA" ||
        (cur.tagName === "INPUT" && cur.type !== "checkbox" && cur.type !== "radio");
      const isCheckedControl =
        cur.tagName === "INPUT" && (cur.type === "checkbox" || cur.type === "radio");

      let shouldSyncVal = true;
      let nextVal = "";
      let shouldSyncChecked = true;
      let nextChecked = false;
      if (isTextControl) {
        const prevServerVal =
          cur.__goxServerVal !== undefined
            ? cur.__goxServerVal
            : cur.tagName === "TEXTAREA"
              ? cur.hasAttribute("value")
                ? cur.getAttribute("value") ?? ""
                : cur.defaultValue
              : cur.getAttribute("value") ?? "";
        nextVal =
          cur.tagName === "TEXTAREA"
            ? next.hasAttribute("value")
              ? next.getAttribute("value") ?? ""
              : next.textContent
            : next.getAttribute("value") ?? "";

        const handlerChanged =
          cur.getAttribute("data-gox-on-input") !== next.getAttribute("data-gox-on-input") ||
          cur.getAttribute("data-gox-on-change") !== next.getAttribute("data-gox-on-change") ||
          cur.getAttribute("data-gox-bind") !== next.getAttribute("data-gox-bind");

        if (handlerChanged && !next.hasAttribute("data-gox-key")) {
          const prevTimer = debounceTimers.get(cur);
          if (prevTimer) {
            clearTimeout(prevTimer);
            debounceTimers.delete(cur);
          }
          cur.__goxServerVal = undefined;
          cur.__goxLastSent = undefined;
          cur.__goxSentSeq = 0;
          shouldSyncVal = true;
        } else {
          const isFocused = document.activeElement === cur;
          const hasPendingDebounce = debounceTimers.has(cur);
          const hasInFlight = (cur.__goxSentSeq || 0) > lastAck;
          const userHasUnsentEdits =
            cur.__goxLastSent === undefined
              ? cur.value !== prevServerVal
              : cur.value !== cur.__goxLastSent;
          const serverChangedValue =
            cur.__goxLastSent !== undefined
              ? nextVal !== cur.__goxLastSent
              : nextVal !== prevServerVal;

          shouldSyncVal = !hasPendingDebounce && !hasInFlight && (!isFocused || (!userHasUnsentEdits && serverChangedValue));
        }
      } else if (isCheckedControl) {
        const prevServerChecked =
          cur.__goxServerChecked !== undefined
            ? cur.__goxServerChecked
            : cur.hasAttribute("checked");
        nextChecked = next.hasAttribute("checked");
        if (cur.checked !== nextChecked) {
          // Picking a radio button changes the others in its group too, and those send nothing.
          const radio = cur.type === "radio";
          const group = radio && cur.name
            ? Array.from(root.querySelectorAll(`input[type="radio"][name="${CSS.escape(cur.name)}"]`)).filter((el) => el.form === cur.form)
            : [cur];
          const sentSeq = Math.max(0, ...group.map((el) => el.__goxSentSeq || 0));
          // The server has the last word on what it was told, and not on what it was not.
          const unsent = radio ? sentSeq === 0 : cur.__goxLastSent !== String(cur.checked);
          shouldSyncChecked = sentSeq <= lastAck && (!unsent || nextChecked !== prevServerChecked);
        }
      }

      // Sync attributes (skip value/checked overwrite on controls with newer local edits)
      for (const attr of Array.from(next.attributes)) {
        if (isTextControl && attr.name === "value" && !shouldSyncVal) {
          continue;
        }
        if (isCheckedControl && attr.name === "checked" && !shouldSyncChecked) {
          continue;
        }
        if (cur.getAttribute(attr.name) !== attr.value) {
          cur.setAttribute(attr.name, attr.value);
        }
      }
      for (const attr of Array.from(cur.attributes)) {
        if (isTextControl && attr.name === "value" && !shouldSyncVal) {
          continue;
        }
        if (isCheckedControl && attr.name === "checked" && !shouldSyncChecked) {
          continue;
        }
        if (attr.name === "data-gox-pending" && pendingEls.has(cur)) {
          continue;
        }
        if (!next.hasAttribute(attr.name)) {
          cur.removeAttribute(attr.name);
        }
      }

      if (isTextControl) {
        cur.__goxServerVal = nextVal;
        if (shouldSyncVal && cur.value !== nextVal) {
          cur.value = nextVal;
        }
        if (cur.tagName === "TEXTAREA") {
          return cur;
        }
      } else if (isCheckedControl) {
        cur.__goxServerChecked = nextChecked;
        if (shouldSyncChecked) {
          cur.checked = nextChecked;
          // Otherwise checking a rejected box again would count as nothing new to send.
          if (cur.type === "checkbox" && cur.__goxLastSent !== undefined) cur.__goxLastSent = String(nextChecked);
        }
      }

      morphChildren(cur, next);

      if (cur.tagName === "SELECT") {
        const hasInFlight = document.activeElement === cur && (cur.__goxSentSeq || 0) > lastAck;
        // Multiple selects manage per-option selectedness via their options;
        // forcing .value on them would drop the extra selections.
        if (!hasInFlight && !cur.multiple) {
          const selectVal = expectedSelectValue(next, cur);
          if (selectVal !== null && cur.value !== selectVal) {
            cur.value = selectVal;
          }
        }
      }
      return cur;
    }
    return cur;
  }

  // The expected <select> value: the explicit value attribute first, otherwise
  // the <option selected> element for bound selects whose selection is rendered
  // on the options instead of the select itself. Unbound selects return null so
  // a user-chosen value survives patches after interaction.
  function expectedSelectValue(next, cur) {
    const attrVal = next.getAttribute("value");
    if (attrVal !== null) {
      return attrVal;
    }
    const isBound =
      cur.hasAttribute("data-gox-bind") ||
      cur.hasAttribute("data-gox-live") ||
      cur.hasAttribute("data-gox-on-change") ||
      cur.hasAttribute("data-gox-on-input");
    if (!isBound) {
      return null;
    }
    const opt = next.querySelector("option[selected]");
    if (opt) {
      return optionValue(opt);
    }
    const first = next.querySelector("option");
    return first ? optionValue(first) : "";
  }

  function optionValue(opt) {
    const v = opt.getAttribute("value");
    return v !== null ? v : (opt.textContent || "").trim();
  }

  // Replaces `cur` with a clone of `next` without ever dropping the node
  // holding focus out of the document: the clone is inserted before the old
  // node first and the old node is removed after, so a focused control is not
  // blurred mid-morph.
  function replaceNode(cur, next) {
    const parent = cur.parentNode;
    const fresh = next.cloneNode(true);
    if (!parent) {
      return fresh;
    }
    const wasActive = document.activeElement === cur;
    const hadSelection =
      wasActive &&
      typeof cur.selectionStart === "number" &&
      typeof cur.selectionEnd === "number";
    const selStart = hadSelection ? cur.selectionStart : null;
    const selEnd = hadSelection ? cur.selectionEnd : null;
    parent.insertBefore(fresh, cur);
    parent.removeChild(cur);
    restoreFocus(fresh, wasActive, selStart, selEnd);
    return fresh;
  }

  // If the replaced node was the active element, focus the replacement and put
  // the caret/selection back where the user had it.
  function restoreFocus(el, wasActive, selStart, selEnd) {
    if (!wasActive) return;
    try {
      el.focus();
    } catch {
      // non-focusable replacement: nothing sensible to restore
    }
    if (selStart === null || selEnd === null) return;
    const isTextControl =
      el.tagName === "TEXTAREA" ||
      (el.tagName === "INPUT" && el.type !== "checkbox" && el.type !== "radio");
    if (isTextControl && typeof el.setSelectionRange === "function") {
      try {
        el.setSelectionRange(selStart, selEnd);
      } catch {
        // read-only or detached control: leave the caret at the default spot
      }
    }
  }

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
})();
