  // Zero-network pointer CSS custom properties (--gx-px, --gx-py, --gx-nx, --gx-ny)
  (() => {
    const reducedMotion =
      typeof window !== "undefined" &&
      typeof window.matchMedia === "function" &&
      window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    if (reducedMotion) return;

    let pendingEl = null;
    let pendingX = 0;
    let pendingY = 0;
    let rafId = 0;

    const flush = () => {
      rafId = 0;
      const el = pendingEl;
      if (!el || !el.isConnected) {
        pendingEl = null;
        return;
      }
      const rect = el.getBoundingClientRect();
      const w = rect.width || 1;
      const h = rect.height || 1;
      const px = pendingX - rect.left;
      const py = pendingY - rect.top;
      const nx = Math.max(-1, Math.min(1, (px / w) * 2 - 1));
      const ny = Math.max(-1, Math.min(1, (py / h) * 2 - 1));
      el.style.setProperty("--gx-px", px.toFixed(1) + "px");
      el.style.setProperty("--gx-py", py.toFixed(1) + "px");
      el.style.setProperty("--gx-nx", nx.toFixed(4));
      el.style.setProperty("--gx-ny", ny.toFixed(4));
      pendingEl = null;
    };

    root.addEventListener(
      "pointermove",
      (e) => {
        const target = e.target && typeof e.target.closest === "function"
          ? e.target.closest("[data-gox-pointer]")
          : null;
        if (!target) return;
        pendingEl = target;
        pendingX = e.clientX;
        pendingY = e.clientY;
        if (!rafId && typeof requestAnimationFrame === "function") {
          rafId = requestAnimationFrame(flush);
        }
      },
      { passive: true }
    );

    root.addEventListener(
      "pointerleave",
      (e) => {
        const target = e.target;
        if (!target || typeof target.matches !== "function" || !target.matches("[data-gox-pointer]")) {
          return;
        }
        if (pendingEl === target) {
          pendingEl = null;
        }
        target.style.setProperty("--gx-nx", "0");
        target.style.setProperty("--gx-ny", "0");
      },
      true
    );
  })();
