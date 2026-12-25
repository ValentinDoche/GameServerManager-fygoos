// Game servers window: Servers, Add server, Server detail.
// PROTOTYPE, from design/mockups: Servers, Add server, Console, power, delete and
// the real ports are wired to the API. Files, Config, Players, Import, updates and
// the change of limits are still the mockup, and say so on screen.
// Layout of this file: MOCK (live data, and fake data of the parts not wired),
// api, helpers, components, pages, router. Nothing here sets an inline style, and all
// third-party text (server names, console lines, file names, eggs) goes through
// textContent. URLs are relative: the app is served under a prefix.
(function () {
  "use strict";

  // ---------- Data: games, vars, servers come from the API; the rest is fake ----------
  var MOCK = {
    games: [], vars: {}, servers: [],
    files: {
      "": [
        { name: "logs", dir: true, date: "Today 12:02" }, { name: "world", dir: true, date: "Today 12:07" },
        { name: "banned-players.json", size: "2 B", date: "Dec 20, 18:41" }, { name: "eula.txt", size: "181 B", date: "Dec 20, 18:40" },
        { name: "ops.json", size: "148 B", date: "Dec 21, 09:15" }, { name: "server.jar", size: "54.6 MB", date: "Dec 20, 18:40", binary: true },
        { name: "server.properties", size: "1.4 KB", date: "Dec 24, 21:03" }, { name: "whitelist.json", size: "212 B", date: "Dec 21, 09:15" }
      ],
      "logs": [{ name: "2026-12-24-1.log.gz", size: "18 KB", date: "Dec 24, 23:59", binary: true }, { name: "latest.log", size: "9.1 KB", date: "Today 12:09" }],
      "world": [{ name: "playerdata", dir: true, date: "Today 12:07" }, { name: "region", dir: true, date: "Today 12:07" }, { name: "level.dat", size: "2.1 KB", date: "Today 12:07", binary: true }],
      "world/region": [{ name: "r.0.0.mca", size: "8.4 MB", date: "Today 12:07", binary: true }, { name: "r.0.-1.mca", size: "6.9 MB", date: "Today 12:07", binary: true }],
      "world/playerdata": []
    },
    config: [
      { title: "Game", fields: [
        { id: "motd", label: "Message in the server list", type: "text", value: "A server on my NAS" },
        { id: "gamemode", label: "Game mode", type: "select", options: ["survival", "creative", "adventure"], value: "survival" },
        { id: "difficulty", label: "Difficulty", type: "select", options: ["peaceful", "easy", "normal", "hard"], value: "normal" },
        { id: "pvp", label: "Players can fight each other", type: "switch", value: "true" }] },
      { title: "Players", fields: [
        { id: "max-players", label: "Players, maximum", type: "number", min: 1, max: 100, value: "20" },
        { id: "white-list", label: "Whitelist only", type: "switch", value: "false" },
        { id: "online-mode", label: "Check Minecraft accounts", type: "switch", value: "true", help: "Off: anyone can join under any name." }] },
      { title: "World", fields: [
        { id: "view-distance", label: "View distance, in chunks", type: "number", min: 3, max: 32, value: "10" },
        { id: "spawn-protection", label: "Spawn protection, in blocks", type: "number", min: 0, max: 64, value: "16" }] }
    ],
    online: [{ name: "Alex", since: "2 h 41 min", op: true }, { name: "Sam_84", since: "2 h 40 min", op: false }, { name: "Robin", since: "12 min", op: false }],
    lists: { whitelist: ["Alex", "Sam_84", "Robin", "Charlie"], ops: ["Alex"], bans: ["griefer_01"] }
  };
  var STREAMS = {}; // console of the server on screen: { lines, source }
  var LOAD = {};    // last measures, for the graphs

  // ---------- api: relative URLs, the app is served under a prefix ----------
  function call(method, path, body) {
    var o = { method: method, headers: {} };
    if (method !== "GET") o.headers["X-Requested-With"] = "gameservermanager";
    if (body) { o.headers["Content-Type"] = "application/json"; o.body = JSON.stringify(body); }
    return fetch("api/" + path, o).then(function (r) {
      return r.text().then(function (t) {
        var v = null;
        try { v = t ? JSON.parse(t) : null; } catch (e) { /* not from the app */ }
        if (!r.ok) throw new Error(v && v.error ? v.error.message : "The app did not answer.");
        return v;
      });
    });
  }
  function later() { return Promise.reject(new Error("Not in this prototype.")); }
  function toGB(mb) { return Math.round((mb || 0) / 1024 * 100) / 100; }
  function duration(from) {
    var m = Math.max(0, Math.floor((Date.now() - new Date(from)) / 60000)), hours = Math.floor(m / 60), days = Math.floor(hours / 24);
    return days ? days + " d " + hours % 24 + " h" : hours ? hours + " h " + m % 60 + " min" : m + " min";
  }
  function toProto(list) { return list.map(function (p) { return p.toUpperCase(); }).join("+"); }
  function toGame(t) {
    return { id: t.id, name: t.name, about: t.description, arch: Object.keys(t.images).map(toArch), mem: toGB(t.memory_mb.default), memMin: toGB(t.memory_mb.min), cpu: t.cpu,
      disk: toGB(t.disk_mb.default), diskMin: toGB(t.disk_mb.min), licence: "", steam: "none", port: t.ports[0].default, proto: toProto(t.ports[0].protos), portEnv: t.ports[0].env };
  }
  function toArch(a) { return a === "amd64" ? "x86-64" : a; }
  function toServer(v) {
    var p = v.progress, on = v.state === "running", why = v.error ? v.error.message : "";
    if (v.state === "crashed") why = v.outOfMemory ? "The server used more memory than its limit." : v.exitCode == null ? "Its container is gone." : "Exit code " + v.exitCode + ". The console shows the last lines.";
    return { id: v.id, name: v.name, game: v.template, status: v.state, installed: v.installed, crash: why,
      step: p && p.step === "install" ? 1 : 0, progress: p && p.total ? Math.floor(p.done * 100 / p.total) : null,
      players: null, max: +(v.variables || {}).MAX_PLAYERS || 0, cpu: on && v.usage.cpu || 0, mem: on ? toGB(v.usage.memory_mb) : 0, disk: toGB(v.usage.disk_mb),
      cpuLimit: v.cpu, memLimit: toGB(v.memory_mb), diskLimit: toGB(v.disk_mb), uptime: on && v.started ? duration(v.started) : "", version: "", update: "",
      ports: v.ports.map(function (x) { return { use: x.name, port: x.port, inner: x.port, proto: toProto(x.protos), router: true }; }) };
  }
  // What needs a new render; the rest is patched in place by the poll.
  function shape(list) { return JSON.stringify(list.map(function (s) { return [s.id, s.status, s.step, s.progress, s.crash, Math.round(s.disk * 10), s.uptime]; })); }
  function setServers(list) {
    var was = shape(MOCK.servers);
    var known = MOCK.servers.splice(0);
    list.map(toServer).forEach(function (s) {
      var old = known.filter(function (k) { return k.id === s.id; })[0];
      if (old) s = Object.assign(old, s); // the page on screen holds the object
      MOCK.servers.push(s);
      var l = LOAD[s.id] = s.status === "running" ? LOAD[s.id] || { cpu: [], mem: [] } : { cpu: [], mem: [] };
      l.cpu.push(Math.min(100, s.cpu / s.cpuLimit * 100)); l.mem.push(Math.min(100, s.mem / s.memLimit * 100));
      if (l.cpu.length > 60) { l.cpu.shift(); l.mem.shift(); }
    });
    return was !== shape(MOCK.servers);
  }
  function toInfo(r) {
    var e = r.engine || {};
    return { arch: toArch(e.arch || ""), address: location.hostname, cores: e.cpus || 0, memTotal: toGB(e.memory_mb), diskFree: toGB(r.disk_free_mb), diskMode: r.diskMode,
      runtime: r.reachable ? { ok: true, name: "Docker " + e.version } : { ok: false, cause: r.error.message, action: "Then check again." } };
  }
  var api = {
    state: function () {
      return Promise.all([call("GET", "runtime"), call("GET", "templates"), call("GET", "servers")]).then(function (a) {
        MOCK.games = a[1].map(toGame);
        a[1].forEach(function (t) { MOCK.vars[t.id] = t.variables.map(function (v) { return { id: v.env, label: v.name, type: "text", value: v.default }; }); });
        setServers(a[2]);
        return { info: toInfo(a[0]), rights: a[0].canEdit ? ["view", "console", "files", "power", "admin", "read"] : a[0].canRead ? ["view", "read"] : ["view"], servers: MOCK.servers, games: MOCK.games };
      });
    },
    servers: function () { return call("GET", "servers").then(setServers); },
    power: function (id, action) { return call("POST", "servers/" + id + "/" + action).then(api.servers); },
    lines: function (s) { return STREAMS[s.id] ? STREAMS[s.id].lines : []; },
    watch: function (id) { // one console at a time
      Object.keys(STREAMS).forEach(function (k) { if (k !== id) { STREAMS[k].source.close(); delete STREAMS[k]; } });
      if (!id || STREAMS[id]) return;
      var st = STREAMS[id] = { lines: [], source: new EventSource("api/servers/" + id + "/console") }, timer = 0;
      function soon() { if (!timer) timer = setTimeout(function () { timer = 0; live.forEach(function (f) { f(); }); }, 50); }
      st.source.addEventListener("reset", function () { if (st.lines.length) { st.lines = []; render(); } });
      st.source.addEventListener("line", function (e) {
        var l = JSON.parse(e.data);
        st.lines.push(l.stream === "input" ? "> " + l.text : l.text);
        if (st.lines.length > 6000) { st.lines = st.lines.slice(-2000); render(); } else soon();
      });
      st.source.addEventListener("state", function () { api.servers().then(function (changed) { if (changed) render(); }, function () {}); });
      st.source.addEventListener("deleted", function () { st.source.close(); });
    },
    command: function (id, text) { return call("POST", "servers/" + id + "/command", { command: text }); },
    create: function (body) { return call("POST", "servers", body).then(function (v) { return api.servers().then(function () { return v; }); }); },
    remove: function (id) { return call("DELETE", "servers/" + id).then(api.servers); },
    // Not wired
    files: function (id, path) { return Promise.resolve(MOCK.files[path] || []); },
    file: function (id, path) { return Promise.resolve(/server\.properties$/.test(path) ? properties() : "# " + path + "\n"); },
    saveFile: later, readEgg: later
  };
  function oops(e) { say(e.message); }
  function mockup(what) { return notice("info", "Not in this prototype", what + " Nothing here is real and nothing is saved."); }
  function properties() {
    return "# Example\n" + MOCK.config.map(function (g) {
      return g.fields.map(function (f) { return f.id + "=" + f.value; }).join("\n");
    }).join("\n") + "\n";
  }

  // ---------- Helpers ----------
  var ICONS = {
    servers: "M4 4h16v6H4zM4 14h16v6H4zM8 7h.01M8 17h.01", add: "M12 5v14M5 12h14", back: "M15 5l-7 7 7 7",
    play: "M8 5l11 7-11 7z", stop: "M6 6h12v12H6z", restart: "M20 11a8 8 0 1 0-2.3 5.7M20 4v7h-7",
    folder: "M3 6h6l2 2h10v11H3z", file: "M6 3h8l4 4v14H6zM14 3v4h4", download: "M12 4v12M7 11l5 5 5-5M5 20h14",
    upload: "M12 16V4M7 9l5-5 5 5M5 20h14", copy: "M9 9h11v11H9zM5 15H4V4h11v1", edit: "M4 20h4L19 9l-4-4L4 16z",
    warn: "M12 3l10 18H2zM12 10v5M12 18h.01", demo: "M4 7h10M18 7h2M4 17h2M10 17h10M14 5v4M6 15v4",
    // Neutral pictures, not the logos of the games.
    minecraft: "M12 3l8 4.5v9L12 21l-8-4.5v-9zM4 7.5l8 4.5 8-4.5M12 12v9", terraria: "M12 21v-7M12 14c-5 0-7-3-6-6 .6-2 3-5 6-5s5.400 3 6 5c1 3-1 6-6 6M12 16l3-2",
    valheim: "M5 21L16 6M13 3c4 0 7 3 7 7-3 1-6 0-8-3z", factorio: "M12 8.500a3.500 3.500 0 1 0 0 7 3.500 3.500 0 0 0 0-7M12 3v3M12 18v3M3 12h3M18 12h3M5.600 5.600l2.100 2.100M16.300 16.300l2.100 2.100M5.600 18.400l2.100-2.100M16.300 7.700l2.100-2.100",
    luanti: "M4 13h7v7H4zM13 13h7v7h-7zM8.500 4h7v7h-7z", custom: "M4 8l8-4 8 4v8l-8 4-8-4zM9 12h6"
  };
  function add(node, kid) {
    if (kid == null || kid === false) return;
    if (Array.isArray(kid)) kid.forEach(function (k) { add(node, k); });
    else node.appendChild(kid.nodeType ? kid : document.createTextNode(String(kid)));
  }
  // h("p.muted#id", { attribute: value, onclick: fn }, children...)
  function h(sel, attrs) {
    var m = /^([a-z0-9]+)/.exec(sel), node = document.createElement(m[1]), id = /#([\w-]+)/.exec(sel);
    var cls = (sel.replace(/#[\w-]+/, "").match(/\.[\w-]+/g) || []).map(function (c) { return c.slice(1); });
    if (cls.length) node.className = cls.join(" ");
    if (id) node.id = id[1];
    Object.keys(attrs || {}).forEach(function (k) {
      var v = attrs[k];
      if (v == null || v === false) return;
      if (/^on/.test(k)) node.addEventListener(k.slice(2), v);
      else if (k === "value" && sel.indexOf("progress") !== 0) node.value = v;
      else node.setAttribute(k, v === true ? "" : v);
    });
    for (var i = 2; i < arguments.length; i++) add(node, arguments[i]);
    return node;
  }
  function svg(tag, attrs, kid) {
    var node = document.createElementNS("http://www.w3.org/2000/svg", tag);
    Object.keys(attrs).forEach(function (k) { node.setAttribute(k, attrs[k]); });
    if (kid) node.appendChild(kid);
    return node;
  }
  function icon(name) { return svg("svg", { viewBox: "0 0 24 24", "class": "i", "aria-hidden": "true" }, svg("path", { d: ICONS[name] || ICONS.custom })); }
  // Characters that hide or reorder text (Trojan Source) are written out.
  function visible(text) {
    return String(text).replace(/[\u0000-\u0008\u000b-\u001f\u007f-\u009f\u200b-\u200f\u202a-\u202e\u2060-\u2069\ufeff]/g, function (c) {
      return "[U+" + ("000" + c.charCodeAt(0).toString(16).toUpperCase()).slice(-4) + "]";
    });
  }
  // Colours only (SGR). Every other escape sequence is removed.
  function ansi(text) {
    var out = [], cls = "";
    text = text.replace(/\u001b\][^\u0007\u001b]*(\u0007|\u001b\\)/g, "").replace(/\u001b\[[0-9;?]*[A-Za-ln-z]/g, "");
    text.split(/\u001b\[([0-9;]*)m/).forEach(function (part, i) {
      if (i % 2) part.split(";").forEach(function (c) {
        c = +c;
        if (!c || c === 39) cls = ""; else if (c >= 30 && c <= 37) cls = "a" + (c - 30); else if (c >= 90 && c <= 97) cls = "a" + (c - 90);
      });
      else if (part) out.push(cls ? h("span." + cls, null, visible(part)) : visible(part));
    });
    return out;
  }
  function gb(v) { return v < 1 && v > 0 ? Math.round(v * 1024) + " MB" : +v.toFixed(1) + " GB"; }
  function game(id) { return MOCK.games.filter(function (g) { return g.id === id; })[0] || { id: "custom", name: "Custom server", mem: 2, memMin: 0.5, cpu: 1, disk: 10, diskMin: 1 }; }
  function server(id) { return MOCK.servers.filter(function (s) { return s.id === id; })[0]; }
  function can(right) { return data.rights.indexOf(right) >= 0; }
  function owner(port, proto, except) {
    return MOCK.servers.filter(function (s) {
      return s.id !== except && s.ports.some(function (p) { return p.port === +port && p.proto === proto; });
    })[0];
  }
  function freePort(port, proto) { port = +port; while (owner(port, proto)) port++; return port; }
  function say(text) { // said and shown
    status.textContent = text; toast.textContent = text; toast.hidden = false;
    clearTimeout(say.t); say.t = setTimeout(function () { toast.hidden = true; }, 4000);
  }
  function copy(text) {
    function old() { // no clipboard API in an http page
      var t = h("textarea.sr", { value: text }); document.body.appendChild(t); t.select(); document.execCommand("copy"); t.remove();
    }
    var from = document.activeElement;
    (navigator.clipboard ? navigator.clipboard.writeText(text).catch(old) : Promise.resolve(old())).then(function () { if (from) from.focus(); say("Copied: " + text); });
  }
  function go(hash) { location.hash = hash; }

  // ---------- State ----------
  var app = document.getElementById("app"), toast = document.getElementById("toast"), status = document.getElementById("status");
  var data = null, loadError = "", route = [], live = [];
  var drafts = {}; // what is typed and not saved: survives a new render
  var ui = { path: "", file: null, list: "whitelist", cfg: "form", history: [], cmd: "", egg: null, importError: "" };
  function draft(key) { return drafts[key] || (drafts[key] = {}); }

  // ---------- Components ----------
  function btn(id, label, ic, fn, cls, attrs) { // a missing right gives null: no hole, the rows are flex
    return h("button.btn" + (cls || "") + "#" + id, Object.assign({ type: "button", onclick: function (e) { if (this.getAttribute("aria-disabled") !== "true") fn(e); } }, attrs), ic && icon(ic), h("span", null, label));
  }
  function iconBtn(id, label, ic, fn, cls, attrs) {
    return btn(id, label, ic, fn, ".icon" + (cls || ""), Object.assign({ title: label }, attrs));
  }
  var STATUS = { running: "Running", stopped: "Stopped", starting: "Starting", stopping: "Stopping", installing: "Installing", crashed: "Crashed", error: "Failed", disk_full: "Storage full", delete_failed: "Not deleted", unknown: "Unknown" };
  function stateOf(s) { return data.info.runtime.ok ? s.status : "unknown"; }
  function stateChip(s) {
    var st = stateOf(s);
    return h("span.chip.state", { "data-status": ["error", "disk_full", "delete_failed"].indexOf(st) >= 0 ? "crashed" : st }, h("i"), STATUS[st] + (st === "installing" && s.progress != null ? " " + s.progress + "%" : ""));
  }
  function tile(id) { return h("span.tile", { "data-game": game(id).id, "aria-hidden": "true" }, icon(id)); }
  function notice(tone, title, text, actions) {
    return h("div.notice", { "data-tone": tone, role: tone === "bad" ? "alert" : null }, icon("warn"), h("div.grow", null, h("b", null, title), text && h("p", null, text)), actions);
  }
  function runtimeNotice() {
    var r = data.info.runtime;
    return !r.ok && notice("bad", "Server runtime unavailable", r.cause + " " + r.action + " Your servers and their files are safe.",
      btn("runtime-check", "Check again", "restart", load));
  }
  function card(title, extra) {
    var c = h("section.card", null, title && h("div.cardhead", null, h("h2", null, title), extra));
    for (var i = 2; i < arguments.length; i++) add(c, arguments[i]);
    return c;
  }
  function seg(id, label, items, current, fn) {
    return h("div.seg", { role: "group", "aria-label": label }, items.map(function (it) {
      return h("button#" + id + "-" + it[0], { type: "button", "aria-pressed": String(it[0] === current), onclick: function () { fn(it[0]); } }, it[1]);
    }));
  }
  function sparkPath(values) {
    if (values.length < 2) values = [values[0] || 0, values[0] || 0];
    return values.map(function (v, i) { return (i ? "L" : "M") + i * 100 / (values.length - 1) + " " + (40 - v * 0.38); }).join("");
  }
  function spark(values) { // the viewBox is stretched by CSS: right at every size, without a redraw
    return svg("svg", { viewBox: "0 0 100 40", preserveAspectRatio: "none", "class": "spark", "aria-hidden": "true" }, svg("path", { d: sparkPath(values) }));
  }
  function dialog(o) {
    var from = document.activeElement && document.activeElement.id, check, typed;
    var error = h("p.error", { role: "alert" });
    var d = h("dialog.dialog", { "aria-labelledby": "dlg-title" },
      h("form", { method: "dialog", onsubmit: function (e) {
        e.preventDefault();
        if (check && !check.checked) { error.textContent = o.checkError; check.focus(); return; }
        if (typed && typed.value.trim() !== o.typed.trim()) { error.textContent = "The name does not match."; typed.focus(); return; }
        d.close(); if (o.ok) o.ok();
      } },
        h("h2#dlg-title", null, o.title),
        h("div.dlgbody", null, o.body,
          o.typed && h("label.field", null, h("span", null, "Type the name of the server to confirm"), h("span.quote", null, o.typed), typed = h("input.input#dlg-typed", { type: "text", autocomplete: "off", spellcheck: "false" })),
          o.check && h("label.check", null, check = h("input#dlg-check", { type: "checkbox" }), h("span", null, o.check)),
          (o.check || o.typed) && error),
        h("div.dlgbar", null, o.ok && h("button.btn#dlg-cancel", { type: "button", onclick: function () { d.close(); } }, "Cancel"),
          h("button.btn#dlg-ok" + (o.danger ? ".danger" : ".primary"), { type: "submit" }, o.label || "Close"))));
    d.addEventListener("close", function () { d.remove(); var f = from && document.getElementById(from); if (f) f.focus(); });
    document.body.appendChild(d); d.showModal();
    // Never the destructive button first.
    (typed || check || d.querySelector("#dlg-cancel") || d.querySelector("#dlg-ok")).focus();
    return d;
  }
  // One field of a form. d is the draft that keeps the typed value.
  function field(d, f, prefix, changed) {
    var id = prefix + "-" + f.id, value = f.id in d ? d[f.id] : f.value, input;
    function set(v) { d[f.id] = v; if (changed) changed(f, v); }
    var help = f.help && h("span.help#" + id + "-help", null, f.help), described = f.help ? id + "-help" : null;
    if (f.type === "switch") {
      input = h("button.switch#" + id, { type: "button", role: "switch", "aria-checked": String(value === "true"), "aria-labelledby": id + "-label", "aria-describedby": described, onclick: function () {
        var on = this.getAttribute("aria-checked") !== "true"; this.setAttribute("aria-checked", String(on)); set(String(on));
      } });
      return h("div.field.inline", null, h("span.fieldtext", null, h("span#" + id + "-label", null, f.label), help), input);
    }
    if (f.type === "select") {
      input = h("select.input.select#" + id, { onchange: function () { set(this.value); } }, f.options.map(function (o) { return h("option", { value: o }, o); }));
      input.value = value;
    } else input = h("input.input#" + id, { type: f.type, min: f.min, max: f.max, value: value, maxlength: f.maxlength, placeholder: f.placeholder, "aria-describedby": described, autocomplete: "off", oninput: function () { set(this.value); } });
    return h("label.field", { "for": id }, h("span", null, f.label), input, help);
  }
  // CPU, memory, storage. d keeps cores and GB. now: the limits to start from. used: GB on the disk today.
  function resources(d, g, now, prefix, used) {
    var i = data.info, checks = [];
    function one(key, label, input, extra, test) {
      var id = prefix + "-" + key, note = h("span.help#" + id + "-help", { "aria-live": "polite" });
      function show() {
        var t = test(d[key]);
        input.setAttribute("aria-invalid", String(t[0] === "error"));
        note.className = t[0] === "error" ? "error" : t[0] === "warn" ? "help warn" : "help"; note.textContent = t[1];
        return t[0] !== "error";
      }
      input.setAttribute("aria-describedby", id + "-help"); show();
      checks.push([input, show]);
      return h("div.field" + (key === "disk" ? ".full" : ""), null, h("label", { "for": id }, label), h("div.join", null, input, extra), note);
    }
    function number(key, attrs, read) {
      return h("input.input.num#" + prefix + "-" + key, Object.assign({ type: "number", inputmode: "decimal", oninput: function () { d[key] = read(this.value === "" ? NaN : +this.value); run(); } }, attrs));
    }
    function run() { return checks.map(function (c) { return c[1]() ? null : c[0]; }).filter(Boolean)[0]; } // the first wrong field
    ["cpu", "mem", "disk"].forEach(function (k) { if (!(k in d)) d[k] = now[k]; });
    d.unit = d.unit || (d.mem < 1 ? "MB" : "GB");
    function per() { return d.unit === "MB" ? 1024 : 1; }
    var cpu = number("cpu", { min: 0.5, max: i.cores, step: 0.5, value: d.cpu }, Number);
    var mem = number("mem", { min: 0, step: "any", value: +(d.mem * per()).toFixed(2) }, function (v) { return v / per(); });
    var unit = h("select.input.select.unitsel#" + prefix + "-unit", { "aria-label": "Unit of the memory", onchange: function () { d.unit = this.value; if (d.mem) mem.value = +(d.mem * per()).toFixed(2); } }, ["GB", "MB"].map(function (u) { return h("option", { value: u }, u); }));
    unit.value = d.unit;
    var disk = number("disk", { min: 1, step: 1, value: d.disk }, Number), room = i.diskFree + (used || 0), low = Math.max(g.diskMin, Math.ceil(used || 0));
    var node = h("div.fields.res", null,
      one("cpu", "CPU, cores", cpu, null, function (v) {
        if (!(v >= 0.5 && v <= i.cores) || v * 2 % 1) return ["error", "Choose 0.5 to " + i.cores + " cores, in steps of 0.5."];
        return ["", "This NAS has " + i.cores + " cores."];
      }),
      one("mem", "Memory", mem, unit, function (v) {
        if (!(v >= g.memMin)) return ["error", g.name + " needs at least " + gb(g.memMin) + "."];
        if (v > i.memTotal) return ["error", "This NAS has " + gb(i.memTotal) + "."];
        if (v > i.memTotal) return ["error", "This NAS has " + gb(i.memTotal) + "."];
        return ["", "This NAS has " + gb(i.memTotal) + "."];
      }),
      one("disk", "Storage, GB", disk, null, function (v) {
        if (used && !(v >= low)) return ["error", "The server already uses " + gb(used) + ". Choose at least " + low + " GB."];
        if (!(v >= low)) return ["error", g.name + " needs at least " + low + " GB."];
        if (v > room) return ["error", "The volume has " + gb(room) + " available."];
        return ["", gb(i.diskFree) + " free on the volume. " + DISK[i.diskMode]];
      }));
    return { node: node, check: function () { var bad = run(); if (bad) bad.focus(); return !bad; } };
  }
  var DISK = { strict: "The server cannot write more than this size.", watched: "The server is stopped when it reaches this size." };
  // Use against the limit, in the list and in the header of a server.
  function use(value, limit, unit, label) { return [h("span", null, value + " ", h("small", null, "of " + limit + unit)), h("progress", { value: parseFloat(value), max: limit, "aria-label": label, "data-tone": parseFloat(value) >= limit * 0.9 ? "warn" : null })]; }
  function cores(s) { return s.cpu.toFixed(1); }
  function usage(s) {
    var on = s.status === "running", cpu = h("dd"), mem = h("dd"), box;
    function show() { cpu.replaceChildren.apply(cpu, use(on ? cores(s) : "0", s.cpuLimit, " cores", "CPU used")); }
    function showMem() { mem.replaceChildren.apply(mem, use(on ? +s.mem.toFixed(2) : "0", s.memLimit, " GB", "Memory used")); }
    show(); showMem(); if (on) live.push(show, showMem);
    box = h("dl.usage", { "aria-label": "Use of the limits" }, h("div", null, h("dt", null, "CPU"), cpu),
      h("div", null, h("dt", null, "Memory"), mem),
      h("div", null, h("dt", null, "Disk"), h("dd", null, use(s.disk, s.diskLimit, " GB", "Disk used"))));
    return box;
  }

  // ---------- Power ----------
  function power(s, action) {
    function run() { api.power(s.id, action).then(function () { render(); }, function (e) { oops(e); api.servers().then(function () { render(); }, function () {}); }); say({ start: "Starting ", stop: "Stopping ", restart: "Restarting ", kill: "Forced to stop: " }[action] + s.name); }
    if (action === "kill") return dialog({ title: "Force this server to stop?", body: h("p", null, "The game does not get the time to save. What happened since the last save is lost."), label: "Force stop", danger: true, ok: run });
    if (action !== "start") return dialog({
      title: (action === "stop" ? "Stop " : "Restart ") + s.name + "?", body: h("p", null, "Connected players are disconnected. The game saves first."),
      label: action === "stop" ? "Stop server" : "Restart server", danger: true, ok: run });
    run();
  }
  function powerButtons(s, make, where) {
    if (!can("power")) return null;
    var st = s.status, off = { "aria-disabled": data.info.runtime.ok ? null : "true" }, p = where + "-" + s.id;
    function of(label) { return where === "row" ? label + " " + s.name : label; }
    if (st === "running") return [make(p + "-restart", of("Restart"), "restart", function () { power(s, "restart"); }, "", off), make(p + "-power", of("Stop"), "stop", function () { power(s, "stop"); }, "", off)];
    if (s.installed && ["stopped", "crashed", "error", "disk_full"].indexOf(st) >= 0) return make(p + "-power", of("Start"), "play", function () { power(s, "start"); }, ".primary", off);
    return null;
  }

  // ---------- Pages ----------
  function top(title, actions, back, before) {
    return h("header.top", null, back && h("a.btn.icon#back", { href: back[0], title: back[1] }, icon("back"), h("span", null, back[1])), before, h("h1#title", { tabindex: "-1", title: title }, title), actions);
  }
  function pageServers() {
    var list = data.servers, up = list.filter(function (s) { return s.status === "running"; });
    function sum(k) { return up.reduce(function (t, s) { return t + s[k]; }, 0); }
    var head = top("Servers", can("admin") && h("a.btn.primary#add-top", { href: "#/add" }, icon("add"), h("span", null, "Add server")));
    if (!list.length) return [head, h("div.content", null, runtimeNotice(), h("div.empty", null, h("span.tile.big", { "aria-hidden": "true" }, icon("servers")), h("h2", null, "No server yet"),
      h("p", null, can("admin") ? "Choose a game, give the server a name, and it runs on this NAS. Friends join with its address." : "An administrator of this NAS can add one."),
      can("admin") && h("a.btn.primary#add-first", { href: "#/add" }, icon("add"), h("span", null, "Add your first server"))))];
    function fact(k, v, value, max) { return h("div.fact", null, h("dt", null, k), h("dd", null, v), max && h("progress", { value: value, max: max, "aria-label": k })); }
    var i = data.info;
    var rows = list.map(function (s) {
      var on = s.status === "running", cpu = h("div");
      function load() { cpu.replaceChildren.apply(cpu, use(cores(s), s.cpuLimit, "", "CPU used")); }
      if (on) { load(); live.push(load); }
      return h("tr", { role: "row" },
        h("td.c-name", { role: "cell" }, tile(s.game), h("div", null, h("a#open-" + s.id, { href: "#/server/" + s.id + "/console", title: s.name }, s.name), h("small", null, game(s.game).name))),
        h("td.c-state", { role: "cell" }, stateChip(s)),
        h("td.c-players" + (on ? "" : ".none"), { role: "cell" }, !s.max ? "Not known" : on ? ["max " + s.max, h("span.unit", null, " players")] : "max " + s.max),
        h("td.c-ports", { role: "cell" }, h("span.unit", null, "Port "), s.ports.map(function (p) { return h("span.port", null, p.port, h("small", null, " " + p.proto)); })),
        h("td.c-load.c-cpu" + (on ? "" : ".none"), { role: "cell" }, on && h("span.unit", null, "CPU "), on && cpu),
        h("td.c-load.c-mem" + (on ? "" : ".none"), { role: "cell" }, on && h("span.unit", null, "Memory "), on && h("div", null, use(+s.mem.toFixed(2), s.memLimit, " GB", "Memory used"))),
        h("td.c-load.c-disk", { role: "cell" }, h("span.unit", null, "Disk "), h("div", null, use(s.disk, s.diskLimit, " GB", "Disk used"))),
        h("td.c-act", { role: "cell" }, h("div.acts", null, powerButtons(s, iconBtn, "row"))));
    });
    var ports = [];
    list.forEach(function (s) { s.ports.forEach(function (p) { ports.push([p, s]); }); });
    return [head, h("div.content", null, runtimeNotice(),
      h("dl.card.strip", null, fact("Running", up.length + " of " + list.length), fact("CPU used", sum("cpu").toFixed(1) + " of " + i.cores + " cores", sum("cpu"), i.cores), fact("Memory used", gb(sum("mem")) + " of " + gb(i.memTotal), sum("mem"), i.memTotal)),
      h("div.overview", null,
        h("section.card.frame", { "data-scroll": "servers", tabindex: "0", "aria-label": "List of servers" }, h("table.tbl.t-servers", { role: "table" },
          h("thead", { role: "rowgroup" }, h("tr", { role: "row" }, ["Server", "State", "Players", "Ports", "CPU cores", "Memory", "Disk", "Actions"].map(function (t, n) { return h("th" + (n === 7 ? ".c-act" : ""), { role: "columnheader" }, t); }))),
          h("tbody", { role: "rowgroup" }, rows))),
        h("aside.wide", { "aria-label": "This NAS" },
          card("This NAS", null, h("dl.pairs", null, pair("Address", i.address), pair("Processor", i.arch + ", " + i.cores + " cores"), pair("Memory", gb(i.memTotal)), pair("Storage free", gb(i.diskFree)), pair("Runtime", i.runtime.ok ? i.runtime.name : "Unavailable"))),
          h("section.card.frame", null, h("div.cardhead", null, h("h2", null, "Ports in use")), h("ul.plain", null, ports.map(function (x) { return h("li", null, h("b.num", null, x[0].port + " " + x[0].proto), h("span.cut", { title: x[1].name }, x[1].name)); }))))))];
  }
  function pair(k, v) { return h("div", null, h("dt", null, k), h("dd", null, v)); }

  var STEAM = { none: "No Steam account", anonymous: "No Steam account", required: "Steam account required" };
  function pageAdd() {
    var arch = data.info.arch;
    return [top("Add server", null, ["#/servers", "Back to servers"]), h("div.content", null, runtimeNotice(), h("ul.catalog", null, MOCK.games.map(function (g) {
      var ok = g.arch.indexOf(arch) >= 0;
      return h("li.card.game", { "data-off": ok ? null : "true" }, h("div.gamehead", null, tile(g.id), h("h2", null, g.name)), h("p", null, g.about),
        h("div.chips", null, h("span.chip", null, gb(g.mem) + " memory advised"), g.arch.length === 1 && h("span.chip", { "data-tone": ok ? null : "warn" }, "x86-64 only"), g.licence && h("span.chip", null, "Licence to accept"), g.steam !== "none" && h("span.chip", null, STEAM[g.steam])),
        ok ? h("a.btn#set-" + g.id, { href: "#/add/" + g.id, "aria-label": "Set up " + g.name }, "Set up") : h("p.reason", null, "Needs an x86-64 processor. This NAS has an ARM64 processor, so this game cannot run here."));
    }), h("li.card.game", null, h("div.gamehead", null, tile("custom"), h("h2", null, "Another game")), h("p", null, "Import a Pterodactyl egg, or describe your own server. You review everything before it runs."),
      h("div.chips", null, h("span.chip", null, "Advanced")), h("a.btn#set-import", { href: "#/add/import", "aria-label": "Import another game" }, "Import"))))];
  }
  function pageForm(g) {
    var d = draft("add-" + g.id), wanted = freePort(g.port, g.proto), user = owner(g.port, g.proto);
    if (!("port" in d)) d.port = wanted;
    var res = resources(d, g, g, "f"), msg = h("div#port-msg", { "aria-live": "polite" }), nameError = h("span.error#name-error");
    var name = h("input.input#f-name", { type: "text", maxlength: 40, value: d.name || "", placeholder: g.name + " server", "aria-describedby": "name-error", autocomplete: "off", oninput: function () { d.name = this.value; nameError.textContent = ""; } });
    var port = h("input.input#f-port", { type: "number", min: 1024, max: 65535, value: d.port, "aria-describedby": "port-msg", oninput: function () { d.port = +this.value; check(); } });
    function check() {
      var by = owner(d.port, g.proto), bad = !(d.port >= 1024 && d.port <= 65535);
      port.setAttribute("aria-invalid", String(!!by || bad));
      msg.replaceChildren();
      if (bad) add(msg, h("span.error", null, "Choose a port between 1024 and 65535."));
      else if (by) add(msg, [h("span.error", null, d.port + " " + g.proto + " is already used by " + by.name + "."), btn("port-fix", "Use " + freePort(d.port, g.proto), null, function () { d.port = freePort(d.port, g.proto); port.value = d.port; check(); port.focus(); }, ".sm")]);
      else add(msg, h("span.help", null, user && d.port !== g.port ? g.port + " is used by " + user.name + ", so " + d.port + " is proposed." : "Checked again when you install."));
      return !by && !bad;
    }
    check();
    function create() {
      var ports = {}, vars = {};
      ports[g.portEnv] = d.port;
      MOCK.vars[g.id].forEach(function (f) { vars[f.id] = f.id in d ? d[f.id] : f.value; });
      api.create({ name: d.name.trim(), template: g.id, cpu: d.cpu, memory_mb: Math.round(d.mem * 1024), disk_mb: Math.round(d.disk * 1024), ports: ports, variables: vars })
        .then(function (s) { delete drafts["add-" + g.id]; go("#/server/" + s.id + "/console"); }, oops);
    }
    return [top("New " + g.name + " server", null, ["#/add", "Back to the games"], tile(g.id)), h("div.content", null, runtimeNotice(),
      h("form.two.fill", { novalidate: true, onsubmit: function (e) {
        e.preventDefault();
        if (!name.value.trim()) { nameError.textContent = "Give the server a name."; name.focus(); return; }
        if (!res.check()) return;
        if (!check()) { port.focus(); return; }
        if (!data.info.runtime.ok) { say("The server runtime is unavailable."); return; }
        if (g.licence) eula(create); else create();
      } },
        h("section.card.frame", { "data-scroll": "form" }, h("div.cardhead", null, h("h2", null, "Server")), h("div.fields", null,
          h("label.field.full", { "for": "f-name" }, h("span", null, "Server name"), name, nameError),
          MOCK.vars[g.id].map(function (f) { return field(d, f, "f"); }))),
        h("section.card.frame", { "data-scroll": "form2" }, h("div.cardhead", null, h("h2", null, "Resources")), res.node, h("div.fields.one", null,
          h("label.field", { "for": "f-port" }, h("span", null, "Port, " + g.proto), port), msg),
          h("div.bar", null, g.licence && h("p.help", null, "Next: the Minecraft licence, for you to read and accept."), h("button.btn.primary#f-install", { type: "submit" }, g.licence ? "Continue" : "Install server")))))];
  }
  function eula(ok) {
    dialog({ title: "Minecraft End User Licence Agreement",
      body: [h("p", null, "Mojang requires you to accept its licence before a Minecraft server can run. This app cannot accept it for you."), h("p", null, h("a", { href: "https://aka.ms/MinecraftEULA", target: "_blank", rel: "noopener noreferrer" }, "Read the licence (aka.ms/MinecraftEULA, opens a new window)"))],
      check: "I have read the Minecraft End User Licence Agreement and I accept it.", checkError: "Tick the box to accept the licence, or cancel.", label: "Accept and install", ok: ok });
  }
  function pageImport() {
    var d = draft("import"), file = h("input.sr#egg-file", { type: "file", accept: ".json,application/json", tabindex: "-1", onchange: read });
    function read() { ui.importError = ""; api.readEgg().then(function (egg) { ui.egg = egg; go("#/add/import/review"); }, function (e) { ui.importError = e.message; render(); }); }
    return [top("Import", null, ["#/add", "Back to the games"], tile("custom")), h("div.content", null, mockup("The import of eggs and custom servers comes later."), ui.importError && notice("bad", "Import failed", ui.importError + " Nothing was installed."),
      h("div.two", null,
        card("Pterodactyl egg", null, h("p", null, "An egg is a JSON file that describes how to install and start a game server. Reading it runs nothing: you review it first."),
          h("div.fields.one", null, h("div.field", null, h("span", null, "From a file"), btn("egg-pick", "Choose a file", "upload", function () { file.click(); }), file),
            h("form.field", { onsubmit: function (e) { e.preventDefault(); if (d.url) read(); else say("Paste an address first."); } }, h("label", { "for": "i-url" }, "Or from an address"), h("div.join", null, h("input.input#i-url", { type: "url", value: d.url || "", placeholder: "https://", oninput: function () { d.url = this.value; } }), h("button.btn#egg-read", { type: "submit" }, "Read"))))),
        card("Custom server", null, h("p", null, "For a server that is already packaged as a container image."), h("div.fields.one", null,
          field(d, { id: "image", label: "Image", type: "text", value: "", placeholder: "docker.io/author/image:tag" }, "i"), field(d, { id: "start", label: "Start command", type: "text", value: "", help: "Optional. Empty: the command of the image." }, "i"), field(d, { id: "ports", label: "Ports", type: "text", value: "", placeholder: "27015/udp, 27015/tcp" }, "i")),
          h("div.bar", null, btn("custom-review", "Review", null, function () {
            if (!d.image) { say("Give the image of the server first."); document.getElementById("i-image").focus(); return; }
            ui.egg = { name: "Custom server", author: "", image: d.image, start: d.start || "(command of the image)", ports: (d.ports || "None").split(","), vars: [], script: "" }; go("#/add/import/review");
          })))))];
  }
  function pageReview() {
    var e = ui.egg, d = draft("review"), res = resources(d, game("custom"), game("custom"), "r"), check = h("input#r-check", { type: "checkbox" }), error = h("span.error", { role: "alert" });
    return [top("Review before installing", null, ["#/add/import", "Back to import"]), h("div.content", null, mockup("The import of eggs and custom servers comes later."),
      notice("warn", "This runs code from an unknown author", "Nobody has checked it. The script and the server run on your NAS with access to the internet and to the folder of this server. Install only what you understand or trust."),
      h("div.two.fill.review", null,
        h("section.card.frame", { "data-scroll": "review", tabindex: "0", "aria-label": "What will be installed" }, h("dl.stack", null,
          pair("Name", visible(e.name)), pair("Author, as written in the file", visible(e.author || "Not given")), pair("Image", h("code", null, visible(e.image))), pair("Start command", h("code", null, visible(e.start))),
          pair("Ports", e.ports.map(function (p) { return h("div", null, visible(p)); })), pair("Variables", e.vars.length ? e.vars.map(function (v) { return h("code", null, visible(v[0] + "=" + v[1])); }) : "None")), h("div.cardhead", null, h("h2", null, "Resources")), res.node),
        h("section.card.scriptcard", null, h("div.cardhead", null, h("h2", null, "Installation script"), h("span.help", null, e.script ? e.script.split("\n").length - 1 + " lines, complete" : "")),
          e.script ? h("pre.code", { tabindex: "0", "aria-label": "Installation script", "data-scroll": "script" }, visible(e.script)) : h("p", null, "No installation script. The image is used as it is."))),
      h("div.card.consent", null, h("label.check", null, check, h("span", null, "I have read this and I trust its author.")), error, btn("r-install", "Install server", null, function () {
        if (!check.checked) { error.textContent = "Tick the box first, or go back."; check.focus(); return; }
        if (!res.check()) return;
        say("Not in this prototype.");
      }, ".primary")))];
  }

  // Server detail
  var TABS = [["console", "Console", "view"], ["files", "Files", "files"], ["config", "Config", "files"], ["ports", "Ports", "view"], ["players", "Players", "view"], ["settings", "Settings", "admin"]];
  function pageServer(s, tab) {
    var tabs = TABS.filter(function (t) { return can(t[2]); });
    if (!tabs.some(function (t) { return t[0] === tab; })) tab = tabs[0][0];
    var bar = h("div.tabs", { role: "tablist", "aria-label": "Sections of the server", onkeydown: function (e) {
      var all = Array.prototype.slice.call(this.children), n = all.indexOf(document.activeElement), to = { ArrowRight: n + 1, ArrowLeft: n - 1, Home: 0, End: all.length - 1 }[e.key];
      if (to == null) return;
      e.preventDefault(); to = all[(to + all.length) % all.length]; to.focus(); to.click();
    } }, tabs.map(function (t) {
      return h("button#tab-" + t[0], { type: "button", role: "tab", "aria-selected": String(t[0] === tab), "aria-controls": "panel", tabindex: t[0] === tab ? "0" : "-1", onclick: function () { go("#/server/" + s.id + "/" + t[0]); } }, t[1]);
    }));
    var panel = h("div.content#panel", { role: "tabpanel", "aria-labelledby": "tab-" + tab }, runtimeNotice(), { console: tabConsole, files: tabFiles, config: tabConfig, ports: tabPorts, players: tabPlayers, settings: tabSettings }[tab](s));
    return [top(s.name, [stateChip(s), h("div.acts", null, powerButtons(s, btn, "top"))], ["#/servers", "Back to servers"], tile(s.game)), h("div.tabrow", null, bar, usage(s)), panel];
  }

  function tabConsole(s) {
    var st = stateOf(s), log = h("div.log#log", { role: "log", "aria-live": "polite", "aria-relevant": "additions", "aria-label": "Console output", tabindex: "0", "data-scroll": "log-" + s.id }), shown = 0, follow = true;
    var jump = btn("jump", "Latest", null, function () { log.scrollTop = log.scrollHeight; log.focus(); }, ".sm.jump", { hidden: true });
    log.addEventListener("scroll", function () { follow = log.scrollHeight - log.scrollTop - log.clientHeight < 30; jump.hidden = follow; });
    function more() {
      var all = api.lines(s), none = log.parentNode && log.parentNode.querySelector(".nolines");
      if (none && all.length) none.remove();
      for (; shown < all.length; shown++) log.appendChild(h("div.ln", null, ansi(all[shown])));
      while (log.childElementCount > 1000) log.firstElementChild.remove();
      if (follow) log.scrollTop = log.scrollHeight;
    }
    if (can("read")) api.watch(s.id);
    more(); live.push(more); after.push(function () { log.scrollTop = log.scrollHeight; });
    var past = ui.history.length;
    var input = h("input.input.mono#cmd", { type: "text", "aria-label": "Command", placeholder: st === "running" ? "Type a command" : "Start the server to send commands", disabled: st !== "running", value: ui.cmd, oninput: function () { ui.cmd = this.value; }, autocomplete: "off", autocapitalize: "off", spellcheck: "false", enterkeyhint: "send", onkeydown: function (e) {
      if (e.key !== "ArrowUp" && e.key !== "ArrowDown") return;
      e.preventDefault(); past = Math.max(0, Math.min(ui.history.length, past + (e.key === "ArrowUp" ? -1 : 1))); this.value = ui.cmd = ui.history[past] || "";
    } });
    var top = null, STEPS = ["Download the image", "Run the installation"];
    if (st === "installing") top = h("section.card.install", { "aria-label": "Installation" }, h("div.spread", null, h("b", null, STEPS[s.step] + " (step " + (s.step + 1) + " of " + STEPS.length + ")"), h("span.num", null, s.progress == null ? "" : s.progress + "%")), h("progress", { value: s.progress, max: 100, "aria-label": "Installation progress" }), h("p.help", null, "You can close this window. The installation continues on the NAS."));
    if (st === "crashed") top = notice("bad", "The server stopped unexpectedly", s.crash);
    if (st === "error" || st === "disk_full" || st === "delete_failed") top = notice("bad", { error: "Something went wrong", disk_full: "Storage limit reached", delete_failed: "Deletion not finished" }[st], s.crash);
    if (st === "stopping") top = notice("info", "Saving and stopping", "This can take up to a minute.");
    if (st === "starting") top = notice("info", "Starting", "Players can join when the state is Running.");
    var on = st === "running", address = data.info.address + ":" + s.ports[0].port;
    var cpu = h("dd.num", null, on ? cores(s) + " of " + s.cpuLimit + " cores" : "Not running");
    var mem = h("dd.num", null, on ? gb(s.mem) + " of " + gb(s.memLimit) : "Limit " + gb(s.memLimit));
    if (on) live.push(function () { cpu.textContent = cores(s) + " of " + s.cpuLimit + " cores"; mem.textContent = gb(s.mem) + " of " + gb(s.memLimit); });
    function graph(k) { // the measures since this window is open
      var node = spark(LOAD[s.id][k]);
      live.push(function () { node.firstChild.setAttribute("d", sparkPath(LOAD[s.id][k])); });
      return node;
    }
    var full = st !== "disk_full" && s.disk >= s.diskLimit * 0.9 && notice("warn", "Storage is almost full", gb(s.disk) + " used of " + gb(s.diskLimit) + ". " + DISK[data.info.diskMode]);
    return [top, full, h("div.consolepage", null,
      h("section.card.term", null, h("div.logwrap", null, log.childElementCount ? null : h("p.nolines", null, can("read") ? "No output yet." : "Open this app from the FygoOS desktop to read the console."), log, jump),
        can("console") ? h("form.cmd", { onsubmit: function (e) {
          e.preventDefault(); var v = input.value.trim(); if (!v) return;
          ui.history.push(v); past = ui.history.length; input.value = ui.cmd = ""; follow = true; api.command(s.id, v).then(null, oops);
        } }, input, h("button.btn.primary#send", { type: "submit", disabled: !on }, "Send")) : h("p.cmd.help", null, "You can read this console, not send commands.")),
      h("aside.card.stats", { "aria-label": "Activity" },
        h("div.addr", null, h("span.lbl", null, "Address to join"), h("div.join", null, h("code", null, address), iconBtn("copy-addr", "Copy the address", "copy", function () { copy(address); }))),
        h("dl", null, h("div.graph", null, h("dt", null, "CPU"), cpu, on && graph("cpu")),
          h("div.graph", null, h("dt", null, "Memory"), mem, on && graph("mem")),
          h("div", null, h("dt", null, "Players"), h("dd.num", null, "Not known" + (s.max ? ", max " + s.max : ""))), h("div", null, h("dt", null, "Running for"), h("dd", null, s.uptime || "Not running")))))];
  }

  function tabFiles(s) {
    var path = ui.path, parts = path ? path.split("/") : [], list = h("tbody", { role: "rowgroup" }), box = h("div.frame", { "data-scroll": "files" + path, tabindex: "0", "aria-label": "Files" }, h("p.pad", { role: "status" }, "Loading the folder…"));
    function open(p) { ui.path = p; ui.file = null; render(); }
    function full(name) { return (path ? path + "/" : "") + name; }
    api.files(s.id, path).then(function (files) {
      if (!files.length) return box.replaceChildren(h("p.pad", null, "This folder is empty."));
      files.forEach(function (f, i) {
        var edit = function () { ui.file = full(f.name); render("ed-text"); };
        list.appendChild(h("tr", { role: "row", "aria-current": ui.file === full(f.name) ? "true" : null },
          h("td.c-name", { role: "cell" }, icon(f.dir ? "folder" : "file"), f.dir || !f.binary ? h("button.link#file-" + i, { type: "button", onclick: function () { if (f.dir) open(full(f.name)); else edit(); } }, visible(f.name)) : h("span", null, visible(f.name))),
          h("td.c-size", { role: "cell" }, f.dir ? "Folder" : f.size), h("td.c-date", { role: "cell" }, f.date),
          h("td.c-act", { role: "cell" }, h("div.acts", null, !f.dir && !f.binary && iconBtn("edit-" + i, "Edit " + f.name, "edit", edit), iconBtn("down-" + i, "Download " + f.name + (f.dir ? " as a ZIP file" : ""), "download", function () { say("Not in this prototype."); })))));
      });
      box.replaceChildren(h("table.tbl.t-files", { role: "table" }, h("thead", { role: "rowgroup" }, h("tr", { role: "row" }, ["Name", "Size", "Changed", "Actions"].map(function (t, n) { return h("th" + (n === 3 ? ".c-act" : ""), { role: "columnheader" }, t); }))), list));
    }, function (e) { box.replaceChildren(h("div.pad", { role: "alert" }, h("p", null, e.message), btn("files-retry", "Try again", "restart", function () { render(); }))); });
    var pick = null;
    return [mockup("The files of the server come later."), h("div.files", { "data-open": ui.file ? "true" : null },
      h("section.card.browser", null, h("div.filebar", null, h("nav.crumbs", { "aria-label": "Folder" }, h("ol", null, h("li", null, crumb("Server folder", "", 0)), parts.map(function (p, i) { return h("li", null, crumb(p, parts.slice(0, i + 1).join("/"), i + 1)); }))), btn("upload", "Upload", "upload", function () { say("Not in this prototype."); }), pick), box),
      ui.file ? editor(s, ui.file) : h("section.card.pick", null, h("p", null, "Choose a text file to edit it here.")))];
    function crumb(label, p, i) { return i === parts.length ? h("span", { "aria-current": "page" }, visible(label)) : h("button.link#crumb-" + i, { type: "button", onclick: function () { open(p); } }, visible(label)); }
  }
  function editor(s, path) {
    var d = draft("file-" + s.id + path), text = h("textarea.code#ed-text", { "aria-label": "Content of the file", wrap: "off", spellcheck: "false", autocapitalize: "off", oninput: function () { d.text = this.value; state.textContent = "Not saved"; } });
    var state = h("span.help#ed-state", { "aria-live": "polite" }, "text" in d ? "Not saved" : "");
    if ("text" in d) text.value = d.text; else { text.disabled = true; api.file(s.id, path).then(function (t) { text.value = t; text.disabled = false; }); }
    function close() { delete drafts["file-" + s.id + path]; ui.file = null; render("upload"); }
    return h("section.card.editor", { "aria-label": "Editor" }, h("div.filebar", null, btn("ed-close", "Close the file", "back", function () {
      if ("text" in d) dialog({ title: "Close without saving?", body: h("p", null, "The changes to this file are lost."), label: "Close without saving", danger: true, ok: close }); else close();
    }, ".icon"), h("code.path", null, visible(path)), state, btn("ed-save", "Save", null, function () { api.saveFile(s.id, path, text.value).then(function () { delete d.text; state.textContent = "Saved"; say("File saved."); }, oops); }, ".primary")), text);
  }

  function tabConfig(s) {
    var d = draft("cfg-" + s.id), raw = draft("raw-" + s.id), dirtyForm = Object.keys(d).length > 0, dirtyRaw = "text" in raw;
    // Two views of one file: while one has changes, the other is locked.
    var formPart = h("fieldset.cfgform", { disabled: dirtyRaw }, h("legend.sr", null, "Settings of the game"), MOCK.config.map(function (g) {
      return h("div.group", null, h("h3", null, g.title), h("div.fields", null, g.fields.map(function (f) { return field(d, f, "c", function () { mark("form"); }); })));
    }));
    var text = h("textarea.code#c-raw", { "aria-label": "server.properties", wrap: "off", spellcheck: "false", autocapitalize: "off", readonly: dirtyForm, value: dirtyRaw ? raw.text : properties(), oninput: function () { raw.text = this.value; mark("raw"); } });
    var state = h("p.help", { "aria-live": "polite" }), box;
    function mark(side) {
      dirtyForm = side === "form"; dirtyRaw = side === "raw"; text.readOnly = dirtyForm; formPart.disabled = dirtyRaw;
      state.textContent = !side ? "Changes apply at the next start." : "Not saved. " + (dirtyRaw ? "The form is locked until you save or discard." : "The file is locked until you save or discard.");
      box.setAttribute("data-dirty", side || "");
    }
    function done(keep) {
      if (keep) MOCK.config.forEach(function (g) { g.fields.forEach(function (f) {
        if (dirtyRaw) { var m = raw.text.split("\n").filter(function (l) { return l.indexOf(f.id + "=") === 0; })[0]; if (m) f.value = m.slice(f.id.length + 1); }
        else if (f.id in d) f.value = d[f.id];
      }); });
      delete drafts["cfg-" + s.id]; delete drafts["raw-" + s.id]; say(keep ? "Saved. Restart the server to apply." : "Changes discarded."); render();
    }
    box = h("div.config", { "data-view": ui.cfg },
      h("div.cfgseg", null, seg("cfg", "View", [["form", "Form"], ["raw", "File"]], ui.cfg, function (v) { ui.cfg = v; render(); })),
      h("div.cfgpanes", null, h("section.card.frame.pane-form", { "data-scroll": "cfg" }, formPart), h("section.card.pane-raw", null, h("div.filebar", null, h("code.path", null, "server.properties")), text)),
      h("div.card.consent", null, state, h("div.acts", null, btn("cfg-discard", "Discard", null, function () { done(false); }, ".onlydirty"), btn("cfg-save", "Save", null, function () { say("Not in this prototype."); }, ".primary"))));
    mark(dirtyForm ? "form" : dirtyRaw ? "raw" : "");
    return [mockup("The settings of the game come later. This is the example of another game."), box];
  }

  function tabPorts(s) {
    var edit = false; // not in this prototype
    var conflicts = s.ports.filter(function (p) { return owner(p.port, p.proto, s.id); });
    return [conflicts.map(function (p, i) {
      var by = owner(p.port, p.proto, s.id), next = freePort(p.port, p.proto);
      return notice("warn", p.port + " " + p.proto + " is also used by " + by.name, "The two servers cannot run at the same time.", edit && btn("fix-" + i, "Use " + next, null, function () { p.port = next; say("Port changed to " + next + "."); render("title"); }));
    }), h("div.two", null,
      h("section.card.frame", null, h("div.cardhead", null, h("h2", null, "Ports of this server")), h("table.tbl.t-ports", { role: "table" }, h("thead", { role: "rowgroup" }, h("tr", { role: "row" }, ["Use", "Port", "Protocol", "Inside", "State"].map(function (t) { return h("th", { role: "columnheader" }, t); }))),
        h("tbody", { role: "rowgroup" }, s.ports.map(function (p, i) {
          var bad = owner(p.port, p.proto, s.id);
          return h("tr", { role: "row" }, h("td.c-use", { role: "cell" }, p.use), h("td.c-port", { role: "cell" }, edit ? h("input.input.num#port-" + i, { type: "number", min: 1024, max: 65535, value: p.port, "aria-label": "Port, " + p.use, "aria-invalid": String(!!bad), onchange: function () { var v = +this.value; if (v >= 1024 && v <= 65535) { p.port = v; say("Port saved. It applies at the next start."); } else say("Choose a port between 1024 and 65535."); render(); } }) : h("b", null, p.port)),
            h("td.c-proto", { role: "cell" }, h("span.chip", null, p.proto)), h("td.c-inner.num", { role: "cell" }, h("span.unit", null, "Inside: "), p.inner), h("td.c-ok", { role: "cell" }, h("span.chip", { "data-tone": bad ? "warn" : "ok" }, bad ? "Conflict" : "Reserved")));
        }))), h("p.help.pad", null, edit ? "A changed port applies at the next start." : "Changing a port is not in this prototype.")),
      card("Ports to open on your router", null, h("p", null, "Only for friends outside your home. On your router, forward each of these ports to this NAS."),
        h("ul.plain", null, s.ports.filter(function (p) { return p.router; }).map(function (p, i) { return h("li", null, h("span.grow", null, h("b.num", null, p.port + " " + p.proto), h("span.help.blk", null, "to " + data.info.address + ", port " + p.port)), iconBtn("copy-" + i, "Copy port " + p.port, "copy", function () { copy(String(p.port)); })); })),
        s.ports.some(function (p) { return !p.router; }) && h("p.help", null, "Do not open: " + s.ports.filter(function (p) { return !p.router; }).map(function (p) { return p.port + " " + p.proto + " (" + p.use.toLowerCase() + ")"; }).join(", ") + ".")))];
  }

  function tabPlayers(s) {
    return h("div.empty", null, h("h2", null, "Not in this prototype"), h("p", null, "Use the commands of the game in the console."));
  }

  function tabSettings(s) {
    var d = draft("set-" + s.id), res = resources(d, game(s.game), { cpu: s.cpuLimit, mem: s.memLimit, disk: s.diskLimit }, "s", s.disk);
    return h("div.settings", { "data-scroll": "settings" },
      card("Resources", null, res.node,
        h("div.bar", null, h("p.help", null, "Changing the limits is not in this prototype."), btn("lim-save", "Save resources", null, function () { say("Not in this prototype."); }, ".primary"))),
      card("Update", h("span.chip", null, "Not in this prototype"), h("p", null, "Updates of the game come later.")),
      card("Backups", h("span.chip", null, "Later"), h("p", null, "Automatic backups come in a later version. For now, download the world folder from Files, with the server stopped.")),
      h("section.card.dangerzone", null, h("div.cardhead", null, h("h2", null, "Delete this server")), h("p.name", null, s.name), h("p", null, "Deletes the world, the settings and every file of this server."), h("div.bar", null, btn("del", "Delete server", null, function () {
        dialog({ title: "Delete this server?", body: h("p", null, "The world, the settings and every file of this server are deleted from the NAS. This cannot be undone."), typed: s.name, label: "Delete forever", danger: true, ok: function () { api.remove(s.id).then(function () { go("#/servers"); say("Server deleted."); }, oops); } });
      }, ".danger"))));
  }

  // ---------- Router ----------
  var after = [], lastPage = null;
  function nav() {
    var on = route[0] === "add" ? "add" : "servers";
    function item(id, label) { return h("a#nav-" + id, { href: "#/" + id, "aria-current": on === id ? "page" : null }, icon(id), h("span", null, label)); }
    return h("nav.side", { "aria-label": "Main" }, item("servers", "Servers"), (!data || can("admin")) && item("add", "Add server"));
  }
  function page() {
    if (loadError) return [top("Servers"), h("div.content", null, h("div.empty", { role: "alert" }, h("h2", null, "The app does not answer"), h("p", null, "Your servers keep running. Check that the app is started in App Center, then try again."), btn("retry", "Try again", "restart", load)))];
    if (!data) return [top("Servers"), h("div.content", { "aria-busy": "true" }, h("p.sr", { role: "status" }, "Loading the servers"), h("div.card.skel", null, [1, 2, 3, 4, 5].map(function () { return h("div", null, h("i"), h("i"), h("i")); })))];
    if (route[0] === "server") {
      var s = server(route[1]);
      return s ? pageServer(s, route[2]) : [top("Server not found", null, ["#/servers", "Back to servers"]), h("div.content", null, h("div.empty", null, h("h2", null, "This server does not exist"), h("p", null, "It may have been deleted.")))];
    }
    if (route[0] === "add" && can("admin")) {
      if (route[1] === "import") return route[2] === "review" && ui.egg ? pageReview() : pageImport();
      var g = MOCK.games.filter(function (x) { return x.id === route[1] && x.arch.indexOf(data.info.arch) >= 0; })[0];
      return g ? pageForm(g) : pageAdd();
    }
    return pageServers();
  }
  // focus: id to focus. Without it, the focus and the scroll stay where they were.
  function render(focus) {
    var key = route.join("/"), same = key === lastPage, was = document.activeElement && document.activeElement.id, at = {}, el;
    document.querySelectorAll("[data-scroll]").forEach(function (n) { at[n.getAttribute("data-scroll")] = n.scrollTop; });
    var old = app.querySelector(".main"), y = old ? old.scrollTop : 0;
    live = []; after = [];
    var main = h("main.main", { "data-page": route[0] === "server" ? "server" : "page" }); add(main, page());
    app.replaceChildren(nav(), main);
    if (same) { document.querySelectorAll("[data-scroll]").forEach(function (n) { n.scrollTop = at[n.getAttribute("data-scroll")] || 0; }); main.scrollTop = y; }
    after.forEach(function (f) { f(); });
    if (!document.querySelector("dialog[open]")) {
      el = document.getElementById(typeof focus === "string" ? focus : was);
      if (!el && (lastPage !== null && !same || focus)) el = document.getElementById("title");
      if (el) el.focus({ preventScroll: typeof focus !== "string" });
    }
    var t = document.getElementById("title"); document.title = (t ? t.textContent + " - " : "") + "Game servers";
    lastPage = key;
  }
  function load() { loadError = ""; data = null; render(); api.state().then(function (d) { data = d; render(); }, function (e) { loadError = e.message; render(); }); }
  function onRoute() {
    var next = location.hash.replace(/^#\/?/, "").split("/").map(function (x) { try { return decodeURIComponent(x); } catch (e) { return x; } });
    if (!next[0]) next = ["servers"];
    if (next[0] !== "server" || next[2] && next[2] !== "console") api.watch(null);
    if (next[1] !== route[1]) { ui.path = ""; ui.file = null; }
    route = next; render();
  }
  window.addEventListener("hashchange", function () { document.querySelectorAll("dialog").forEach(function (d) { d.close(); }); onRoute(); });
  setInterval(function () { // the poll: a new state renders the page, new numbers are patched in place
    if (!data || document.hidden) return;
    api.servers().then(function (changed) { if (changed) render(); else live.forEach(function (f) { f(); }); }, function () {});
  }, 2000);
  onRoute(); load();
})();
