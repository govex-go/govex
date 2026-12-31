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

