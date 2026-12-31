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

