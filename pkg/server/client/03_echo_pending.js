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

