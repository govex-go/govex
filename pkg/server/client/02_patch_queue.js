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
