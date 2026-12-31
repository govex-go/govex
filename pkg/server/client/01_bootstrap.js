  const ssrMeta = document.querySelector('meta[name="gox-ssr"]');
  const initialSSRHash = (ssrMeta && ssrMeta.getAttribute("content")) || "";

  const isStatic = root.hasAttribute("data-gox-static"); // Exported page without a server
  const isDev = root.getAttribute("data-gox-dev") === "1";
  const transitionMode = root.getAttribute("data-gox-transitions") || "none";
  const hasTransitionPreset = transitionMode === "fade" || transitionMode === "slide";
  const transitionsEnabled = hasTransitionPreset || transitionMode === "custom";
  let trackViewport = root.getAttribute("data-gox-viewport") === "1";
  let lastSentVP = "";
  let vpTimer = null;
  const proto = location.protocol === "https:" ? "wss:" : "ws:";
  let ws = null;
  let retryDelay = 150;
  let hasConnectedOnce = false;
  let activeTransition = null;
  let clientSeq = 0;
  let lastAck = 0;
  let lastEventSeq = 0;
  let restoredSeq = 0; // The last event whose ack put the fields back
  let pageHTML = ""; // The page as the server last described it; partial patches build on it
  let shownHTML = null; // The page on screen, which is behind pageHTML while a view transition starts
  let pageGen = 0; // Version of the page on screen, sent with every event

