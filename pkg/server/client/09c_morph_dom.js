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

