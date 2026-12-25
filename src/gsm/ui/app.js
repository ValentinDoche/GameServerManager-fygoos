// Game servers window: Servers, Add server, Server detail.
// From design/mockups. What this version does not have says so on screen.
// Layout of this file: data, api, helpers, components, pages, router. Nothing here
// sets an inline style, and all third-party text (server names, console lines) goes
// through textContent. URLs are relative: the app is served under a prefix.
(function () {
  "use strict";

  // ---------- Data, from the API ----------
  var STORE = { games: [], vars: {}, servers: [] };
  var LOGOS = ["factorio", "minecraft", "mindustry", "terraria", "valheim"]; // see games/SOURCES.md
  var STREAMS = {}; // console of the server on screen: { lines, source }
  var LOAD = {};    // last measures of each server, and of all of them under "all"
  var KEPT = 300;   // measures, one every 2 seconds: 10 minutes

  // ---------- api: relative URLs, the app is served under a prefix ----------
  function call(method, path, body) {
    var o = { method: method, headers: {} };
    if (method !== "GET") o.headers["X-Requested-With"] = "gameservermanager";
    if (body) { o.headers["Content-Type"] = "application/json"; o.body = JSON.stringify(body); }
    return fetch("api/" + path, o).then(function (r) {
      return r.text().then(function (t) {
        var v = null;
        try { v = t ? JSON.parse(t) : null; } catch (e) { /* not from the app */ }
        if (!r.ok) throw Object.assign(new Error(v && v.error ? v.error.message : "The app did not answer."), { code: v && v.error ? v.error.code : "" });
        return v;
      });
    });
  }
  function toGB(mb) { return Math.round((mb || 0) / 1024 * 1000) / 1000; }
  function duration(from) {
    var m = Math.max(0, Math.floor((Date.now() - new Date(from)) / 60000)), hours = Math.floor(m / 60), days = Math.floor(hours / 24);
    return days ? days + " d " + hours % 24 + " h" : hours ? hours + " h " + m % 60 + " min" : m + " min";
  }
  function toProto(list) { return list.map(function (p) { return p.toUpperCase(); }).join("+"); }
  function toGame(t) {
    return { id: t.id, name: t.name, logo: LOGOS.indexOf(t.id) >= 0 ? "games/" + t.id + ".png" : "", arch: t.archs.map(toArch), mem: toGB(t.memory_mb.default), memMin: toGB(t.memory_mb.min), cpu: t.cpu,
      disk: toGB(t.disk_mb.default), diskMin: toGB(t.disk_mb.min), port: t.ports[0].default, proto: toProto(t.ports[0].protos), portEnv: t.ports[0].env };
  }
  function toArch(a) { return { amd64: "x86-64", arm64: "ARM64" }[a] || a; }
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
  function measure(id, cpu, mem) {
    var l = LOAD[id] || (LOAD[id] = { cpu: [], mem: [] });
    l.cpu.push(Math.min(100, cpu * 100 || 0)); l.mem.push(Math.min(100, mem * 100 || 0));
    if (l.cpu.length > KEPT) { l.cpu.shift(); l.mem.shift(); }
  }
  function sum(k) { return STORE.servers.reduce(function (t, s) { return s.status === "running" ? t + s[k] : t; }, 0); }
  function setServers(list) {
    var was = shape(STORE.servers);
    var known = STORE.servers.splice(0);
    list.map(toServer).forEach(function (s) {
      var old = known.filter(function (k) { return k.id === s.id; })[0];
      if (old) s = Object.assign(old, s); // the page on screen holds the object
      STORE.servers.push(s);
      if (s.status !== "running") delete LOAD[s.id]; else measure(s.id, s.cpu / s.cpuLimit, s.mem / s.memLimit);
    });
    measure("all", sum("cpu") / data.info.cores, sum("mem") / data.info.memTotal);
    return was !== shape(STORE.servers);
  }
  function toInfo(r) {
    var e = r.engine || {};
    return { arch: toArch(e.arch || ""), address: location.hostname, cores: e.cpus || 0, memTotal: toGB(e.memory_mb), diskFree: toGB(r.disk_free_mb), diskMode: r.diskMode,
      runtime: r.reachable ? { ok: true, name: "Docker " + e.version } : { ok: false, cause: r.error.message } };
  }
  var api = {
    state: function () {
      return call("GET", "runtime").then(function (r) {
        if (!r.canRead) throw Object.assign(new Error(r.error.message), { code: r.error.code });
        return Promise.all([call("GET", "templates"), call("GET", "servers")]).then(function (a) {
          STORE.games = a[0].map(toGame);
          a[0].forEach(function (t) { STORE.vars[t.id] = t.variables.map(function (v) { return { id: v.env, label: v.name, type: "text", value: v.default }; }); });
          data = { info: toInfo(r), rights: r.canEdit ? ["view", "console", "power", "admin"] : ["view"], servers: STORE.servers };
          setServers(a[1]);
        });
      });
    },
    servers: function () {
      return call("GET", "servers").then(setServers).then(function (changed) {
        // The runtime went away or came back: ask what it is.
        if (STORE.servers.some(function (s) { return s.status === "unknown"; }) !== data.info.runtime.ok) return changed;
        return call("GET", "runtime").then(function (r) { if (!r.canRead) return changed; data.info = toInfo(r); return true; });
      });
    },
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
    remove: function (id) { return call("DELETE", "servers/" + id).then(api.servers); }
  };
  function oops(e) { say(e.message); }

  // ---------- Helpers ----------
  var ICONS = {
    servers: "M4 4h16v6H4zM4 14h16v6H4zM8 7h.01M8 17h.01", add: "M12 5v14M5 12h14", back: "M15 5l-7 7 7 7",
    play: "M8 5l11 7-11 7z", stop: "M6 6h12v12H6z", restart: "M20 11a8 8 0 1 0-2.3 5.7M20 4v7h-7",
    folder: "M3 6h6l2 2h10v11H3z", file: "M6 3h8l4 4v14H6zM14 3v4h4", download: "M12 4v12M7 11l5 5 5-5M5 20h14",
    upload: "M12 16V4M7 9l5-5 5 5M5 20h14", copy: "M9 9h11v11H9zM5 15H4V4h11v1", edit: "M4 20h4L19 9l-4-4L4 16z",
    warn: "M12 3l10 18H2zM12 10v5M12 18h.01",
    custom: "M4 8l8-4 8 4v8l-8 4-8-4zM9 12h6"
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
  function nameOf(s) { return visible(s.name); }
  function gb(v) { return v < 1 && v > 0 ? Math.round(v * 1024) + " MB" : +v.toFixed(1) + " GB"; }
  function game(id) { return STORE.games.filter(function (g) { return g.id === id; })[0] || { id: "custom", name: "Custom server", mem: 2, memMin: 0.5, cpu: 1, disk: 10, diskMin: 1 }; }
  function server(id) { return STORE.servers.filter(function (s) { return s.id === id; })[0]; }
  function can(right) { return data.rights.indexOf(right) >= 0; }
  function owner(port, proto, except) {
    return STORE.servers.filter(function (s) {
      return s.id !== except && s.ports.some(function (p) { return p.port === +port && p.proto === proto; });
    })[0];
  }
  // Who else holds this port: another server, or another use of the same one.
  function clash(s, i) {
    var p = s.ports[i], twin = s.ports.filter(function (q, j) { return j !== i && q.port === p.port && q.proto === p.proto; })[0];
    return twin ? { twin: twin, first: s.ports.indexOf(twin) > i } : owner(p.port, p.proto, s.id);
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
  var data = null, loadError = null, route = [], live = [];
  var drafts = {}; // what is typed and not saved: survives a new render
  var ui = { history: [] };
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
  function stateText(s) { var st = stateOf(s); return STATUS[st] + (st === "installing" && s.progress != null ? " " + s.progress + "%" : ""); }
  function stateChip(s) {
    return h("span.chip.state", { "data-status": stateOf(s) }, h("i"), stateText(s));
  }
  function tile(id) { // the name is always written next to it, so the picture has an empty alt
    var logo = game(id).logo;
    return h("span.tile", null, logo ? h("img", { src: logo, alt: "" }) : icon("custom"));
  }
  // Cards for large windows only: nothing in them is needed to finish a task.
  function more() { return h("div.more", null, Array.prototype.slice.call(arguments)); }
  function steps(title, list) { return h("section.card.frame.steps", { tabindex: "0", "aria-label": title }, h("div.cardhead", null, h("h2", null, title)), h("ol", null, list.map(function (t) { return h("li", null, h("span", null, t)); }))); }
  function portsCard() {
    var list = [];
    data.servers.forEach(function (s) { s.ports.forEach(function (p) { list.push([p, s]); }); });
    return h("section.card.frame", { tabindex: "0", "aria-label": "Ports in use" }, h("div.cardhead", null, h("h2", null, "Ports in use")), list.length ? h("ul.plain", null, list.map(function (x) { return h("li", null, h("b.num.portcol", null, x[0].port + " " + x[0].proto), h("span.grow", null, nameOf(x[1]))); })) : h("p", null, "None yet."));
  }
  function limitsCard() {
    var sum = data.servers.reduce(function (t, s) { return t + s.memLimit; }, 0);
    return h("section.card.frame", { tabindex: "0", "aria-label": "Limits of your servers" }, h("div.cardhead", null, h("h2", null, "Limits of your servers"), h("span.help", null, gb(sum) + " of memory in all, the NAS has " + gb(data.info.memTotal))),
      data.servers.length ? h("ul.plain", null, data.servers.map(function (s) { return h("li", null, h("span.grow", null, nameOf(s)), h("span.help.num", null, s.cpuLimit + (s.cpuLimit === 1 ? " core, " : " cores, ") + gb(s.memLimit) + ", " + gb(s.diskLimit) + " disk")); })) : h("p", null, "No server yet."));
  }
  function notice(tone, title, text, actions) {
    return h("div.notice", { "data-tone": tone, role: tone === "bad" ? "alert" : null }, icon("warn"), h("div.grow", null, h("b", null, title), text && h("p", null, text)), actions);
  }
  function runtimeNotice() {
    var r = data.info.runtime;
    return !r.ok && notice("bad", "Server runtime unavailable", r.cause + " Your servers and their files are safe.",
      btn("runtime-check", "Check again", "restart", load));
  }
  function card(title, extra) {
    var c = h("section.card", null, title && h("div.cardhead", null, h("h2", null, title), extra));
    for (var i = 2; i < arguments.length; i++) add(c, arguments[i]);
    return c;
  }
  function sparkPath(values) {
    if (values.length < 2) values = [values[0] || 0, values[0] || 0];
    return values.map(function (v, i) { return (i ? "L" : "M") + i * 100 / (values.length - 1) + " " + (40 - v * 0.38); }).join("");
  }
  function spark(values) { // the viewBox is stretched by CSS: right at every size, without a redraw
    return svg("svg", { viewBox: "0 0 100 40", preserveAspectRatio: "none", "class": "spark", "aria-hidden": "true" }, svg("path", { d: sparkPath(values) }));
  }
  function dialog(o) {
    var from = document.activeElement && document.activeElement.id, done = false, check, typed;
    var error = h("p.error", { role: "alert" });
    var d = h("dialog.dialog", { "aria-labelledby": "dlg-title" },
      h("form", { method: "dialog", onsubmit: function (e) {
        e.preventDefault();
        if (check && !check.checked) { error.textContent = o.checkError; check.focus(); return; }
        if (typed && typed.value.trim() !== o.typed.trim()) { error.textContent = "The name does not match."; typed.focus(); return; }
        done = true; d.close(); if (o.ok) o.ok();
      } },
        h("h2#dlg-title", null, o.title),
        h("div.dlgbody", null, o.body,
          o.typed && h("label.field", null, h("span", null, "Type the name of the server to confirm"), h("span.quote", null, o.typed), typed = h("input.input#dlg-typed", { type: "text", autocomplete: "off", spellcheck: "false" })),
          o.check && h("label.check", null, check = h("input#dlg-check", { type: "checkbox" }), h("span", null, o.check)),
          (o.check || o.typed) && error),
        h("div.dlgbar", null, o.ok && h("button.btn#dlg-cancel", { type: "button", onclick: function () { d.close(); } }, "Cancel"),
          h("button.btn#dlg-ok" + (o.danger ? ".danger" : ".primary"), { type: "submit" }, o.label || "Close"))));
    d.addEventListener("close", function () { d.remove(); if (!done) focusFirst([from, "title"]); });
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
        return ["", "This NAS has " + gb(i.memTotal) + "."];
      }),
      one("disk", "Storage, GB", disk, null, function (v) {
        if (used && !(v >= low)) return ["error", "The server already uses " + gb(used) + ". Choose at least " + low + " GB."];
        if (!(v >= low)) return ["error", g.name + " needs at least " + low + " GB."];
        if (v % 1) return ["error", "Choose a whole number of GB."];
        if (v > room) return ["error", "The volume has " + gb(room) + " available."];
        return ["", gb(i.diskFree) + " free on the volume. " + DISK[i.diskMode]];
      }));
    return { node: node, check: function () { var bad = run(); if (bad) bad.focus(); return !bad; } };
  }
  var DISK = { strict: "The server cannot write more than this size.", watched: "The server is stopped when it reaches this size." };
  // Use against the limit, in the list and in the header of a server.
  function use(value, limit, unit, label) { return [h("span", null, value, h("small", null, h("span.of", null, " of "), h("span.sl", null, "/"), +limit.toFixed(2) + unit)), h("progress", { value: parseFloat(value), max: limit, "aria-label": label, "data-tone": parseFloat(value) >= limit * 0.9 ? "warn" : null })]; }
  function cores(s) { return s.cpu.toFixed(1); }
  function usage(s) {
    var on = s.status === "running", cpu = h("dd"), mem = h("dd"), box;
    function show() { cpu.replaceChildren.apply(cpu, use(on ? cores(s) : "0", s.cpuLimit, " cores", "CPU used")); }
    function showMem() { mem.replaceChildren.apply(mem, use(on ? +s.mem.toFixed(2) : "0", s.memLimit, " GB", "Memory used")); }
    show(); showMem(); if (on) live.push(show, showMem);
    box = h("dl.usage", { "aria-label": "Use of the limits" }, h("div", null, h("dt", null, "CPU"), cpu),
      h("div", null, h("dt", null, "Memory"), mem),
      h("div", null, h("dt", null, "Disk"), h("dd", null, use(+s.disk.toFixed(2), s.diskLimit, " GB", "Disk used"))));
    return box;
  }

  // ---------- Power ----------
  function power(s, action) {
    function run() { api.power(s.id, action).then(function () { render(); }, function (e) { oops(e); api.servers().then(function () { render(); }, function () {}); }); say({ start: "Starting ", stop: "Stopping ", restart: "Restarting ", kill: "Forced to stop: " }[action] + nameOf(s)); }
    if (action === "kill") return dialog({ title: "Force this server to stop?", body: h("p", null, "The game does not get the time to save. What happened since the last save is lost."), label: "Force stop", danger: true, ok: run });
    if (action !== "start") return dialog({
      title: (action === "stop" ? "Stop " : "Restart ") + nameOf(s) + "?", body: h("p", null, "Connected players are disconnected. The game saves first."),
      label: action === "stop" ? "Stop server" : "Restart server", danger: true, ok: run });
    run();
  }
  function powerButtons(s, make, where) {
    if (!can("power")) return null;
    var st = s.status, off = { "aria-disabled": data.info.runtime.ok ? null : "true" }, p = where + "-" + s.id;
    function of(label) { return where === "row" ? label + " " + nameOf(s) : label; }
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
    var head = top("Servers", can("admin") && h("a.btn.primary#add-top", { href: "#/add" }, icon("add"), h("span", null, "Add server")));
    if (!list.length) return [head, h("div.content", null, runtimeNotice(), h("div.card.void", null, h("div.empty", null, h("span.tile.big", { "aria-hidden": "true" }, icon("servers")), h("h2", null, "No server yet"),
      h("p", null, can("admin") ? "Choose a game, give the server a name, and it runs on this NAS. Friends join with its address." : "An administrator of this NAS can add one."),
      can("admin") && h("a.btn.primary#add-first", { href: "#/add" }, icon("add"), h("span", null, "Add your first server")))))];
    function fact(k, v, value, max) { return h("div.fact", null, h("dt", null, k), h("dd", null, v), max && h("progress", { value: value, max: max, "aria-label": k })); }
    var i = data.info;
    var rows = list.map(function (s) {
      var on = s.status === "running", cpu = h("div");
      function load() { cpu.replaceChildren.apply(cpu, use(on ? cores(s) : 0, s.cpuLimit, "", "CPU used")); }
      load(); if (on) live.push(load);
      return h("tr", { role: "row" },
        h("td.c-name", { role: "cell" }, h("a.open#open-" + s.id, { href: "#/server/" + s.id + "/console" }, tile(s.game), h("span.who", null, h("b", null, nameOf(s)), h("small", null, h("span.st", { "data-status": stateOf(s) }, stateText(s)), h("span.gname", null, game(s.game).name))))),
        h("td.c-state", { role: "cell" }, stateChip(s)),
        h("td.c-players" + (on ? "" : ".none"), { role: "cell" }, !s.max ? "Not known" : on ? ["max " + s.max, h("span.unit", null, " players")] : "max " + s.max),
        h("td.c-ports", { role: "cell" }, h("span.unit", null, s.ports.length > 1 ? "Ports " : "Port "), s.ports.map(function (p) { return h("span.port", null, p.port, h("small", null, " " + p.proto)); })),
        h("td.c-load.c-cpu" + (on ? "" : ".none"), { role: "cell" }, h("span.unit", null, "CPU "), cpu),
        h("td.c-load.c-mem" + (on ? "" : ".none"), { role: "cell" }, h("span.unit", null, "Memory "), h("div", null, use(on ? +s.mem.toFixed(2) : 0, s.memLimit, " GB", "Memory used"))),
        h("td.c-load.c-disk", { role: "cell" }, h("span.unit", null, "Disk "), h("div", null, use(+s.disk.toFixed(2), s.diskLimit, " GB", "Disk used"))),
        h("td.c-act", { role: "cell" }, h("div.acts", null, powerButtons(s, iconBtn, "row"))));
    });
    return [head, h("div.content", null, runtimeNotice(),
      h("dl.card.strip", null, fact("Running", up.length + " of " + list.length), fact("CPU used", sum("cpu").toFixed(1) + " of " + i.cores + " cores", sum("cpu"), i.cores), fact("Memory used", gb(sum("mem")) + " of " + gb(i.memTotal), sum("mem"), i.memTotal)),
      h("div.overview", null,
        h("section.card.frame", { "data-scroll": "servers", tabindex: "0", "aria-label": "List of servers" }, h("table.tbl.t-servers", { role: "table" },
          h("thead", { role: "rowgroup" }, h("tr", { role: "row" }, ["Server", "State", "Players", "Ports", "CPU cores", "Memory", "Disk", "Actions"].map(function (t, n) { return h("th" + (n === 7 ? ".c-act" : ""), { role: "columnheader" }, t); }))),
          h("tbody", { role: "rowgroup" }, rows))),
        nasTrend(),
        h("aside.wide", { "aria-label": "This NAS" },
          card("This NAS", null, h("dl.pairs", null, pair("Address", i.address), pair("Processor", i.arch + ", " + i.cores + " cores"), pair("Memory", gb(i.memTotal)), pair("Storage free", gb(i.diskFree)), pair("Runtime", i.runtime.ok ? i.runtime.name : "Unavailable"))),
          portsCard())))];
  }
  function nasTrend() {
    var i = data.info;
    return trendCard("Use in the last 10 minutes", trend("CPU", function () { return sum("cpu").toFixed(1) + " cores now"; }, i.cores + " cores", "all", "cpu"), trend("Memory", function () { return gb(sum("mem")) + " now"; }, gb(i.memTotal), "all", "mem"));
  }
  function serverTrend(s) {
    var on = s.status === "running";
    return trendCard("Use in the last 10 minutes", trend("CPU", function () { return on ? cores(s) + " cores now" : "Not running"; }, s.cpuLimit + " cores", s.id, "cpu"), trend("Memory", function () { return on ? gb(s.mem) + " now" : "Not running"; }, gb(s.memLimit), s.id, "mem"));
  }
  function trendCard(label) { return h("section.card.trend", { "aria-label": label }, Array.prototype.slice.call(arguments, 1)); }
  function trend(title, now, max, id, k) {
    var text = h("span.help.num"), node = spark([]);
    function show() { text.textContent = now(); node.firstChild.setAttribute("d", sparkPath(LOAD[id] ? LOAD[id][k] : [])); }
    show(); live.push(show);
    return h("div", null, h("div.spread", null, h("h2", null, title), text), h("div.plot", null, h("span.help", null, max), node), h("div.spread.help", null, h("span", null, "Up to 10 minutes ago"), h("span", null, "Now")));
  }
  function pair(k, v) { return h("div", null, h("dt", null, k), h("dd", null, v)); }

  function pageAdd() {
    var arch = data.info.arch;
    function runs(g) { return g.arch.indexOf(arch) >= 0; }
    var list = STORE.games.filter(runs).concat(STORE.games.filter(function (g) { return !runs(g); })); // those that cannot run come last
    function one(id, name, tags, action, off) { return h("li.card.game", { "data-off": off ? "true" : null }, tile(id), h("div.gametext", null, h("h2", null, name), tags.length > 0 && h("div.chips", null, tags.map(function (a) { return h("span.chip", null, a); })), off && h("p.reason", null, "Does not run on this NAS")), action); }
    var other = one("custom", "Another game", ["Not in this version"], null);
    var cards = list.map(function (g) { return one(g.id, g.name, g.arch, runs(g) && h("a.btn#set-" + g.id, { href: "#/add/" + g.id, "aria-label": "Set up " + g.name }, "Set up"), !runs(g)); });
    cards.push(other);
    return [top("Add server", null, ["#/servers", "Back to servers"]), h("div.content", null, runtimeNotice(), h("div.stack2.always.choose", null, h("ul.catalog", null, cards),
      more(steps("How it works", ["Choose a game, a name and the resources to give.", "The app downloads the game and installs it. You can follow it in the console.", "Start the server and share its address."]), limitsCard(), portsCard()), nasTrend()))];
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
      else if (by) add(msg, [h("span.error", null, d.port + " " + g.proto + " is already used by " + nameOf(by) + "."), btn("port-fix", "Use " + freePort(d.port, g.proto), null, function () { d.port = freePort(d.port, g.proto); port.value = d.port; check(); port.focus(); }, ".sm")]);
      else add(msg, h("span.help", null, user && d.port !== g.port ? g.port + " is used by " + nameOf(user) + ", so " + d.port + " is proposed." : "Checked again when you install."));
      return !by && !bad;
    }
    check();
    function create() {
      var ports = {}, vars = {};
      ports[g.portEnv] = d.port;
      STORE.vars[g.id].forEach(function (f) { vars[f.id] = f.id in d ? d[f.id] : f.value; });
      api.create({ name: d.name.trim(), template: g.id, cpu: d.cpu, memory_mb: Math.round(d.mem * 1024), disk_mb: Math.round(d.disk * 1024), ports: ports, variables: vars })
        .then(function (s) { delete drafts["add-" + g.id]; go("#/server/" + s.id + "/console"); }, oops);
    }
    return [top("New " + g.name + " server", null, ["#/add", "Back to the games"], tile(g.id)), h("div.content", null, runtimeNotice(),
      h("div.stack2", null, h("form.two.fill", { novalidate: true, onsubmit: function (e) {
        e.preventDefault();
        if (!name.value.trim()) { nameError.textContent = "Give the server a name."; name.focus(); return; }
        if (visible(name.value) !== name.value) { nameError.textContent = "This name holds a hidden character. Delete it and type it again."; name.focus(); return; }
        if (!res.check()) return;
        if (!check()) { port.focus(); return; }
        if (!data.info.runtime.ok) { say("The server runtime is unavailable."); return; }
        create();
      } },
        h("section.card.frame", { "data-scroll": "form" }, h("div.cardhead", null, h("h2", null, "Server")), h("div.fields", null,
          h("label.field.full", { "for": "f-name" }, h("span", null, "Server name"), name, nameError),
          STORE.vars[g.id].map(function (f) { return field(d, f, "f"); }))),
        h("section.card.frame", { "data-scroll": "form2" }, h("div.cardhead", null, h("h2", null, "Resources")), res.node, h("div.fields.one", null,
          h("label.field", { "for": "f-port" }, h("span", null, "Port, " + g.proto), port), msg),
          h("div.bar", null, h("button.btn.primary#f-install", { type: "submit" }, "Install server")))),
      more(steps("What happens next", ["The app downloads " + g.name + " and installs it. This can take a few minutes.", "Follow the installation in the console. You can close the window.", "Start the server. The address to join is next to the console.", "For friends outside your home, open the port on your router. The Ports tab says how."]), limitsCard(), portsCard())))];
  }
  function notYet(title, text) { return h("div.card.void", null, h("div.empty", null, h("h2", null, "Not in this version"), h("p", null, title + " come later. " + text))); }

  // Server detail
  var TABS = [["console", "Console", "view"], ["files", "Files", "view"], ["config", "Config", "view"], ["ports", "Ports", "view"], ["players", "Players", "view"], ["settings", "Settings", "admin"]];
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
    return [top(nameOf(s), [stateChip(s), h("div.acts", null, powerButtons(s, btn, "top"))], ["#/servers", "Back to servers"], tile(s.game)), h("div.tabrow", null, bar, usage(s)), panel];
  }

  function tabConsole(s) {
    var st = stateOf(s), log = h("div.log#log", { role: "log", "aria-live": "polite", "aria-relevant": "additions", "aria-label": "Console output", tabindex: "0", "data-scroll": "log-" + s.id }), shown = 0, follow = true;
    var jump = btn("jump", "Latest", null, function () { log.scrollTop = log.scrollHeight; log.focus(); }, ".sm.jump", { hidden: true });
    log.addEventListener("scroll", function () { follow = log.scrollHeight - log.scrollTop - log.clientHeight < 30; jump.hidden = follow; });
    function feed() {
      var all = api.lines(s), none = log.parentNode && log.parentNode.querySelector(".nolines");
      if (none && all.length) none.remove();
      for (; shown < all.length; shown++) log.appendChild(h("div.ln", null, ansi(all[shown])));
      while (log.childElementCount > 1000) log.firstElementChild.remove();
      if (follow) log.scrollTop = log.scrollHeight;
    }
    if (window.ResizeObserver) new ResizeObserver(function () { if (follow) log.scrollTop = log.scrollHeight; }).observe(log);
    api.watch(s.id);
    feed(); live.push(feed); after.push(function () { log.scrollTop = log.scrollHeight; });
    var past = ui.history.length;
    var input = h("input.input.mono#cmd", { type: "text", "aria-label": "Command", placeholder: st === "running" ? "Type a command" : "Start the server to send commands", disabled: st !== "running", value: draft("cmd-" + s.id).text || "", oninput: function () { draft("cmd-" + s.id).text = this.value; }, autocomplete: "off", autocapitalize: "off", spellcheck: "false", enterkeyhint: "send", onkeydown: function (e) {
      if (e.key !== "ArrowUp" && e.key !== "ArrowDown") return;
      e.preventDefault(); past = Math.max(0, Math.min(ui.history.length, past + (e.key === "ArrowUp" ? -1 : 1))); this.value = draft("cmd-" + s.id).text = ui.history[past] || "";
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
      var node = spark((LOAD[s.id] || { cpu: [], mem: [] })[k]);
      live.push(function () { node.firstChild.setAttribute("d", sparkPath((LOAD[s.id] || { cpu: [], mem: [] })[k])); });
      return node;
    }
    var full = st !== "disk_full" && s.disk >= s.diskLimit * 0.9 && notice("warn", "Storage is almost full", gb(s.disk) + " used of " + gb(s.diskLimit) + ". " + DISK[data.info.diskMode]);
    return [top, full, h("div.consolepage", null,
      h("section.card.term", null, h("div.logwrap", null, log.childElementCount ? null : h("p.nolines", null, "No output yet."), log, jump),
        can("console") ? h("form.cmd", { onsubmit: function (e) {
          e.preventDefault(); var v = input.value.trim(); if (!v) return;
          ui.history.push(v); past = ui.history.length; input.value = draft("cmd-" + s.id).text = ""; follow = true; api.command(s.id, v).then(null, oops);
        } }, input, h("button.btn.primary#send", { type: "submit", disabled: !on }, "Send")) : h("p.cmd.help", null, "You can read this console, not send commands.")),
      h("aside.card.stats", { "aria-label": "Activity" },
        h("div.addr", null, h("span.lbl", null, "Address to join"), h("div.join", null, h("code", null, address), iconBtn("copy-addr", "Copy the address", "copy", function () { copy(address); }))),
        h("dl", null, h("div.graph", null, h("dt", null, "CPU"), cpu, on && graph("cpu")),
          h("div.graph", null, h("dt", null, "Memory"), mem, on && graph("mem")),
          h("div", null, h("dt", null, "Players"), h("dd.num", null, "Not known" + (s.max ? ", max " + s.max : ""))), h("div", null, h("dt", null, "Running for"), h("dd", null, s.uptime || "Not running")))))];
  }

  function tabFiles() { return notYet("Files", "They are safe on the NAS, in the folder of this server."); }
  function tabConfig() { return notYet("The settings of the game", "What you chose when you added this server is kept."); }

  function tabPorts(s) {
    var edit = false; // not in this version
    return [s.ports.map(function (p, i) {
      var by = clash(s, i), next = freePort(p.port, p.proto), text = p.port + " " + p.proto;
      if (!by || by.first) return null; // a port used twice is said once
      return notice("warn", by.twin ? text + " is used twice by this server" : text + " is also used by " + nameOf(by), by.twin ? p.use + " and " + by.twin.use + " need two different ports. The server cannot start." : "The two servers cannot run at the same time.",
        edit && btn("fix-" + i, "Use " + next, null, function () { p.port = next; say("Port changed to " + next + "."); render("port-" + i); }));
    }), h("div.stack2.always", null, h("div.two", null,
      h("section.card.frame", null, h("div.cardhead", null, h("h2", null, "Ports of this server")), h("table.tbl.t-ports", { role: "table" }, h("thead", { role: "rowgroup" }, h("tr", { role: "row" }, ["Use", "Port", "Protocol", "Inside", "State"].map(function (t) { return h("th", { role: "columnheader" }, t); }))),
        h("tbody", { role: "rowgroup" }, s.ports.map(function (p, i) {
          var bad = clash(s, i);
          return h("tr", { role: "row" }, h("td.c-use", { role: "cell" }, p.use), h("td.c-port", { role: "cell" }, edit ? h("input.input.num#port-" + i, { type: "number", min: 1024, max: 65535, value: p.port, "aria-label": "Port, " + p.use, "aria-invalid": String(!!bad), onchange: function () { var v = +this.value; if (v >= 1024 && v <= 65535) { p.port = v; say("Port saved. It applies at the next start."); } else say("Choose a port between 1024 and 65535."); render(); } }) : h("b", null, p.port)),
            h("td.c-proto", { role: "cell" }, h("span.chip", null, p.proto)), h("td.c-inner.num", { role: "cell" }, h("span.unit", null, "Inside: "), p.inner), h("td.c-ok", { role: "cell" }, h("span.chip", { "data-tone": bad ? "warn" : "ok" }, bad ? "Conflict" : "Reserved")));
        }))), h("p.help.pad", null, edit ? "A changed port applies at the next start." : "Changing a port is not in this version.")),
      card("Ports to open on your router", null, h("p", null, "Only for friends outside your home. On your router, forward each of these ports to this NAS."),
        h("ul.plain", null, s.ports.map(function (p, i) {
          var bad = clash(s, i);
          return p.router && h("li", null, h("span.grow", null, h("b.num", null, p.port + " " + p.proto), h("span.help.blk", null, bad && bad.twin ? "Used twice. Fix the conflict before you open it." : "to " + data.info.address + ", port " + p.port)), !(bad && bad.twin) && iconBtn("copy-" + i, "Copy port " + p.port, "copy", function () { copy(String(p.port)); }));
        })),
        s.ports.some(function (p, i) { return !p.router && !(clash(s, i) || {}).twin; }) && h("p.help", null, "Do not open: " + s.ports.filter(function (p, i) { return !p.router && !(clash(s, i) || {}).twin; }).map(function (p) { return p.port + " " + p.proto + " (" + p.use.toLowerCase() + ")"; }).join(", ") + "."))),
      more(steps("Open a port on your router", ["Open the page of your router and find Port forwarding, or NAT.", "Add a rule to " + data.info.address + ", with the same port outside and inside, and the protocol shown here.", "Give your friends the public address of your router and the port."]),
        steps("Friends cannot join?", ["Check that the state of the server is Running.", "Check the protocol of the rule. TCP and UDP are two different rules.", "Some providers share one public address between homes (CGNAT). Ask yours for a public address."]), portsCard()))];
  }

  function tabPlayers() {
    return notYet("Players", "Use the commands of the game in the console.");
  }

  function tabSettings(s) {
    return h("div.settings", { "data-scroll": "settings" },
      card("Resources", null, h("dl.pairs", null, pair("CPU", s.cpuLimit + (s.cpuLimit === 1 ? " core" : " cores")), pair("Memory", gb(s.memLimit)), pair("Storage", gb(s.diskLimit) + ". " + DISK[data.info.diskMode])), h("p.help", null, "Not in this version: changing the limits. They are chosen when the server is added.")),
      card("Update", h("span.chip", null, "Not in this version"), h("p", null, "Updates of the game come later.")),
      h("section.card.extra", null, h("div.cardhead", null, h("h2", null, "About")), h("dl.pairs", null, pair("Game", game(s.game).name), pair("Address", data.info.address + ":" + s.ports[0].port), pair("Running for", s.uptime || "Not running"), pair("Storage used", gb(s.disk) + " of " + gb(s.diskLimit)))),
      card("Backups", h("span.chip", null, "Not in this version"), h("p", null, "Automatic backups come later.")),
      h("section.card.dangerzone", null, h("div.cardhead", null, h("h2", null, "Delete this server")), h("p.name", null, nameOf(s)), h("p", null, "Deletes the world, the settings and every file of this server."), h("div.bar", null, btn("del", "Delete server", null, function () {
        dialog({ title: "Delete this server?", body: h("p", null, "The world, the settings and every file of this server are deleted from the NAS. This cannot be undone."), typed: nameOf(s), label: "Delete forever", danger: true, ok: function () { api.remove(s.id).then(function () { go("#/servers"); say("Server deleted."); }, oops); } });
      }, ".danger"))),
      h("div.extra", null, limitsCard()),
      serverTrend(s));
  }

  // ---------- Router ----------
  var after = [], lastPage = null;
  function nav() {
    var on = route[0] === "add" ? "add" : "servers";
    function item(id, label) { return h("a#nav-" + id, { href: "#/" + id, "aria-current": on === id ? "page" : null }, icon(id), h("span", null, label)); }
    return h("nav.side", { "aria-label": "Main" }, h("button.skip#skip", { type: "button", onclick: function () { focusFirst(["title"]); } }, "Skip to content"), item("servers", "Servers"), (!data || can("admin")) && item("add", "Add server"));
  }
  function page() {
    if (loadError) return [top("Servers"), h("div.content", null, h("div.empty", { role: "alert" }, h("h2", null, loadError.code === "forbidden" ? "You cannot use this app" : "The app does not answer"), h("p", null, loadError.code === "forbidden" ? loadError.message : "Your servers keep running. Check that the app is started in App Center, then try again."), btn("retry", "Try again", "restart", load)))];
    if (!data) return [top("Servers"), h("div.content", { "aria-busy": "true" }, h("p.sr", { role: "status" }, "Loading the servers"), h("div.card.skel", null, [1, 2, 3, 4, 5].map(function () { return h("div", null, h("i"), h("i"), h("i")); })))];
    if (route[0] === "server") {
      var s = server(route[1]);
      return s ? pageServer(s, route[2]) : [top("Server not found", null, ["#/servers", "Back to servers"]), h("div.content", null, h("div.empty", null, h("h2", null, "This server does not exist"), h("p", null, "It may have been deleted.")))];
    }
    if (route[0] === "add" && can("admin")) {
      var g = STORE.games.filter(function (x) { return x.id === route[1] && x.arch.indexOf(data.info.arch) >= 0; })[0];
      return g ? pageForm(g) : pageAdd();
    }
    return pageServers();
  }
  // The bar is under the page and the rail before it: the nav moves in the DOM, so the focus order is the visual order.
  var barQuery = window.matchMedia("(max-width: 559.98px), (max-width: 820.98px) and (min-height: 480.02px)"); // same as app.css
  function placeNav() {
    var side = app.querySelector(".side"), el = document.activeElement;
    if (barQuery.matches) app.append(side); else app.prepend(side);
    if (side.contains(el)) el.focus();
  }
  barQuery.addEventListener("change", placeNav);
  function focusFirst(ids) {
    for (var i = 0; i < ids.length; i++) {
      var el = ids[i] && document.getElementById(ids[i]);
      if (el && !el.disabled) { el.focus({ preventScroll: ids[i] === "title" }); if (document.activeElement === el) return true; }
    }
    return false;
  }
  // focus: id to focus. Without it, the focus and the scroll stay where they were,
  // or go to the closest thing that still exists.
  function render(focus) {
    if (typeof focus !== "string") focus = "";
    var key = route.join("/"), same = key === lastPage, a = document.activeElement, was = a && a !== document.body ? a.id : "", caret = null, at = {};
    var row = a && a.closest && a.closest("tr"), near = row && row.querySelector("a[id]"), tabbed = /^tab-/.test(was);
    try { if (a.tagName === "TEXTAREA" || a.tagName === "INPUT") caret = [a.selectionStart, a.selectionEnd, a.scrollTop]; } catch (e) { caret = null; }
    near = near ? near.id : "";
    document.querySelectorAll("[data-scroll]").forEach(function (n) { at[n.getAttribute("data-scroll")] = n.scrollTop; });
    var old = app.querySelector(".main"), y = old ? old.scrollTop : 0;
    live = []; after = [];
    var main = h("main.main", { "data-page": route[0] === "server" ? "server" : "page" }); add(main, page());
    app.replaceChildren(nav(), main); placeNav();
    if (same) { document.querySelectorAll("[data-scroll]").forEach(function (n) { n.scrollTop = at[n.getAttribute("data-scroll")] || 0; }); main.scrollTop = y; }
    after.forEach(function (f) { f(); });
    if (!document.querySelector("dialog[open]")) {
      if (focus || same && was) {
        focusFirst([focus, was, near, "tab-" + route[2], "title"]);
        var el = document.activeElement;
        if (caret && el.id === was && caret[0] != null) try { el.setSelectionRange(caret[0], caret[1]); el.scrollTop = caret[2]; } catch (e) { /* a number field has no caret */ }
      } else if (lastPage !== null && !same) focusFirst([tabbed && was, "title"]);
    }
    var t = document.getElementById("title"); document.title = (t ? t.textContent + " - " : "") + "Game servers";
    lastPage = key;
  }
  function load() { loadError = null; data = null; render(); api.state().then(render, function (e) { data = null; loadError = e; render(); }); }
  function onRoute() {
    var next = location.hash.replace(/^#\/?/, "").split("/").map(function (x) { try { return decodeURIComponent(x); } catch (e) { return x; } });
    if (!next[0]) next = ["servers"];
    if (next[0] !== "server" || next[2] && next[2] !== "console") api.watch(null);
    route = next; render();
  }
  window.addEventListener("hashchange", function () { document.querySelectorAll("dialog").forEach(function (d) { d.close(); }); onRoute(); });
  setInterval(function () { // the poll: a new state renders the page, new numbers are patched in place
    if (!data || document.hidden) return;
    api.servers().then(function (changed) { if (changed) render(); else live.forEach(function (f) { f(); }); }, function () {});
  }, 2000);
  onRoute(); load();
})();
