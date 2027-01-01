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
    let tzParam = "";
    try {
      const tz = Intl.DateTimeFormat().resolvedOptions().timeZone || "";
      const tzo = -new Date().getTimezoneOffset();
      if (tz) tzParam += `&tz=${encodeURIComponent(tz)}`;
      if (Number.isFinite(tzo)) tzParam += `&tzo=${encodeURIComponent(String(tzo))}`;
    } catch {}
    const wsPath = `/_gox/ws?partial=2&path=${loc}${ssrParam}&sid=${encodeURIComponent(clientSessionID)}${tzParam}${isReconnect && !isDev ? "&recover=1" : ""}`;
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
            if (hasTransitionPreset && typeof root.animate === "function") {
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

