/* Vitrine runtime: injected into every artifact page. */
(function () {
  "use strict";
  var boot = window.__VITRINE__ || {};
  if (window.vitrine && window.vitrine.__runtime) return;
  var api = boot.api || "";
  var appOrigin = boot.app || "*";
  var root = document.documentElement;
  var inFrame = window.parent && window.parent !== window;

  function post(type, data) {
    if (!inFrame) return;
    var msg = Object.assign({ vitrine: 1, type: type }, data || {});
    try { window.parent.postMessage(msg, appOrigin); } catch (e) { /* parent gone */ }
  }

  function request(method, path, body) {
    if (!api) return Promise.reject(new Error("Vitrine storage is unavailable outside Vitrine"));
    var init = { method: method, headers: {} };
    if (body !== undefined) {
      init.headers["Content-Type"] = "application/json";
      init.body = JSON.stringify(body);
    }
    return fetch(api + path, init).then(function (r) {
      if (r.status === 404 && method === "GET") return null;
      return parse(r);
    });
  }

  // Errors carry the server's code (e.g. unsupported_type, rate_limited) and HTTP status.
  function parse(r) {
    if (r.status === 204) return null;
    return r.json().catch(function () { return null; }).then(function (j) {
      if (r.ok) return j;
      var e = (j && j.error) || {};
      var err = new Error(e.message || "Request failed (" + r.status + ")");
      err.code = e.code || "error";
      err.status = r.status;
      throw err;
    });
  }

  function scopeOf(opts) {
    if (opts === true) return "shared";
    return opts && opts.shared ? "shared" : "user";
  }
  function keyPath(scope, key) { return "/kv/" + scope + "/" + encodeURIComponent(String(key)); }

  var storage = {
    get: function (key, opts) {
      return request("GET", keyPath(scopeOf(opts), key)).then(function (j) { return j ? j.value : null; });
    },
    set: function (key, value, opts) {
      return request("PUT", keyPath(scopeOf(opts), key), value === undefined ? null : value).then(function () { return value; });
    },
    delete: function (key, opts) {
      return request("DELETE", keyPath(scopeOf(opts), key)).then(function () { return true; });
    },
    list: function (prefix, opts) {
      if (typeof prefix === "object" && prefix !== null) { opts = prefix; prefix = ""; }
      var q = prefix ? "?prefix=" + encodeURIComponent(prefix) : "";
      return request("GET", "/kv/" + scopeOf(opts) + q).then(function (j) { return (j && j.items) || []; });
    },
    subscribe: function (cb) {
      listeners.push(cb);
      openEvents();
      return function () { listeners = listeners.filter(function (l) { return l !== cb; }); };
    }
  };

  var listeners = [];
  var es = null;
  function openEvents() {
    if (es || !api || typeof EventSource === "undefined") return;
    es = new EventSource(api + "/events");
    es.addEventListener("kv", function (e) {
      var d;
      try { d = JSON.parse(e.data); } catch (_) { return; }
      if (d.key === "__localStorage") return;
      var ev = { key: d.key, value: d.value, deleted: !!d.deleted, shared: d.scope === "shared", scope: d.scope === "shared" ? "shared" : "user" };
      listeners.slice().forEach(function (l) { try { l(ev); } catch (err) { console.error(err); } });
    });
  }

  // AI: sample() streams over SSE and runs page-side tools in a loop.
  var limits = boot.ai && typeof boot.ai === "object" ? boot.ai : null;
  var JSON_RULE = "Reply with a single valid JSON value only: no prose, no Markdown code fences.";

  function aiError(code, message, text) {
    var e = new Error(message);
    e.code = code;
    if (text) e.text = text;
    return e;
  }

  function readImage(blob) {
    if (!limits || !limits.images) return Promise.reject(aiError("images_unsupported", "Image inputs are not enabled on this instance"));
    if (!blob || !blob.type || blob.size > limits.maxImageBytes) {
      return Promise.reject(aiError("invalid_input", "Images must be typed Blobs of at most " + (limits.maxImageBytes >> 20) + " MB"));
    }
    return new Promise(function (resolve, reject) {
      var fr = new FileReader();
      fr.onload = function () { resolve({ media_type: blob.type, data: String(fr.result).split(",")[1] || "" }); };
      fr.onerror = function () { reject(aiError("invalid_input", "Could not read an image")); };
      fr.readAsDataURL(blob);
    });
  }

  function aiCall(body, signal, onDelta) {
    return fetch(api + "/ai", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body), signal: signal }).then(function (r) {
      if (!r.ok || (r.headers.get("Content-Type") || "").indexOf("text/event-stream") !== 0) {
        return r.json().catch(function () { return null; }).then(function (j) {
          var err = j && j.error;
          if (!r.ok) throw aiError((err && err.code) || "ai_error", (err && err.message) || "AI request failed (" + r.status + ")");
          return j;
        });
      }
      var reader = r.body.getReader(), dec = new TextDecoder(), buf = "", result = null;
      function handle(block) {
        var ev = "message", data = "";
        block.split("\n").forEach(function (l) {
          if (l.indexOf("event:") === 0) ev = l.slice(6).trim();
          else if (l.indexOf("data:") === 0) data += l.slice(5).trim();
        });
        var d = data ? JSON.parse(data) : {};
        if (ev === "text") onDelta(d.delta || "");
        else if (ev === "error") throw aiError(d.code || "ai_error", d.message || "AI request failed");
        else if (ev === "done") result = d;
      }
      function pump() {
        return reader.read().then(function (x) {
          if (!x.done) buf += dec.decode(x.value, { stream: true });
          var i;
          while ((i = buf.indexOf("\n\n")) >= 0) { handle(buf.slice(0, i)); buf = buf.slice(i + 2); }
          if (!x.done) return pump();
          if (!result) throw aiError("ai_error", "The AI stream ended early");
          return result;
        });
      }
      return pump();
    });
  }

  function sample(input, opts) {
    opts = opts || {};
    if (!limits) return Promise.reject(aiError("not_configured", "AI is not available on this page"));
    var messages;
    if (typeof input === "string") messages = [{ role: "user", content: input }];
    else if (Array.isArray(input)) messages = input.map(function (m) { return { role: m.role, content: m.content }; });
    else return Promise.reject(aiError("invalid_input", "input must be a string or an array of messages"));
    var tools = opts.tools || [];
    var text = "", turns = [], base;

    function emit(delta) {
      text += delta;
      if (opts.onText) { try { opts.onText({ text: text, delta: delta }); } catch (e) { console.error(e); } }
    }
    function runTool(call) {
      var tool = tools.filter(function (t) { return t.name === call.name; })[0];
      if (!tool) return Promise.resolve({ id: call.id, content: "Unknown tool " + call.name, is_error: true });
      return Promise.resolve().then(function () { return tool.execute(call.input); }).then(function (v) {
        return { id: call.id, content: typeof v === "string" ? v : JSON.stringify(v === undefined ? null : v) };
      }, function (e) {
        return { id: call.id, content: String((e && e.message) || e), is_error: true };
      });
    }
    function step() {
      var first = true;
      function onDelta(d) {
        if (!d) return;
        // Text from successive tool turns reads as one answer.
        if (first && text && !/\n$/.test(text)) d = "\n\n" + d;
        first = false;
        emit(d);
      }
      return aiCall(Object.assign({}, base, { turns: turns }), opts.signal, onDelta).then(function (res) {
        if (first) onDelta(res.text);
        if (!res.tool_calls || !res.tool_calls.length) return { text: text, truncated: !!res.truncated };
        if (opts.signal && opts.signal.aborted) throw aiError("aborted", "The request was aborted");
        return Promise.all(res.tool_calls.map(runTool)).then(function (results) {
          turns.push({ turn: res.turn, results: results });
          return step();
        });
      });
    }
    return Promise.all((opts.images || []).map(readImage)).then(function (images) {
      base = {
        messages: messages, system: opts.system, max_tokens: opts.maxTokens || opts.max_tokens, model_tier: opts.modelTier,
        images: images, stream: true,
        tools: tools.map(function (t) { return { name: t.name, description: t.description || "", input_schema: t.inputSchema }; })
      };
      return step();
    }).catch(function (e) {
      if (e && e.name === "AbortError") e = aiError("aborted", "The request was aborted");
      else if (!e || !e.code) e = aiError("ai_error", String((e && e.message) || e));
      if (text && !e.text) e.text = text;
      throw e;
    });
  }
  sample.json = function (input, opts) {
    opts = Object.assign({}, opts);
    opts.system = (opts.system ? opts.system + "\n\n" : "") + JSON_RULE;
    return sample(input, opts).then(function (r) {
      var t = r.text.trim().replace(/^```(?:json)?\s*/i, "").replace(/\s*```$/, "");
      try { return JSON.parse(t); } catch (e) { throw aiError("invalid_json", "The model did not return valid JSON", r.text); }
    });
  };
  sample.limits = function () {
    return Promise.resolve(limits ? Object.assign({}, limits) : { images: false, tools: false, stream: false, modelTiers: [] });
  };

  var ai = {
    available: !!limits,
    complete: function (input, opts) {
      opts = opts || {};
      return sample(input, { system: opts.system, maxTokens: opts.max_tokens || opts.maxTokens }).then(function (r) { return r.text; });
    }
  };

  // Assets: files the page uploads, kept with the artifact outside its versions.
  var contentBase = api.replace(/_api$/, "");
  function assetOut(j) {
    return { id: j.id, url: j.url, name: j.name, contentType: j.content_type, sizeBytes: j.size, createdAt: j.created_at, mine: !!j.mine };
  }
  var assets = {
    available: !!(api && boot.user),
    upload: function (blob, opts) {
      if (!api) return Promise.reject(new Error("Vitrine assets are unavailable outside Vitrine"));
      if (!blob || typeof blob.size !== "number") return Promise.reject(new TypeError("upload expects a File or Blob"));
      opts = opts || {};
      var name = opts.name || blob.name || "";
      return fetch(api + "/assets?name=" + encodeURIComponent(name), {
        method: "POST", headers: { "Content-Type": opts.type || blob.type || "application/octet-stream" }, body: blob
      }).then(parse).then(assetOut);
    },
    list: function () {
      return request("GET", "/assets").then(function (j) {
        return { assets: ((j && j.assets) || []).map(assetOut), usage: (j && j.usage) || null };
      });
    },
    delete: function (id) { return request("DELETE", "/assets/" + encodeURIComponent(id)).then(function () { return true; }); },
    url: function (id) { return contentBase + "_blob/" + encodeURIComponent(id); }
  };

  // Room: live messages and presence between the people who have the page open. Nothing persists.
  var rooms = {};
  function makeRoom(name) {
    if (rooms[name]) return rooms[name];
    var src = null, key = null, you = null, peers = {}, mine = null;
    var topics = {}, peerFns = [], waiting = [], timer = null, lastSent = 0;
    function list() {
      return Object.keys(peers).map(function (id) {
        var p = peers[id];
        return { id: p.id, user: p.user, state: p.state === undefined ? null : p.state, you: id === you };
      });
    }
    function firePeers() {
      var l = list();
      peerFns.slice().forEach(function (f) { try { f(l); } catch (err) { console.error(err); } });
    }
    function on(type, fn) {
      src.addEventListener(type, function (e) {
        var d;
        try { d = JSON.parse(e.data); } catch (_) { return; }
        fn(d);
      });
    }
    function connect() {
      if (src || !api || typeof EventSource === "undefined") return;
      src = new EventSource(api + "/room?name=" + encodeURIComponent(name));
      src.onerror = function () {
        if (!src || src.readyState !== 2) return; // 2 = closed: refused, not a dropped connection
        src = null; key = null;
        var err = new Error("could not join the room");
        waiting.splice(0).forEach(function (w) { w[1](err); });
      };
      on("hello", function (d) {
        key = d.key; you = d.you; peers = {};
        (d.peers || []).forEach(function (p) { peers[p.id] = p; });
        if (mine !== null) { peers[you].state = mine; sendPresence(); } // reconnected: restore our state
        firePeers();
        waiting.splice(0).forEach(function (w) { w[0](); });
      });
      on("peer", function (p) { peers[p.id] = p; firePeers(); });
      on("leave", function (d) { delete peers[d.id]; firePeers(); });
      on("msg", function (d) {
        (topics[d.topic] || []).concat(topics["*"] || []).forEach(function (f) {
          try { f(d.data, d.from, d.topic); } catch (err) { console.error(err); }
        });
      });
    }
    function joined() {
      connect();
      if (!src) return Promise.reject(new Error("Vitrine rooms are unavailable outside Vitrine"));
      return key ? Promise.resolve() : new Promise(function (res, rej) { waiting.push([res, rej]); });
    }
    function sendPresence() {
      timer = null; lastSent = Date.now();
      return request("POST", "/room/presence", { key: key, state: mine }).catch(function (e) {
        console.warn("[vitrine] presence not sent:", e.message);
      });
    }
    var r = {
      name: name,
      // emit reaches everyone else in the room; late joiners miss it.
      emit: function (topic, data) {
        return joined().then(function () {
          return request("POST", "/room/emit", { key: key, topic: String(topic), data: data === undefined ? null : data });
        }).then(function () {});
      },
      on: function (topic, fn) {
        connect();
        (topics[topic] = topics[topic] || []).push(fn);
        return function () { topics[topic] = (topics[topic] || []).filter(function (f) { return f !== fn; }); };
      },
      // presence merges into your state, which every peer sees (cursor, selection, status).
      presence: function (patch) {
        mine = Object.assign({}, mine || {}, patch || {});
        if (you && peers[you]) { peers[you].state = mine; firePeers(); }
        return joined().then(function () {
          if (!timer) timer = setTimeout(sendPresence, Math.max(0, 50 - (Date.now() - lastSent)));
        });
      },
      onPeers: function (fn) {
        connect();
        peerFns.push(fn);
        if (key) fn(list());
        return function () { peerFns = peerFns.filter(function (f) { return f !== fn; }); };
      },
      peers: function () { return list(); },
      join: function (n) { return makeRoom(String(n)); },
      leave: function () {
        if (src) src.close();
        src = null; key = null; you = null; peers = {};
        delete rooms[name];
      },
      canSendToClaudeSession: function () { return Promise.resolve("unavailable"); }
    };
    rooms[name] = r;
    return r;
  }
  var room = makeRoom("");

  var themeListeners = [];
  function systemTheme() {
    return window.matchMedia && matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
  }
  var vitrine = {
    __runtime: 1,
    artifact: boot.artifact || null,
    theme: boot.theme || systemTheme(),
    user: function () { return Promise.resolve(boot.user || null); },
    storage: storage,
    ai: ai,
    room: room,
    assets: assets,
    sample: limits ? sample : null,
    onTheme: function (cb) {
      themeListeners.push(cb);
      return function () { themeListeners = themeListeners.filter(function (l) { return l !== cb; }); };
    }
  };
  window.vitrine = vitrine;

  // Claude artifact compatibility: window.storage, window.claude.complete and window.claude.use.
  if (!("storage" in window)) {
    window.storage = {
      get: function (key, shared) {
        return storage.get(key, !!shared).then(function (v) { return v === null ? null : { key: key, value: v, shared: !!shared }; });
      },
      set: function (key, value, shared) {
        return storage.set(key, value, !!shared).then(function () { return { key: key, value: value, shared: !!shared }; });
      },
      delete: function (key, shared) {
        return storage.delete(key, !!shared).then(function () { return { key: key, deleted: true, shared: !!shared }; });
      },
      list: function (prefix, shared) {
        return storage.list(prefix || "", !!shared).then(function (items) {
          return { keys: items.map(function (i) { return i.key; }), prefix: prefix || "", shared: !!shared };
        });
      }
    };
  }
  if (!window.claude) {
    window.claude = {
      complete: function (prompt) { return ai.complete(prompt); },
      // Capability namespaces resolve later, never synchronously; unknown or unavailable ones resolve null.
      use: function (name) {
        var ns = { sample: limits ? sample : null, room: api ? room : null, assets: assets.available ? assets : null }[name] || null;
        return new Promise(function (res) { setTimeout(function () { res(ns); }, 0); });
      }
    };
  }

  // Sandboxed pages have no real localStorage: provide one persisted per viewer.
  function memoryStorage(initial, persist) {
    var m = new Map(Object.entries(initial || {}));
    var base = {
      get length() { return m.size; },
      key: function (i) { return Array.from(m.keys())[i] === undefined ? null : Array.from(m.keys())[i]; },
      getItem: function (k) { k = String(k); return m.has(k) ? m.get(k) : null; },
      setItem: function (k, v) { m.set(String(k), String(v)); persist(m); },
      removeItem: function (k) { m.delete(String(k)); persist(m); },
      clear: function () { m.clear(); persist(m); }
    };
    return new Proxy(base, {
      get: function (t, p) { if (p in t) return t[p]; return typeof p === "string" && m.has(p) ? m.get(p) : undefined; },
      set: function (t, p, v) { t.setItem(p, v); return true; },
      deleteProperty: function (t, p) { t.removeItem(p); return true; },
      has: function (t, p) { return p in t || m.has(p); },
      ownKeys: function () { return Array.from(m.keys()); },
      getOwnPropertyDescriptor: function (t, p) {
        if (m.has(p)) return { value: m.get(p), enumerable: true, configurable: true, writable: true };
        return undefined;
      }
    });
  }
  var lsTimer = null;
  function persistLocal(m) {
    if (!boot.user || !api) return;
    clearTimeout(lsTimer);
    lsTimer = setTimeout(function () {
      request("PUT", keyPath("user", "__localStorage"), Object.fromEntries(m)).catch(function (e) {
        console.warn("[vitrine] localStorage not saved:", e.message);
      });
    }, 400);
  }
  function install(name, value) {
    try { Object.defineProperty(window, name, { configurable: true, enumerable: true, get: function () { return value; } }); } catch (e) { /* keep native */ }
  }
  install("localStorage", memoryStorage(boot.ls, persistLocal));
  install("sessionStorage", memoryStorage({}, function () {}));
  try {
    var jar = "";
    Object.defineProperty(document, "cookie", { configurable: true, get: function () { return jar; }, set: function (v) { jar = String(v).split(";")[0]; } });
  } catch (e) { /* ignore */ }

  function applyTheme(t) {
    if (t !== "dark" && t !== "light") return;
    vitrine.theme = t;
    root.setAttribute("data-theme", t);
    root.style.colorScheme = t;
    themeListeners.slice().forEach(function (l) { try { l(t); } catch (err) { console.error(err); } });
  }
  if (boot.theme) applyTheme(boot.theme);

  // External links open in a new tab instead of navigating the frame.
  document.addEventListener("click", function (e) {
    if (e.defaultPrevented || picking) return;
    var a = e.target && e.target.closest ? e.target.closest("a[href]") : null;
    if (!a || a.target) return;
    var href = a.getAttribute("href") || "";
    if (/^https?:\/\//i.test(href) && href.indexOf(location.origin) !== 0) {
      e.preventDefault();
      window.open(href, "_blank", "noopener");
    }
  });

  // Comment pinning: pick an element, highlight anchors.
  var picking = false;
  var box = null;
  function ensureBox() {
    if (box) return box;
    box = document.createElement("div");
    box.setAttribute("data-vitrine-overlay", "");
    box.style.cssText = "position:fixed;pointer-events:none;z-index:2147483647;border:2px solid #E2553A;border-radius:6px;" +
      "background:rgba(226,85,58,.08);transition:all .08s ease-out;display:none";
    document.documentElement.appendChild(box);
    return box;
  }
  function frame(el) {
    var r = el.getBoundingClientRect();
    var b = ensureBox();
    b.style.display = "block";
    b.style.left = r.left - 3 + "px"; b.style.top = r.top - 3 + "px";
    b.style.width = r.width + 6 + "px"; b.style.height = r.height + 6 + "px";
  }
  function selectorOf(el) {
    if (el.id && document.querySelectorAll("#" + CSS.escape(el.id)).length === 1) return "#" + CSS.escape(el.id);
    var parts = [];
    while (el && el.nodeType === 1 && el !== document.body && el !== root && parts.length < 10) {
      if (el.id && document.querySelectorAll("#" + CSS.escape(el.id)).length === 1) { parts.unshift("#" + CSS.escape(el.id)); break; }
      var tag = el.tagName.toLowerCase();
      var idx = 1, sib = el;
      while ((sib = sib.previousElementSibling)) if (sib.tagName === el.tagName) idx++;
      parts.unshift(tag + ":nth-of-type(" + idx + ")");
      el = el.parentElement;
    }
    if (parts.length && parts[0].charAt(0) !== "#") parts.unshift("body");
    return parts.join(" > ");
  }
  function onMove(e) { if (e.target && e.target !== box) frame(e.target); }
  function onPick(e) {
    e.preventDefault(); e.stopPropagation();
    var el = e.target;
    var r = el.getBoundingClientRect();
    var text = (el.innerText || el.textContent || "").replace(/\s+/g, " ").trim().slice(0, 200);
    stopPick();
    post("pick:result", { anchor: {
      selector: selectorOf(el), text: text,
      x: r.width ? Math.round(((e.clientX - r.left) / r.width) * 1000) / 1000 : 0,
      y: r.height ? Math.round(((e.clientY - r.top) / r.height) * 1000) / 1000 : 0
    } });
  }
  function onKey(e) { if (e.key === "Escape") { stopPick(); post("pick:cancel"); } }
  function startPick() {
    if (picking) return;
    picking = true;
    root.style.cursor = "crosshair";
    document.addEventListener("mousemove", onMove, true);
    document.addEventListener("click", onPick, true);
    document.addEventListener("keydown", onKey, true);
  }
  function stopPick() {
    picking = false;
    root.style.cursor = "";
    if (box) box.style.display = "none";
    document.removeEventListener("mousemove", onMove, true);
    document.removeEventListener("click", onPick, true);
    document.removeEventListener("keydown", onKey, true);
  }
  function findAnchor(a) {
    var el = null;
    try { el = a.selector ? document.querySelector(a.selector) : null; } catch (e) { el = null; }
    if (el || !a.text) return el;
    var needle = a.text.slice(0, 60);
    var all = document.body ? document.body.querySelectorAll("*") : [];
    for (var i = all.length - 1; i >= 0; i--) {
      var t = (all[i].innerText || "").replace(/\s+/g, " ").trim();
      if (t && t.indexOf(needle) === 0 && t.length < needle.length + 400) return all[i];
    }
    return null;
  }
  function highlight(a) {
    var el = a && findAnchor(a);
    if (!el) return;
    el.scrollIntoView({ behavior: "smooth", block: "center" });
    setTimeout(function () {
      frame(el);
      var b = ensureBox();
      b.style.boxShadow = "0 0 0 6px rgba(226,85,58,.18)";
      setTimeout(function () { b.style.display = "none"; b.style.boxShadow = ""; }, 1600);
    }, 350);
  }

  window.addEventListener("message", function (e) {
    if (e.source !== window.parent) return;
    if (appOrigin !== "*" && e.origin !== appOrigin) return;
    var d = e.data;
    if (!d || d.vitrine !== 1) return;
    switch (d.type) {
      case "theme": applyTheme(d.theme); break;
      case "pick:start": startPick(); break;
      case "pick:stop": stopPick(); break;
      case "highlight": highlight(d.anchor); break;
      case "reload": location.reload(); break;
    }
  });

  window.addEventListener("error", function (e) { post("error", { message: String(e.message || "Script error") }); });
  window.addEventListener("unhandledrejection", function (e) {
    post("error", { message: String((e.reason && e.reason.message) || e.reason || "Unhandled rejection") });
  });

  function ready() {
    post("ready", { title: document.title });
    if (typeof ResizeObserver !== "undefined" && document.body) {
      var last = 0, t = null;
      new ResizeObserver(function () {
        clearTimeout(t);
        t = setTimeout(function () {
          var h = Math.ceil(document.documentElement.scrollHeight);
          if (Math.abs(h - last) > 2) { last = h; post("resize", { height: h }); }
        }, 50);
      }).observe(document.body);
    }
  }
  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", ready); else ready();
})();
