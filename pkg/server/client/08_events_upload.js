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

