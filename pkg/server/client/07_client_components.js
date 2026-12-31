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

