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

