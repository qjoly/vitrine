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
    // A framed page's parent is another artifact page, not the app.
    if (!inFrame || boot.framed) return;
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
    es.addEventListener("db", function (e) {
      try { dbChanged(JSON.parse(e.data).path); } catch (_) { /* ignore */ }
    });
    es.addEventListener("dbrules", function () { dbChanged(null); });
    // Changes made while the stream was down are not replayed: refetch every subscription.
    var dropped = false;
    es.addEventListener("error", function () { dropped = true; });
    es.addEventListener("open", function () { if (dropped) dbChanged(null); dropped = false; });
  }

  // Page database (claude.use("db")): JSON documents at slash paths, guarded by the artifact's rules.
  // Even segment counts are documents (tasks/t1), odd ones collections (tasks).
  var dbSubs = [];
  function dbChanged(path) {
    dbSubs.forEach(function (s) {
      var parent = path === null ? null : path.slice(0, path.lastIndexOf("/"));
      if (path === null || (s.coll ? parent === s.path : path === s.path)) dbRefresh(s);
    });
  }
  function dbRefresh(s) {
    clearTimeout(s.timer);
    s.timer = setTimeout(function () {
      s.run().then(function (snap) { if (s.live) s.next(snap); }, function (e) {
        if (!s.live) return;
        if (s.error) s.error(e); else console.warn("[vitrine] db snapshot failed:", e.message);
      });
    }, 30);
  }
  function dbSubscribe(path, coll, run, next, error) {
    var s = { path: path, coll: coll, run: run, next: next, error: error, live: true, timer: null };
    dbSubs.push(s);
    openEvents();
    dbRefresh(s);
    return function () { s.live = false; clearTimeout(s.timer); dbSubs = dbSubs.filter(function (x) { return x !== s; }); };
  }
  function dbPath(p) { return String(p).replace(/^\/+|\/+$/g, ""); }
  function dbId() {
    var a = new Uint8Array(15), chars = "0123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz", out = "";
    crypto.getRandomValues(a);
    for (var i = 0; i < a.length; i++) out += chars[a[i] % chars.length];
    return out;
  }
  function deepFreeze(o) {
    if (o && typeof o === "object" && !Object.isFrozen(o)) { Object.keys(o).forEach(function (k) { deepFreeze(o[k]); }); Object.freeze(o); }
    return o;
  }
  var dbMeta = Object.freeze({ fromCache: false, hasPendingWrites: false });
  function docSnap(path, d) {
    var data = d ? deepFreeze(d.data) : undefined;
    return Object.freeze({
      id: path.slice(path.lastIndexOf("/") + 1), path: path, ref: docRef(path), exists: !!d,
      version: d ? d.version : 0, updatedAt: d ? d.updated_at : null, updatedBy: d ? d.updated_by || null : null,
      data: function () { return data; },
      get: function (field) { return data ? data[field] : undefined; },
      metadata: dbMeta
    });
  }
  function dbOp(op, path, data, opts) {
    var o = { op: op, path: path };
    if (data !== undefined) o.data = data;
    if (opts && opts.ifVersion) o.if_version = opts.ifVersion;
    return o;
  }
  function dbWrite(ops) { return request("POST", "/db/write", { ops: ops }).then(function (j) { return j.results; }); }
  function first(list) { return list[0]; }
  function docRef(path) {
    var p = dbPath(path);
    var ref = {
      id: p.slice(p.lastIndexOf("/") + 1), path: p,
      get: function () {
        return request("GET", "/db/doc?path=" + encodeURIComponent(p)).then(function (j) { return docSnap(p, j && j.exists ? j.doc : null); });
      },
      set: function (data, opts) { return dbWrite([dbOp(opts && opts.merge ? "merge" : "set", p, data, opts)]).then(first); },
      update: function (data, opts) { return dbWrite([dbOp("update", p, data, opts)]).then(first); },
      delete: function (opts) { return dbWrite([dbOp("delete", p, undefined, opts)]).then(first); },
      onSnapshot: function (next, error) { return dbSubscribe(p, false, ref.get, next, error); },
      collection: function (name) { return dbQuery(p + "/" + dbPath(name)); }
    };
    return Object.freeze(ref);
  }
  function querySnap(docs) {
    return Object.freeze({ docs: docs, size: docs.length, empty: !docs.length, metadata: dbMeta, forEach: function (f) { docs.forEach(f); } });
  }
  function dbQuery(coll, state) {
    var c = dbPath(coll);
    state = state || { where: [], order_by: null, limit: 0 };
    function next(patch) { return dbQuery(c, Object.assign({}, state, patch)); }
    function run() {
      var all = [];
      function page(cursor) {
        var body = { collection: c, where: state.where, order_by: state.order_by, limit: state.limit || 1000, cursor: cursor };
        return request("POST", "/db/query", body).then(function (j) {
          all = all.concat(j.docs || []);
          return j.next_cursor && !state.limit ? page(j.next_cursor) : all;
        });
      }
      return page("").then(function (docs) { return querySnap(docs.map(function (d) { return docSnap(d.path, d); })); });
    }
    var q = {
      id: c.slice(c.lastIndexOf("/") + 1), path: c,
      where: function (field, op, value) { return next({ where: state.where.concat([{ field: field, op: op, value: value }]) }); },
      orderBy: function (field, direction) { return next({ order_by: { field: field, direction: direction || "asc" } }); },
      limit: function (n) { return next({ limit: n }); },
      get: run,
      onSnapshot: function (cb, error) { return dbSubscribe(c, true, run, cb, error); },
      doc: function (id) { return docRef(c + "/" + (id ? dbPath(id) : dbId())); },
      add: function (data) { var ref = docRef(c + "/" + dbId()); return ref.set(data).then(function () { return ref; }); }
    };
    return Object.freeze(q);
  }
  var db = api && boot.user ? Object.freeze({
    uid: boot.user.id,
    doc: docRef,
    collection: function (path) { return dbQuery(path); },
    deleteField: function () { return { __delete__: true }; },
    batch: function () {
      var ops = [];
      var b = {
        set: function (ref, data, opts) { ops.push(dbOp(opts && opts.merge ? "merge" : "set", ref.path, data, opts)); return b; },
        update: function (ref, data, opts) { ops.push(dbOp("update", ref.path, data, opts)); return b; },
        delete: function (ref, opts) { ops.push(dbOp("delete", ref.path, undefined, opts)); return b; },
        commit: function () { return dbWrite(ops); }
      };
      return b;
    }
  }) : null;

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

  // Embeds: a URL this page may load in an <iframe>, for the same viewer. Pages can't frame
  // their own token's URLs (frame-ancestors), so the server signs one for framing.
  // target: a path of this artifact, relative to this page, or { artifact, version, path }.
  var embedBases = {};
  function embedURL(target) {
    if (!api) return Promise.reject(new Error("Vitrine embeds are unavailable outside Vitrine"));
    var t = typeof target === "string" ? { path: target } : target || {};
    var own = !t.artifact || (boot.artifact && t.artifact === boot.artifact.id);
    var path = t.path || "";
    if (own) {
      var abs = new URL(path, location.href).href;
      path = abs.indexOf(contentBase) === 0 ? abs.slice(contentBase.length) : path;
    }
    path = path.replace(/^\/+/, "");
    var version = t.version === undefined || t.version === null ? undefined : t.version;
    var key = (own ? "" : t.artifact) + "@" + (version === undefined ? "" : version);
    if (!embedBases[key]) {
      embedBases[key] = request("POST", "/embed", { artifact: own ? "" : t.artifact, version: version });
      embedBases[key].catch(function () { delete embedBases[key]; });
    }
    return embedBases[key].then(function (j) {
      if (embedURLs.indexOf(j.url) < 0) embedURLs.push(j.url);
      watchEmbeds();
      return j.url + path;
    });
  }

  // Full screen for embeds: a button above the top-right corner of each frame loaded from an
  // embedURL. The viewer takes the stage full screen (a page can't) and the frame covers it from
  // the top layer, so the page's transforms and overflow don't matter. data-vitrine-fullscreen="off"
  // on the <iframe> opts out.
  var embedURLs = [], fsHost = null, fsRoot = null, fsExit = null, fsBtns = new Map(), fsCur = null;
  var FS_ICON = '<svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true">';
  var FS_OPEN = FS_ICON + '<path d="M8 3H3v5M16 3h5v5M8 21H3v-5M16 21h5v-5"/></svg>';
  var FS_CLOSE = FS_ICON + '<path d="M3 8h5V3M21 8h-5V3M3 16h5v5M21 16h-5v5"/></svg>';
  function isEmbed(f) {
    if (f.getAttribute("data-vitrine-fullscreen") === "off") return false;
    var src = f.src || "";
    return embedURLs.some(function (u) { return src.indexOf(u) === 0; });
  }
  function fsButton(label, html, onClick) {
    var b = document.createElement("button");
    b.type = "button";
    b.setAttribute("aria-label", label);
    b.title = label;
    b.innerHTML = html;
    b.addEventListener("click", onClick);
    fsRoot.appendChild(b);
    return b;
  }
  function watchEmbeds() {
    if (boot.framed || fsHost) return;
    fsHost = document.createElement("div");
    fsHost.setAttribute("data-vitrine-overlay", "");
    fsHost.style.cssText = "position:fixed;inset:0;width:auto;height:auto;margin:0;padding:0;border:0;background:transparent;overflow:visible;pointer-events:none;z-index:2147483646";
    fsRoot = fsHost.attachShadow({ mode: "open" });
    fsRoot.innerHTML = "<style>button{position:fixed;display:none;align-items:center;justify-content:center;width:28px;height:24px;padding:0;" +
      "border-radius:6px;border:1px solid rgba(0,0,0,.12);background:rgba(255,255,255,.92);color:#2b2a27;cursor:pointer;pointer-events:auto;" +
      "box-shadow:0 1px 3px rgba(0,0,0,.18)}button:hover{background:#fff}button:focus-visible{outline:2px solid #6b5bd6;outline-offset:1px}" +
      ":host([data-theme=dark]) button{background:rgba(32,32,40,.92);color:#ecebf2;border-color:rgba(255,255,255,.14)}" +
      ":host([data-theme=dark]) button:hover{background:#2c2c38}.close{top:12px;right:12px}</style>";
    fsExit = fsButton("Exit full screen", FS_CLOSE, function () { fsClose(true); });
    fsExit.className = "close";
    var css = document.createElement("style");
    css.textContent = "iframe[data-vitrine-full]::backdrop{background:#000}";
    (document.head || root).appendChild(css);
    (document.body || root).appendChild(fsHost);
    window.addEventListener("keydown", function (e) { if (e.key === "Escape" && fsCur) fsClose(true); });
    window.addEventListener("resize", function () { if (fsCur) fsLayout(); });
    (function loop() { fsUpdate(); requestAnimationFrame(loop); })();
  }
  function fsUpdate() {
    fsHost.setAttribute("data-theme", vitrine.theme);
    var seen = new Set(), W = innerWidth, H = innerHeight;
    Array.prototype.forEach.call(document.querySelectorAll("iframe"), function (f) {
      if (!isEmbed(f)) return;
      seen.add(f);
      var b = fsBtns.get(f);
      if (!b) { b = fsButton("Full screen", FS_OPEN, function () { fsOpen(f); }); fsBtns.set(f, b); }
      var r = f.getBoundingClientRect();
      var show = !fsCur && r.width >= 120 && r.height >= 60 && r.right > 0 && r.left < W && r.bottom > 0 && r.top < H;
      b.style.display = show ? "flex" : "none";
      if (show) {
        b.style.top = Math.max(4, r.top - 28) + "px";
        b.style.left = Math.min(r.right, W - 4) - 28 + "px";
      }
    });
    fsBtns.forEach(function (b, f) { if (!seen.has(f)) { b.remove(); fsBtns.delete(f); } });
    fsExit.style.display = fsCur ? "flex" : "none";
  }
  // Keeps the frame at the size the page gave it, scaled to the screen. A frame much taller than
  // the screen fits its width (at most 1.5×) and scrolls inside.
  function fsLayout() {
    var c = fsCur, W = innerWidth, H = innerHeight;
    var s = Math.min(W / c.w, H / c.h), h = c.h;
    if (s < 1 && s * c.w < W / 2) { s = Math.min(W / c.w, 1.5); h = H / s; }
    c.f.style.cssText = "position:fixed;inset:auto;left:" + (W - c.w * s) / 2 + "px;top:" + Math.max(0, (H - h * s) / 2) + "px;width:" + c.w + "px;height:" + h +
      "px;max-width:none;max-height:none;margin:0;padding:0;border:0;background:transparent;overflow:visible;transform:scale(" + s + ");transform-origin:0 0";
  }
  function topLayer(el, on) {
    try {
      if (on) { el.setAttribute("popover", "manual"); el.showPopover(); }
      else if (el.hasAttribute("popover")) { el.hidePopover(); el.removeAttribute("popover"); }
    } catch (e) { /* no popover support: stays in place */ }
  }
  function fsOpen(f) {
    if (fsCur) fsClose(false);
    fsCur = { f: f, w: f.offsetWidth, h: f.offsetHeight, style: f.getAttribute("style") };
    if (!fsCur.w || !fsCur.h) { fsCur = null; return; }
    f.setAttribute("data-vitrine-full", "");
    fsLayout();
    topLayer(f, true);
    topLayer(fsHost, true); // above the frame, for the exit button
    post("fullscreen", { on: true });
    fsUpdate();
  }
  function fsClose(tell) {
    var c = fsCur;
    if (!c) return;
    fsCur = null;
    topLayer(fsHost, false);
    topLayer(c.f, false);
    c.f.removeAttribute("data-vitrine-full");
    if (c.style === null) c.f.removeAttribute("style"); else c.f.setAttribute("style", c.style);
    if (tell) post("fullscreen", { on: false });
  }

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

  // User: who is viewing, and who the page's state names. Store ids only; resolve names when rendering.
  var me0 = boot.user || null;
  var role = (boot.artifact && boot.artifact.role) || "";
  var abilities = boot.can || {};
  var isOwner = !!me0 && role === "owner";
  var canEdit = !!me0 && (role === "owner" || role === "editor");
  var palette = ["#E2553A", "#2F7DD1", "#2E9E6A", "#B5622B", "#8A5CD6", "#C2417A", "#1F9AA8", "#6B7A1F"];
  function colorOf(id) {
    var h = 0;
    id = String(id || "");
    for (var i = 0; i < id.length; i++) h = (h * 31 + id.charCodeAt(i)) | 0;
    return palette[Math.abs(h) % palette.length];
  }
  function initialsAvatar(name, color) {
    var t = String(name || "").trim().split(/\s+/).map(function (w) { return w.charAt(0); }).join("").slice(0, 2).toUpperCase();
    t = t.replace(/[^\p{L}\p{N}]/gu, "") || "?";
    return "data:image/svg+xml," + encodeURIComponent('<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64"><rect width="64" height="64" rx="32" fill="' +
      color + '"/><text x="32" y="41" font-family="system-ui,sans-serif" font-size="26" font-weight="600" text-anchor="middle" fill="#fff">' + t + "</text></svg>");
  }
  function profileOf(id, p) {
    var color = colorOf(id), name = (p && p.name) || "";
    return { id: id, name: name, avatarUrl: (p && p.avatar_url) || initialsAvatar(name, color), color: color, email: null,
      isMe: !!me0 && id === me0.id, guest: !!(p && p.guest), roles: null };
  }
  function meNow() {
    var color = colorOf(me0 ? me0.id : ""), name = me0 ? me0.name || "" : "";
    return { id: me0 ? me0.id : null, name: name, avatarUrl: (me0 && me0.avatar_url) || initialsAvatar(name, me0 ? color : "#8A867E"),
      color: color, email: (me0 && me0.email) || null, isOwner: isOwner, canEdit: canEdit };
  }
  var people = {};
  function profiles(ids) {
    ids = Array.from(new Set((typeof ids === "string" ? [ids] : ids || []).map(String)));
    var missing = ids.filter(function (id) { return !(id in people); });
    var chunks = [];
    for (var i = 0; api && i < missing.length; i += 100) chunks.push(missing.slice(i, i + 100));
    return Promise.all(chunks.map(function (c) {
      return request("GET", "/people?ids=" + c.map(encodeURIComponent).join(",")).then(function (m) {
        c.forEach(function (id) { people[id] = profileOf(id, m && m[id]); });
      });
    })).catch(function () { /* unresolved entries below */ }).then(function () {
      var out = {};
      ids.forEach(function (id) { out[id] = people[id] || profileOf(id, null); });
      return out;
    });
  }
  // A newer search() supersedes pending ones: every caller gets the latest list.
  var searchTimer = null, searchWaiters = [];
  function search(q) {
    q = String(q || "").trim();
    return new Promise(function (res) {
      searchWaiters.push(res);
      clearTimeout(searchTimer);
      searchTimer = setTimeout(function () {
        var waiters = searchWaiters;
        searchWaiters = [];
        var run = q && api ? request("GET", "/people?q=" + encodeURIComponent(q)).then(function (list) {
          return (list || []).map(function (p) { return (people[p.id] = profileOf(p.id, p)); });
        }) : Promise.resolve(Object.keys(people).map(function (id) { return people[id]; }).filter(function (p) { return p.name; }));
        run.catch(function () { return []; }).then(function (list) {
          if (!q && me0 && !list.some(function (p) { return p.isMe; })) list.unshift(profileOf(me0.id, me0));
          list = list.slice(0, 8);
          waiters.forEach(function (w) { w(list); });
        });
      }, q ? 150 : 0);
    });
  }
  var user = {
    isOwner: function () { return Promise.resolve(isOwner); },
    canEdit: function () { return Promise.resolve(canEdit); },
    can: function (name) { return Promise.resolve(me0 ? abilities[String(name)] === true : null); },
    me: function () { return Promise.resolve(meNow()); },
    id: function () { return Promise.resolve(me0 ? me0.id : null); },
    name: function () { return Promise.resolve(me0 ? me0.name || "" : ""); },
    avatarUrl: function () { return Promise.resolve(me0 ? meNow().avatarUrl : null); },
    email: function () { return Promise.resolve((me0 && me0.email) || null); },
    profiles: profiles,
    search: search
  };
  // vitrine.user() keeps returning the raw viewer; its members are the Claude-style namespace.
  var userFn = function () { return Promise.resolve(boot.user || null); };
  // defineProperty: a function's own "name" is read-only.
  Object.keys(user).forEach(function (k) { Object.defineProperty(userFn, k, { value: user[k], enumerable: true }); });


  // Host bridge: the Vitrine viewer answers the page (comments, ui). Elsewhere (embed, own tab) nothing does.
  var host = null, hostWaiters = [], rid = 0, pending = {};
  function onHost(h) {
    host = h || {};
    hostWaiters.splice(0).forEach(function (w) { w(host); });
  }
  function hostReady() {
    if (host || !inFrame) return Promise.resolve(host);
    return new Promise(function (res) {
      hostWaiters.push(res);
      setTimeout(function () {
        var i = hostWaiters.indexOf(res);
        if (i >= 0) { hostWaiters.splice(i, 1); res(null); }
      }, 4000);
    });
  }
  function cErr(code, message) {
    var e = new Error(message || code);
    e.code = code;
    return e;
  }
  // The viewer may ask for consent first, so answers can take a while; a reading aloud takes as long as it lasts.
  function call(feature, type, data, endless) {
    return hostReady().then(function (h) {
      if (!h || !h[feature]) throw cErr("unavailable", "Only available inside the Vitrine viewer");
      return new Promise(function (res, rej) {
        var id = ++rid;
        pending[id] = { res: res, rej: rej };
        post(type, Object.assign({ rid: id }, data));
        if (!endless) setTimeout(function () {
          if (pending[id]) { delete pending[id]; rej(cErr("unavailable", "The viewer did not answer")); }
        }, 300000);
      });
    });
  }
  function onReply(d) {
    var p = pending[d.rid];
    if (!p) return;
    delete pending[d.rid];
    if (d.error) {
      var e = cErr(String(d.error.code || "upstream_error"), String(d.error.message || ""));
      if (d.error.reason) e.reason = String(d.error.reason);
      p.rej(e);
    } else p.res(d.value);
  }

  // Dictation and reading aloud: the viewer holds the microphone and the voice; the page only gets words.
  function handlerList() { return []; }
  function listen(list, fn, now) {
    if (typeof fn !== "function") throw cErr("invalid_argument", "Pass a function");
    list.push(fn);
    if (now) setTimeout(function () { if (list.indexOf(fn) >= 0) fn(now()); }, 0);
    return function () { var i = list.indexOf(fn); if (i >= 0) list.splice(i, 1); };
  }
  function fire(list, e) {
    list.slice().forEach(function (fn) { try { fn(e); } catch (err) { console.error(err); } });
  }
  // A call must come from the viewer's own click or key press in this page.
  function gesture(sticky) {
    var u = navigator.userActivation;
    return !u || (sticky ? u.hasBeenActive : u.isActive);
  }
  var dict = { state: "idle", partial: handlerList(), final: handlerList(), states: handlerList() };
  var dictation = Object.freeze({
    start: function (opts) {
      var ok = gesture(false);
      return later(function () {
        if (!ok) throw cErr("no_gesture", "Call start() from the viewer's click or key press, before awaiting anything");
        var lang = opts && opts.language;
        if (lang != null && (typeof lang !== "string" || !/^[a-zA-Z]{2,3}(-[a-zA-Z0-9]{2,8})?$/.test(lang))) {
          throw cErr("invalid_argument", "language must be a code such as \"es\" or \"es-MX\"");
        }
        return call("dictation", "dictation:start", { language: lang || "" }, true);
      }).then(function () {});
    },
    stop: function () {
      return dict.state === "idle" ? Promise.resolve() : call("dictation", "dictation:stop", {}, true).then(function () {});
    },
    active: function () { return dict.state !== "idle"; },
    onPartial: function (fn) { return listen(dict.partial, fn); },
    onFinal: function (fn) { return listen(dict.final, fn); },
    onState: function (fn) {
      return listen(dict.states, fn, dict.state !== "idle" ? function () { return { state: dict.state }; } : null);
    }
  });
  function onDictation(d) {
    if (d.kind === "state") {
      dict.state = String(d.state || "idle");
      fire(dict.states, d.reason ? { state: dict.state, reason: String(d.reason) } : { state: dict.state });
    } else if (d.kind === "partial") fire(dict.partial, { text: String(d.text || "") });
    else if (d.kind === "final") fire(dict.final, { text: String(d.text || "") });
  }

  var VOICES = ["buttery", "airy", "glassy", "rounded"];
  var speech = { state: "idle", states: handlerList(), lines: handlerList(), positions: handlerList() };
  function ttsLines(what, opts) {
    var o = opts || {};
    if (o.language != null && typeof o.language !== "string") throw cErr("invalid_argument", "language must be a string");
    var list = typeof what === "string" ? [{ text: what }] : what;
    if (!Array.isArray(list) || !list.length) throw cErr("invalid_argument", "Pass a text or a list of lines");
    if (list.length > 100) throw cErr("invalid_argument", "At most 100 lines");
    return list.map(function (l) {
      var text = l && typeof l.text === "string" ? l.text : "";
      if (!text.trim() || text.length > 2000) throw cErr("invalid_argument", "Each text must be 1 to 2,000 characters");
      if (l.language != null && typeof l.language !== "string") throw cErr("invalid_argument", "language must be a string");
      return {
        text: text,
        voice: VOICES.indexOf(l.voice || o.voice) >= 0 ? l.voice || o.voice : "",
        rate: typeof (l.rate != null ? l.rate : o.rate) === "number" ? l.rate != null ? l.rate : o.rate : null,
        language: l.language || o.language || "",
        id: l.id != null ? String(l.id).slice(0, 64) : undefined
      };
    });
  }
  function ttsSay(what, opts, append) {
    var ok = gesture(true);
    return later(function () {
      if (!ok) throw cErr("no_gesture", "The viewer has not clicked or typed in this page yet");
      return call("tts", "tts:speak", { lines: ttsLines(what, opts), append: !!append }, true);
    });
  }
  function ttsDo(type, data) { return call("tts", type, data || {}, true).then(function () {}); }
  var tts = Object.freeze({
    speak: function (what, opts) { return ttsSay(what, opts, false); },
    add: function (what, opts) { return ttsSay(what, opts, true); },
    stop: function () { return ttsDo("tts:stop"); },
    pause: function () { return ttsDo("tts:pause"); },
    resume: function () { return ttsDo("tts:resume"); },
    setRate: function (r) { return ttsDo("tts:rate", { rate: typeof r === "number" ? r : null }); },
    // The viewer's own control is always shown: pages draw theirs.
    soundButton: function () { return Promise.resolve(false); },
    mute: function () { return Promise.resolve(); },
    onSound: function () { return function () {}; },
    active: function () { return speech.state !== "idle"; },
    voices: function () { return Promise.resolve(VOICES.slice()); },
    languages: function () { return call("tts", "tts:languages", {}); },
    onState: function (fn) {
      return listen(speech.states, fn, speech.state !== "idle" ? function () { return { state: speech.state }; } : null);
    },
    onLine: function (fn) { return listen(speech.lines, fn); },
    onPosition: function (fn) { return listen(speech.positions, fn); }
  });
  function onTts(d) {
    if (d.kind === "state") {
      speech.state = String(d.state || "idle");
      fire(speech.states, d.reason ? { state: speech.state, reason: String(d.reason) } : { state: speech.state });
    } else if (d.kind === "line") fire(speech.lines, d.id != null ? { line: d.line, id: d.id } : { line: d.line });
    else if (d.kind === "position") fire(speech.positions, d.id != null ? { ms: d.ms, line: d.line, id: d.id } : { ms: d.ms, line: d.line });
  }

  // Comments: write-only, as the viewer. The viewer's panel shows every thread.
  function anchorOf(el, text) {
    if (!el || el.nodeType !== 1) throw cErr("invalid", "Expected an Element");
    var t = String(text != null ? text : el.innerText || el.textContent || "").replace(/\s+/g, " ").trim().slice(0, 200);
    var sel = selectorOf(el);
    return { path: sel, selector: sel, text: t, x: 0.5, y: 0.5 };
  }
  function plainText(text) {
    text = String(text == null ? "" : text);
    if (!text.trim() || new TextEncoder().encode(text).length > 4096 || /[\u0000-\u0008\u000B-\u001F\u007F]/.test(text)) {
      throw cErr("invalid", "Text must be 1 to 4096 bytes of plain text");
    }
    return text;
  }
  function threadRef(id) {
    if (typeof id !== "string" || !/^[A-Za-z0-9_-]{1,64}$/.test(id)) throw cErr("invalid", "Unknown threadId");
    return id;
  }
  function later(fn) { return Promise.resolve().then(fn); }
  var comments = {
    openComposer: function (target) {
      return later(function () {
        var a;
        if (target && target.range && typeof target.range.toString === "function") {
          var n = target.range.commonAncestorContainer;
          a = anchorOf(n && n.nodeType === 1 ? n : n && n.parentElement, target.range.toString());
        } else {
          a = anchorOf(target && target.element);
        }
        return call("comments", "comments:compose", { anchor: a });
      });
    },
    anchorFor: function (el) { return later(function () { return anchorOf(el); }); },
    create: function (opts) {
      return later(function () {
        var a = opts && opts.anchor;
        if (!a || typeof (a.selector || a.path) !== "string") throw cErr("invalid", "Pass the anchor anchorFor() returned");
        var anchor = { selector: String(a.selector || a.path), text: String(a.text || ""), x: +a.x || 0.5, y: +a.y || 0.5 };
        return call("comments", "comments:create", { anchor: anchor, text: plainText(opts.text) });
      });
    },
    reply: function (threadId, text) {
      return later(function () { return call("comments", "comments:reply", { threadId: threadRef(threadId), text: plainText(text) }); });
    },
    resolve: function (threadId, resolved) {
      return later(function () { return call("comments", "comments:resolve", { threadId: threadRef(threadId), resolved: !!resolved }); }).then(function () {});
    },
    delete: function (threadId) {
      return later(function () { return call("comments", "comments:delete", { threadId: threadRef(threadId) }); }).then(function () {});
    },
    canSendToClaude: function () { return Promise.resolve("off"); },
    sendToClaude: function () { return Promise.reject(cErr("claude_unavailable", "Vitrine has no Claude session to send this to")); }
  };

  // UI: the page draws the viewer's Share and Comment buttons; the viewer draws what they open.
  var CONTROLS = ["share", "comment", "people"];
  var uiClaims = {}, uiStates = {}, uiWatchers = { share: [], comment: [], people: [] };
  function claim(list) {
    var add = list === "all" ? CONTROLS : [].concat(list || []);
    var changed = false;
    add.forEach(function (c) {
      if (CONTROLS.indexOf(c) >= 0 && !uiClaims[c]) { uiClaims[c] = true; changed = true; }
    });
    if (changed) hostReady().then(function (h) { if (h && h.ui) post("ui:claim", { claims: Object.keys(uiClaims) }); });
  }
  function onUiState(control, state) {
    if (CONTROLS.indexOf(control) < 0) return;
    uiStates[control] = state || null;
    uiWatchers[control].slice().forEach(function (w) { try { w(uiStates[control]); } catch (e) { /* page error */ } });
  }
  function control(name) {
    return function (opts) {
      if (!opts || typeof opts.change !== "function" || (opts.at != null && !(opts.at instanceof Element))) {
        return Promise.reject(Object.assign(cErr("invalid_argument", "Pass {change} and, optionally, an Element as at"), {}));
      }
      var cb = function (st) { opts.change(st); };
      var ctl = {
        set: function (patch) {
          patch = patch || {};
          var clean = {};
          ["open", "menu", "list"].forEach(function (k) { if (typeof patch[k] === "boolean") clean[k] = patch[k]; });
          return hostReady().then(function (h) { if (h && h.ui) post("ui:set", { control: name, patch: clean }); });
        },
        release: function () { uiWatchers[name] = uiWatchers[name].filter(function (w) { return w !== cb; }); }
      };
      return hostReady().then(function (h) {
        if (!h || !h.ui) { cb(null); return ctl; }
        claim([name]);
        uiWatchers[name].push(cb);
        post("ui:watch", { control: name });
        cb(uiStates[name] || null);
        return ctl;
      });
    };
  }
  var ui = { share: control("share"), comment: control("comment"), people: control("people"), claim: claim };

  // <claude-share>, <claude-comment>, <claude-people>: empty, they draw a button; around one, they drive it.
  var TAG_CSS = ":host{display:inline-flex}:host([hidden]){display:none}button{font:500 13px/1 var(--claude-font-family,system-ui,sans-serif);" +
    "height:var(--claude-height,30px);padding:0 12px;border-radius:var(--claude-radius,8px);border:1px solid rgba(127,127,127,.32);" +
    "background:var(--claude-background,transparent);color:var(--claude-color,inherit);cursor:pointer;display:inline-flex;align-items:center;gap:6px}" +
    "button[aria-pressed=true]{background:rgba(127,127,127,.16)}button:disabled{opacity:.5;cursor:default}.n{font-size:11px;opacity:.7}" +
    ".f{display:inline-flex}.f:empty,.l:empty,.n:empty{display:none}.f>*{width:22px;height:22px;border-radius:50%;display:inline-grid;place-items:center;font-size:9.5px;" +
    "font-weight:600;color:#fff;object-fit:cover;box-shadow:0 0 0 2px var(--claude-background,Canvas)}.f>*+*{margin-left:-6px}:host([total]) button{padding:0 8px 0 4px}";
  var REFLECT = ["action", "access", "label", "description", "disabled", "badge", "count", "total"];
  // Children of a parser-created element are not there yet when it connects.
  function whenParsed(fn) {
    if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", fn, { once: true });
    else fn();
  }
  function faceNode(f) {
    var el;
    if (f && typeof f.photo === "string" && /^(https:|data:image\/)/.test(f.photo)) {
      el = document.createElement("img");
      el.src = f.photo;
      el.alt = "";
      el.referrerPolicy = "no-referrer";
    } else {
      el = document.createElement("span");
      el.textContent = (f && f.initials) || "?";
    }
    el.style.background = (f && f.color) || "#8A867E";
    el.title = (f && f.name) || "";
    return el;
  }
  function controlTag(name) {
    return class extends HTMLElement {
      connectedCallback() {
        if (this._started) return;
        this._started = true;
        this.setAttribute("hidden", "");
        whenParsed(this._setup.bind(this));
      }
      _setup() {
        var el = this;
        if (!el.isConnected || el._ctl) return;
        var own = el.firstElementChild, btn = own;
        if (el.shadowRoot) {
          own = null;
          btn = el.shadowRoot.querySelector("button");
        } else if (!own) {
          var root = el.attachShadow({ mode: "open" });
          root.innerHTML = "<style>" + TAG_CSS + '</style><button type="button" part="button"><span class="f"></span><span class="l"></span><span class="n"></span></button>';
          btn = root.querySelector("button");
        }
        ui[name]({ at: btn, change: function (st) {
          el._state = st;
          if (!st) { el.setAttribute("hidden", ""); return; }
          el.removeAttribute("hidden");
          REFLECT.forEach(function (k) { if (st[k] != null && st[k] !== "") el.setAttribute(k, String(st[k])); else el.removeAttribute(k); });
          if (st.open) el.setAttribute("open", ""); else el.removeAttribute("open");
          if (!own) {
            // People shows faces, not words; the label stays as the tooltip.
            var faces = name === "people" && Array.isArray(st.faces) ? st.faces.slice(0, 3) : [];
            btn.querySelector(".f").replaceChildren.apply(btn.querySelector(".f"), faces.map(faceNode));
            btn.querySelector(".l").textContent = faces.length ? "" : st.label || name;
            btn.querySelector(".n").textContent = name === "comment" && st.count ? String(st.count) : name === "people" && st.total > 3 ? "+" + (st.total - 3) : "";
            btn.title = st.disabled || st.description || st.label || "";
            btn.disabled = !!st.disabled;
            btn.setAttribute("aria-pressed", st.open ? "true" : "false");
          }
        } }).then(function (ctl) {
          el._ctl = ctl;
          if (btn._vitrineClick) return;
          btn._vitrineClick = true;
          btn.addEventListener("click", function () {
            if (el._state && !el._state.disabled && el._ctl) el._ctl.set({ open: !el._state.open });
          });
        });
      }
      disconnectedCallback() {
        if (this._ctl) this._ctl.release();
        this._ctl = null;
        this._started = false;
      }
    };
  }
  // <claude-header>: the page's own tools, then each control the page does not draw elsewhere.
  class HeaderTag extends HTMLElement {
    connectedCallback() {
      if (this._started) return;
      this._started = true;
      var el = this;
      el.style.display = "flex";
      el.style.alignItems = "center";
      el.style.gap = "8px";
      claim("all");
      whenParsed(function () {
        var spacer = document.createElement("span");
        spacer.style.flex = "1";
        el.appendChild(spacer);
        CONTROLS.forEach(function (n) {
          if (!document.querySelector("claude-" + n + ",vitrine-" + n)) el.appendChild(document.createElement("claude-" + n));
        });
      });
    }
  }
  if (window.customElements) {
    CONTROLS.forEach(function (n) {
      ["claude-", "vitrine-"].forEach(function (p) {
        if (!customElements.get(p + n)) customElements.define(p + n, controlTag(n));
      });
    });
    ["claude-header", "vitrine-header"].forEach(function (t) {
      if (!customElements.get(t)) customElements.define(t, class extends HeaderTag {});
    });
  }
  function autoClaim() {
    var m = document.querySelector('meta[name="vitrine-ui"]');
    if (m) claim(m.content.trim() === "all" ? "all" : m.content.split(/[\s,]+/).filter(Boolean));
  }

  var themeListeners = [];
  function systemTheme() {
    return window.matchMedia && matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
  }
  var vitrine = {
    __runtime: 1,
    artifact: boot.artifact || null,
    theme: boot.theme || systemTheme(),
    user: userFn,
    storage: storage,
    ai: ai,
    room: room,
    db: db,
    assets: assets,
    embedURL: embedURL,
    sample: limits ? sample : null,
    comments: comments,
    ui: ui,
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
        var hosted = { comments: comments, ui: ui, dictation: dictation, tts: tts }[name];
        if (hosted) {
          return hostReady().then(function (h) { return h && h[name] ? Object.freeze(hosted) : null; });
        }
        var ns = { sample: limits ? sample : null, room: api ? room : null, db: db, assets: assets.available ? assets : null, user: Object.freeze(user) }[name] || null;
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
    if (editor) editor.theme(t);
    // Pages this page embeds follow its theme.
    Array.prototype.forEach.call(document.querySelectorAll("iframe"), function (f) {
      try { f.contentWindow.postMessage({ vitrine: 1, type: "theme", theme: t }, "*"); } catch (err) { /* gone */ }
    });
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

  // Export, asked by the viewer: print (Save as PDF) or a PNG of the whole page, rendered here since the
  // viewer cannot read this frame.
  var kitSrc = String((document.currentScript && document.currentScript.src) || "/_kit/runtime.js");
  var kitBase = kitSrc.replace(/[?#].*$/, "").replace(/[^/]*$/, "");
  var CHROME = "[data-vitrine-overlay],claude-share,claude-comment,claude-people,vitrine-share,vitrine-comment,vitrine-people";
  var EXPAND = "overflow:visible!important;height:auto!important;max-height:none!important";
  var printing = null, exporting = false;

  // When the page itself does not scroll, its biggest scrolling element (a deck, an app's main pane) holds the content.
  function markScroller() {
    if (root.scrollHeight > root.clientHeight + 2 || !document.body) return null;
    var best = null, extra = 0, all = document.body.querySelectorAll("*");
    for (var i = 0; i < all.length; i++) {
      var el = all[i], more = el.scrollHeight - el.clientHeight;
      if (more <= extra || el.clientHeight < innerHeight / 2 || el.clientWidth < innerWidth / 2) continue;
      if (!/auto|scroll|overlay/.test(getComputedStyle(el).overflowY)) continue;
      best = el; extra = more;
    }
    if (!best) return null;
    var marked = [];
    for (var n = best; n && n !== root; n = n.parentElement) {
      n.setAttribute("data-vitrine-expand", n === best ? "1" : "0");
      marked.push(n);
    }
    return { el: best, extra: extra, marked: marked };
  }
  function unmark(m) {
    if (m) m.marked.forEach(function (n) { n.removeAttribute("data-vitrine-expand"); });
  }

  // Printing hides the runtime's controls, shows every scrolled-away part and prints on light paper (the kit
  // keeps its dark tokens to screens).
  function beforePrint() {
    if (printing) return;
    var s = document.createElement("style");
    s.textContent = "@media print{" + CHROME + "{display:none!important}[data-vitrine-expand]{" + EXPAND + "}[data-vitrine-expand=\"1\"]{flex:none!important}}";
    printing = { style: s, scroll: markScroller(), title: document.title, scheme: root.style.colorScheme };
    (document.head || root).appendChild(s);
    root.style.colorScheme = "light";
  }
  function afterPrint() {
    var p = printing;
    if (!p) return;
    printing = null;
    p.style.remove();
    unmark(p.scroll);
    document.title = p.title;
    root.style.colorScheme = p.scheme;
  }
  window.addEventListener("beforeprint", beforePrint);
  window.addEventListener("afterprint", afterPrint);

  // Asked by the viewer, a dark page first switches to light and gets a moment to redraw its charts and diagrams.
  function printPage(title) {
    var dark = vitrine.theme === "dark";
    if (dark) applyTheme("light");
    return new Promise(function (res) { setTimeout(res, dark ? 1200 : 0); }).then(function () {
      beforePrint();
      // Browsers name the PDF after the title.
      if (title) document.title = title;
      try {
        window.print();
      } finally {
        afterPrint();
        if (dark) applyTheme("dark");
      }
      return {};
    });
  }

  // Stylesheets are cross-origin to this sandboxed page, so the library cannot read their @font-face rules:
  // fetch them (CORS), keep the faces the page has loaded, and inline their files.
  var fontFiles = {};
  function faceKey(family, style, weight, range) {
    var w = String(weight || "normal").replace(/\bnormal\b/g, "400").replace(/\bbold\b/g, "700");
    var r = String(range || "U+0-10FFFF").toUpperCase().replace(/\s+/g, "").split(",").map(function (t) {
      t = t.replace(/^U\+/, "");
      var p = t.indexOf("?") >= 0 ? [t.replace(/\?/g, "0"), t.replace(/\?/g, "F")] : t.split("-");
      return parseInt(p[0], 16) + "-" + parseInt(p[1] || p[0], 16);
    }).join(",");
    return [String(family).replace(/["']/g, "").trim().toLowerCase(), style || "normal", w, r].join("|");
  }
  function dataUrl(url) {
    fontFiles[url] = fontFiles[url] || fetch(url).then(function (r) {
      if (!r.ok) throw new Error("font " + r.status);
      return r.blob();
    }).catch(function (e) {
      delete fontFiles[url];
      throw e;
    }).then(function (b) {
      return new Promise(function (res, rej) {
        var fr = new FileReader();
        fr.onload = function () { res(String(fr.result)); };
        fr.onerror = rej;
        fr.readAsDataURL(b);
      });
    });
    return fontFiles[url];
  }
  function fontCss() {
    if (!document.fonts) return Promise.resolve("");
    var loaded = {}, faces = [];
    document.fonts.forEach(function (f) {
      if (f.status === "loaded") loaded[faceKey(f.family, f.style, f.weight, f.unicodeRange)] = true;
    });
    function walk(rules, base, depth) {
      var jobs = [];
      Array.prototype.forEach.call(rules, function (r) {
        if (r.type === 5) faces.push({ style: r.style, base: base });
        else if (r.type === 3) jobs.push(sheet(r.styleSheet, new URL(r.href, base).href, depth + 1));
        else if (r.cssRules) jobs.push(walk(r.cssRules, base, depth));
      });
      return Promise.all(jobs);
    }
    function sheet(s, href, depth) {
      var rules = null;
      try { rules = s && s.cssRules; } catch (e) { rules = null; }
      if (rules) return walk(rules, (s && s.href) || href || location.href, depth);
      if (!href || depth > 3) return null;
      return fetch(href).then(function (r) { return r.ok ? r.text() : ""; }).then(function (text) {
        // Constructed sheets drop @import: follow them here.
        var imports = [];
        text = text.replace(/@import\s+(?:url\()?\s*["']?([^"')\s;]+)["']?\s*\)?[^;]*;/g, function (_, u) {
          imports.push(new URL(u, href).href);
          return "";
        });
        var c = new CSSStyleSheet();
        c.replaceSync(text);
        return Promise.all([walk(c.cssRules, href, depth)].concat(imports.map(function (u) { return sheet(null, u, depth + 1); })));
      }).catch(function () { return null; });
    }
    var sheets = Array.prototype.slice.call(document.styleSheets).concat(document.adoptedStyleSheets || []);
    return Promise.all(sheets.map(function (s) { return sheet(s, s.href, 0); })).then(function () {
      return Promise.all(faces.map(function (f) {
        var st = f.style, src = st.getPropertyValue("src");
        var m = /url\(\s*["']?([^"')]+)["']?\s*\)/.exec(src);
        if (!m || !loaded[faceKey(st.getPropertyValue("font-family"), st.getPropertyValue("font-style"), st.getPropertyValue("font-weight"), st.getPropertyValue("unicode-range"))]) return "";
        return dataUrl(new URL(m[1], f.base).href).then(function (u) {
          var decl = ["font-family", "font-style", "font-weight", "font-stretch", "unicode-range", "font-feature-settings", "font-variation-settings", "size-adjust", "ascent-override", "descent-override"]
            .map(function (p) { var v = st.getPropertyValue(p); return v ? p + ":" + v + ";" : ""; }).join("");
          return "@font-face{" + decl + "src:url(" + u + ")}";
        }, function () { return ""; });
      }));
    }).then(function (list) { return list.join("\n"); });
  }

  function background() {
    var els = [root, document.body];
    for (var i = 0; i < els.length; i++) {
      var c = els[i] && getComputedStyle(els[i]).backgroundColor;
      if (c && c !== "transparent" && !/rgba\(.*,\s*0\)$/.test(c)) return c;
    }
    var probe = document.createElement("div");
    probe.style.cssText = "position:absolute;background:Canvas";
    root.appendChild(probe);
    var canvas = getComputedStyle(probe).backgroundColor;
    probe.remove();
    return canvas;
  }

  // The library reads default styles from a srcdoc iframe, which this sandbox makes cross-origin:
  // hand it a style-free shadow root instead.
  function styleSandbox() {
    var host = document.createElement("div");
    host.setAttribute("data-vitrine-overlay", "");
    host.style.cssText = "all:initial;position:fixed;top:0;left:0;width:0;height:0;overflow:hidden;contain:strict";
    var body = host.attachShadow({ mode: "closed" });
    root.appendChild(host);
    return {
      remove: function () { host.remove(); },
      contentWindow: {
        document: { body: body, createElement: document.createElement.bind(document), createElementNS: document.createElementNS.bind(document) },
        getComputedStyle: window.getComputedStyle.bind(window)
      }
    };
  }

  // Canvas limits: 16384 px a side and 64 M pixels keep every browser rendering; beyond, the scale drops to 1, then the image is cut.
  var MAX_SIDE = 16384, MAX_AREA = 64e6;
  var shot = null;
  function pngPage(name) {
    shot = shot || import(kitBase + "vendor/modern-screenshot-4.7.0.mjs").catch(function (e) { shot = null; throw e; });
    var mark = null, sandbox = null;
    return Promise.all([shot, document.fonts && document.fonts.ready]).then(function (r) {
      var lib = r[0];
      return fontCss().catch(function () { return ""; }).then(function (css) {
        mark = markScroller();
        sandbox = styleSandbox();
        var w = Math.min(MAX_SIDE, Math.max(root.clientWidth, document.body ? document.body.scrollWidth : 0));
        var h = Math.max(root.scrollHeight, document.body ? document.body.scrollHeight : 0) + (mark ? mark.extra : 0);
        var scale = Math.min(2, MAX_SIDE / w, MAX_SIDE / h, Math.sqrt(MAX_AREA / (w * h)));
        var clipped = scale < 1;
        if (clipped) {
          scale = 1;
          h = Math.min(h, MAX_SIDE, Math.floor(MAX_AREA / w));
        }
        return lib.domToBlob(root, {
          width: w, height: h, scale: scale, type: "image/png", timeout: 15000,
          backgroundColor: background(),
          sandbox: sandbox,
          font: css ? { cssText: css } : undefined,
          filter: function (n) { return !(n.nodeType === 1 && n.matches(CHROME)); },
          onCloneEachNode: function (c) {
            if (c.nodeType !== 1 || !c.hasAttribute("data-vitrine-expand")) return;
            EXPAND.split(";").forEach(function (d) { var p = d.split(":"); c.style.setProperty(p[0], p[1].replace("!important", ""), "important"); });
            if (c.getAttribute("data-vitrine-expand") === "1") c.style.setProperty("flex", "none", "important");
            c.removeAttribute("data-vitrine-expand");
          }
        }).then(function (blob) {
          if (!blob) throw new Error("The browser could not encode the image");
          var url = URL.createObjectURL(blob), a = document.createElement("a");
          a.href = url;
          a.download = name + ".png";
          a.style.display = "none";
          root.appendChild(a);
          // A non-bubbling click: the page's own click handlers never see it.
          a.dispatchEvent(new MouseEvent("click", { view: window }));
          a.remove();
          setTimeout(function () { URL.revokeObjectURL(url); }, 60000);
          return { clipped: clipped };
        });
      });
    }).finally(function () {
      unmark(mark);
      if (sandbox) sandbox.remove();
    });
  }

  function onExport(d) {
    var id = typeof d.id === "string" && /^[\w-]{1,64}$/.test(d.id) ? d.id : null;
    if (!id) return;
    if (exporting) return post("export:error", { id: id, message: "An export is already running" });
    var name = String(d.name || "").replace(/[^\w.-]+/g, "-").replace(/^[-.]+|-+$/g, "").slice(0, 80) || "page";
    var title = typeof d.title === "string" ? d.title.slice(0, 200) : "";
    var run = d.format === "pdf" ? printPage : d.format === "png" ? pngPage : null;
    if (!run) return post("export:error", { id: id, message: "Unknown format" });
    exporting = true;
    later(function () { return run(d.format === "pdf" ? title : name); }).then(function (res) {
      post("export:done", Object.assign({ id: id }, res));
    }, function (e) {
      console.error("[vitrine] export failed:", e);
      post("export:error", { id: id, message: String((e && e.message) || e).slice(0, 300) });
    }).then(function () { exporting = false; });
  }

  // Visual editing, asked by the viewer on pages served with source marks (editors only).
  var editor = null, editLoading = false;
  function onEditStart(d) {
    if (!boot.edit || editor || editLoading) return;
    editLoading = true;
    var s = document.createElement("script");
    s.src = kitBase + "edit.js" + (kitSrc.match(/\?[^#]*/) || [""])[0];
    s.onload = s.onerror = function () {
      var start = window.__vitrineEdit;
      delete window.__vitrineEdit;
      s.remove();
      editLoading = false;
      if (typeof start !== "function") return post("edit:error");
      editor = start({ post: post, theme: vitrine.theme, accent: d.accent, base: contentBase, api: api });
    };
    (document.head || root).appendChild(s);
  }

  window.addEventListener("message", function (e) {
    var d = e.data;
    if (!d || d.vitrine !== 1) return;
    // A page framed by another artifact page (vitrine.embedURL) asks it for the theme.
    if (d.type === "embed:theme" && e.source && e.source.parent === window) {
      e.source.postMessage({ vitrine: 1, type: "theme", theme: vitrine.theme }, "*");
      return;
    }
    if (e.source !== window.parent) return;
    if (appOrigin !== "*" && e.origin !== appOrigin) {
      // Its opaque origin can't be checked: take the theme only.
      if (boot.framed && d.type === "theme") applyTheme(d.theme);
      return;
    }
    switch (d.type) {
      case "theme": applyTheme(d.theme); break;
      case "fullscreen": if (!d.on) fsClose(false); break;
      case "pick:start": startPick(); break;
      case "pick:stop": stopPick(); break;
      case "highlight": highlight(d.anchor); break;
      case "reload": location.reload(); break;
      case "host": onHost(d.host); break;
      case "reply": onReply(d); break;
      case "ui:state": onUiState(d.control, d.state); break;
      case "dictation": onDictation(d); break;
      case "tts": onTts(d); break;
      case "export": onExport(d); break;
      case "edit:start": onEditStart(d); break;
      case "edit:undo": if (editor) editor.undo(); break;
      case "edit:highlight": if (editor) editor.highlight(d); break;
    }
  });
  if (boot.framed && inFrame) window.parent.postMessage({ vitrine: 1, type: "embed:theme" }, "*");

  window.addEventListener("error", function (e) { post("error", { message: String(e.message || "Script error") }); });
  window.addEventListener("unhandledrejection", function (e) {
    post("error", { message: String((e.reason && e.reason.message) || e.reason || "Unhandled rejection") });
  });

  function ready() {
    autoClaim();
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
