// Game servers window: Servers, Add server, Server detail.
// Layout of this file: MOCK (fake data), api (replace each function by a fetch),
// helpers, components, pages, router. Nothing here sets an inline style, and all
// third-party text (server names, console lines, file names, eggs) goes through
// textContent. URLs are relative: the app is served under a prefix.
(function () {
  "use strict";

  // ---------- MOCK: remove when the API exists ----------
  var query = new URLSearchParams(location.search);
  var DEMO = (query.get("state") || "").split(",");
  function demo(name) { return DEMO.indexOf(name) >= 0; }
  var LONG_NAME = "The extremely long server name that somebody typed to test the limits of 80 char";
  var ESC = "\u001b[";
  var MOCK = {
    // rights: view (always), console, files, power, admin
    rights: query.has("rights") ? query.get("rights").split(",") : ["view", "console", "files", "power", "admin"],
    info: {
      arch: demo("arm64") ? "ARM64" : "x86-64", address: "192.168.1.20", cores: 4, memTotal: 16, memFree: 6.5, diskFree: 412,
      // strict: the volume enforces the limit. watched: the app measures and stops the server.
      diskMode: demo("strict") ? "strict" : "watched",
      runtime: demo("runtime")
        ? { ok: false, cause: "The container service of this NAS is not running.", action: "Open App Center, start Docker, then check again." }
        : { ok: true, name: "Docker 28.1" }
    },
    games: [ // logo: a local file with permission, see games/SOURCES.md. Without it, a neutral drawing.
      { id: "minecraft", name: "Minecraft Java", arch: ["x86-64", "ARM64"], mem: 2, memMin: 1, cpu: 2, disk: 10, diskMin: 2, licence: "eula", port: 25565, proto: "TCP" },
      { id: "terraria", name: "Terraria", arch: ["x86-64", "ARM64"], mem: 1, memMin: 0.5, cpu: 1, disk: 2, diskMin: 1, port: 7777, proto: "TCP" },
      { id: "factorio", name: "Factorio", logo: "games/factorio.png", arch: ["x86-64", "ARM64"], mem: 2, memMin: 1, cpu: 2, disk: 5, diskMin: 1, port: 34197, proto: "UDP" },
      { id: "mindustry", name: "Mindustry", logo: "games/mindustry.png", arch: ["x86-64", "ARM64"], mem: 0.5, memMin: 0.5, cpu: 1, disk: 2, diskMin: 1, port: 6567, proto: "TCP" },
      { id: "valheim", name: "Valheim", arch: ["x86-64"], mem: 4, memMin: 2, cpu: 2, disk: 10, diskMin: 3, steam: "No Steam account needed.", port: 2456, proto: "UDP" }
    ],
    vars: {
      minecraft: [
        { id: "version", label: "Version", type: "select", options: ["Latest release", "1.21.4", "1.20.6"], value: "Latest release" },
        { id: "motd", label: "Message in the server list", type: "text", value: "A server on my NAS" },
        { id: "max", label: "Players, maximum", type: "number", min: 1, max: 100, value: 20 },
        { id: "mode", label: "Game mode", type: "select", options: ["Survival", "Creative", "Adventure"], value: "Survival" },
        { id: "seed", label: "World seed", type: "text", value: "", help: "Optional. Empty: a random world." }
      ],
      other: [
        { id: "world", label: "World name", type: "text", value: "World" },
        { id: "password", label: "Password to join", type: "text", value: "", help: "Optional. Empty: anyone who has the address can join." },
        { id: "max", label: "Players, maximum", type: "number", min: 1, max: 64, value: 8 }
      ]
    },
    servers: demo("empty") ? [] : [
      { id: "s1", name: demo("long") ? LONG_NAME : "Family survival", game: "minecraft", status: "running", players: 3, max: 20, cpu: 0.9, disk: 3.1, diskLimit: 10, mem: 2.9, memLimit: 4, cpuLimit: 2, ports: [{ use: "Game", port: 25565, inner: 25565, proto: "TCP", router: true }, { use: "Remote console", port: 25575, inner: 25575, proto: "TCP", router: false }], uptime: "2 d 4 h", version: "1.21.3", update: "1.21.4" },
      { id: "s2", name: "Factory night", game: "factorio", status: "running", players: 1, max: 8, cpu: 0.8, disk: 4.6, diskLimit: 5, mem: 1.2, memLimit: 2, cpuLimit: 2, ports: [{ use: "Game", port: 34197, inner: 34197, proto: "UDP", router: true }], uptime: "5 h 12 min", version: "2.0.28", update: "" },
      { id: "s3", name: "Vikings", game: "valheim", status: "crashed", players: 0, max: 10, cpu: 0, disk: 3.4, diskLimit: 10, mem: 0, memLimit: 4, cpuLimit: 2, ports: [{ use: "Game", port: 2456, inner: 2456, proto: "UDP", router: true }, { use: "Server list", port: 2457, inner: 2457, proto: "UDP", router: true }], uptime: "", version: "0.219", update: "", crash: "Exit code 137: the server used more memory than its limit of 4 GB." },
      { id: "s4", name: "Terraria with friends", game: "terraria", status: "installing", step: 2, progress: 62, players: 0, max: 16, cpu: 0, disk: 0.2, diskLimit: 2, mem: 0, memLimit: 1, cpuLimit: 1, ports: [{ use: "Game", port: 7777, inner: 7777, proto: "TCP", router: true }], uptime: "", version: "", update: "" },
      { id: "s5", name: "Creative test", game: "minecraft", status: "stopped", players: 0, max: 20, cpu: 0, disk: 1.2, diskLimit: 10, mem: 0, memLimit: 2, cpuLimit: 1, ports: [{ use: "Game", port: 25565, inner: 25565, proto: "TCP", router: true }], uptime: "", version: "1.21.4", update: "" },
      { id: "s6", name: "Outpost", game: "mindustry", status: "stopped", players: 0, max: 15, cpu: 0, disk: 0.4, diskLimit: 5, mem: 0, memLimit: 1, cpuLimit: 1, ports: [{ use: "Game", port: 6567, inner: 6567, proto: "TCP", router: true }, { use: "Game", port: 6567, inner: 6567, proto: "UDP", router: true }], uptime: "", version: "149", update: "" }
    ],
    lines: [
      "[12:02:11] [Server thread/INFO]: Starting minecraft server version 1.21.3",
      "[12:02:11] [Server thread/INFO]: Loading properties",
      "[12:02:12] [Server thread/INFO]: Default game type: SURVIVAL",
      ESC + "33m[12:02:12] [Server thread/WARN]: The view distance is 16, this may be slow on this machine" + ESC + "0m",
      "[12:02:13] [Server thread/INFO]: Preparing level \"world\"",
      "[12:02:19] [Worker-Main-2/INFO]: Preparing spawn area: 47%",
      "[12:02:24] [Worker-Main-2/INFO]: Preparing spawn area: 93%",
      ESC + "32m[12:02:26] [Server thread/INFO]: Done (14.302s)! For help, type \"help\"" + ESC + "0m",
      "[12:05:40] [Server thread/INFO]: Alex joined the game",
      "[12:05:58] [Server thread/INFO]: Sam_84 joined the game",
      "[12:06:12] [Server thread/INFO]: <Sam_84> <img src=x onerror=alert(1)> this must stay text",
      ESC + "31m[12:07:01] [Server thread/ERROR]: Could not save chunk 12,-4, retrying" + ESC + "0m",
      ESC + "36m[12:07:02] [Server thread/INFO]: Saved the game" + ESC + "0m",
      "[12:09:33] [Server thread/INFO]: Robin joined the game"
    ],
    installLines: ["Downloading the server image", "Creating the folder of the server", "+ mkdir -p /mnt/server", "+ curl -sSL -o server.zip [official download page]", "  % Total    % Received", " 62 41.2M   62 25.5M    0     0  4211k      0"],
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
    lists: { whitelist: ["Alex", "Sam_84", "Robin", "Charlie"], ops: ["Alex"], bans: ["griefer_01"] },
    egg: {
      name: "Example Game Server", author: "unknown@example.com", image: "ghcr.io/example/yolks:debian",
      start: "./server -port {{SERVER_PORT}} -name \"{{SERVER_NAME}}\" -maxplayers {{MAX_PLAYERS}}",
      ports: ["27015 UDP (game)", "27015 TCP (remote console)"],
      vars: [["SERVER_NAME", "My server"], ["MAX_PLAYERS", "16"], ["DOWNLOAD_URL", "https://example.com/files/server-linux.tar.gz"]],
      script: "#!/bin/bash\n# Installation script\nset -e\napt-get update\napt-get install -y curl tar\n\nmkdir -p /mnt/server\ncd /mnt/server\n\necho \"Downloading the server\"\ncurl -sSL \"${DOWNLOAD_URL}\" -o server.tar.gz\ntar -xzf server.tar.gz\nrm server.tar.gz\nchmod +x ./server\n\n# The next line holds a hidden character\necho \"done\u202e\"\n"
    }
  };
  if (demo("long")) {
    MOCK.lines.push("[12:10:00] [Server thread/INFO]: " + new Array(2000 - 33).join("x"));
    MOCK.files[""].splice(2, 0, { name: "a-very-long-folder-name-that-a-mod-created-without-any-space-in-it-at-all", dir: true, date: "Today 12:07" });
    MOCK.files["a-very-long-folder-name-that-a-mod-created-without-any-space-in-it-at-all"] = [{ name: "another-very-long-folder-name-inside-the-first-one-for-the-path-test", dir: true, date: "Today" }];
    MOCK.files["a-very-long-folder-name-that-a-mod-created-without-any-space-in-it-at-all/another-very-long-folder-name-inside-the-first-one-for-the-path-test"] = [{ name: "configuration-of-the-mod-with-a-name-that-never-ends-version-1.21.4-final-final-2.properties", size: "3 KB", date: "Today" }];
    MOCK.online.push({ name: "A_player_name_that_is_far_too_long_for_a_game", since: "1 min", op: false });
  }
  if (demo("many")) for (var n = 7; n < 40; n++) MOCK.servers.push(Object.assign({}, MOCK.servers[5], { id: "s" + n, name: "Server number " + n }));

  // ---------- api: each function becomes one fetch (relative URL) ----------
  function wait(value, ms) { return new Promise(function (ok) { setTimeout(function () { ok(value); }, ms || 120); }); }
  function fail(message) { return wait().then(function () { throw new Error(message); }); }
  var api = {
    state: function () {                                 // GET api/state
      if (demo("loading")) return new Promise(function () {});
      if (demo("error")) return fail("The app did not answer.");
      return wait({ info: MOCK.info, rights: MOCK.rights, servers: MOCK.servers, games: MOCK.games });
    },
    power: function (id, action) {                       // POST api/servers/<id>/power
      var s = server(id);
      if (action === "kill") { s.status = "stopped"; return wait(); }
      s.status = action === "stop" ? "stopping" : "starting";
      setTimeout(function () {
        if (action === "stop") { s.status = "stopped"; s.players = s.cpu = s.mem = 0; s.uptime = ""; }
        else { s.status = "running"; s.cpu = 0.4; s.mem = s.memLimit * 0.4; s.uptime = "1 min"; }
        render();
      }, 1800);
      return wait();
    },
    lines: function (s) { return s.status === "installing" ? MOCK.installLines : s.version === "" ? [] : MOCK.lines; }, // stream
    command: function (id, text) { MOCK.lines.push("> " + text, "[12:10:04] [Server thread/INFO]: Unknown or incomplete command"); return wait(); },
    files: function (id, path) { return demo("fileserror") ? fail("The folder could not be read.") : wait(MOCK.files[path] || []); },
    file: function (id, path) { return wait(/server\.properties$/.test(path) ? properties() : "# " + path + "\n"); },
    saveFile: function () { return wait(); },
    create: function (body) {                            // POST api/servers
      var s = { id: "s" + (MOCK.servers.length + 50), name: body.name, game: body.game, status: "installing", step: 0, progress: 4, players: 0, max: 20, cpu: 0, mem: 0, memLimit: body.mem, cpuLimit: body.cpu, disk: 0, diskLimit: body.disk, ports: body.ports, uptime: "", version: "", update: "" };
      MOCK.servers.push(s); return wait(s);
    },
    remove: function (id) { MOCK.servers.splice(MOCK.servers.indexOf(server(id)), 1); return wait(); },
    readEgg: function () { return demo("badegg") ? fail("This file is not a Pterodactyl egg.") : wait(MOCK.egg); } // POST api/import/read, runs nothing
  };
  function properties() {
    return "# Minecraft server properties\n" + MOCK.config.map(function (g) {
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
    mindustry: "M12 3l8 4.5v9L12 21l-8-4.500v-9zM12 9v6", custom: "M4 8l8-4 8 4v8l-8 4-8-4zM9 12h6"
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
  function game(id) { return MOCK.games.filter(function (g) { return g.id === id; })[0] || { id: "custom", name: "Custom server", mem: 2, memMin: 0.5, cpu: 1, disk: 10, diskMin: 1 }; }
  function server(id) { return MOCK.servers.filter(function (s) { return s.id === id; })[0]; }
  function can(right) { return data.rights.indexOf(right) >= 0; }
  function owner(port, proto, except) {
    return MOCK.servers.filter(function (s) {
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
  var data = null, loadError = "", route = [], live = [];
  var drafts = {}; // what is typed and not saved: survives a new render
  var ui = { path: "", file: null, list: "whitelist", cfg: "form", history: [], egg: null, importError: "" };
  function draft(key) { return drafts[key] || (drafts[key] = {}); }

  // ---------- Components ----------
  function btn(id, label, ic, fn, cls, attrs) { // a missing right gives null: no hole, the rows are flex
    return h("button.btn" + (cls || "") + "#" + id, Object.assign({ type: "button", onclick: function (e) { if (this.getAttribute("aria-disabled") !== "true") fn(e); } }, attrs), ic && icon(ic), h("span", null, label));
  }
  function iconBtn(id, label, ic, fn, cls, attrs) {
    return btn(id, label, ic, fn, ".icon" + (cls || ""), Object.assign({ title: label }, attrs));
  }
  var STATUS = { running: "Running", stopped: "Stopped", starting: "Starting", stopping: "Stopping", installing: "Installing", crashed: "Crashed", unknown: "Unknown" };
  function stateOf(s) { return data.info.runtime.ok ? s.status : "unknown"; }
  function stateText(s) { var st = stateOf(s); return STATUS[st] + (st === "installing" ? " " + s.progress + "%" : ""); }
  function stateChip(s) {
    return h("span.chip.state", { "data-status": stateOf(s) }, h("i"), stateText(s));
  }
  function tile(id) { // the name is always written next to it, so the picture has an empty alt
    var g = game(id);
    return h("span.tile", { "data-game": g.logo ? null : g.id }, g.logo ? h("img", { src: g.logo, alt: "" }) : icon(id));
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
    return !r.ok && notice("bad", "Server runtime unavailable", r.cause + " " + r.action + " Your servers and their files are safe.",
      btn("runtime-check", "Check again", "restart", function () { say("Still unavailable."); }));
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
  function spark(values) { // the viewBox is stretched by CSS: right at every size, without a redraw
    var d = values.map(function (v, i) { return (i ? "L" : "M") + i * 100 / (values.length - 1) + " " + (40 - v * 0.38); }).join("");
    return svg("svg", { viewBox: "0 0 100 40", preserveAspectRatio: "none", "class": "spark", "aria-hidden": "true" }, svg("path", { d: d }));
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
        if (v > i.memFree) return ["warn", "Only " + gb(i.memFree) + " is free now. The NAS can become slow."];
        return ["", (used == null ? "Advised: " + gb(g.mem) + ". " : "") + gb(i.memFree) + " free of " + gb(i.memTotal) + "."];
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
  function use(value, limit, unit, label) { return [h("span", null, value, h("small", null, h("span.of", null, " of "), h("span.sl", null, "/"), limit + unit)), h("progress", { value: parseFloat(value), max: limit, "aria-label": label, "data-tone": parseFloat(value) >= limit * 0.9 ? "warn" : null })]; }
  function cores(s) { return s.cpu.toFixed(1); }
  function usage(s) {
    var on = s.status === "running", cpu = h("dd"), box;
    function show() { cpu.replaceChildren.apply(cpu, use(on ? cores(s) : "0", s.cpuLimit, " cores", "CPU used")); }
    show(); if (on) live.push(show);
    box = h("dl.usage", { "aria-label": "Use of the limits" }, h("div", null, h("dt", null, "CPU"), cpu),
      h("div", null, h("dt", null, "Memory"), h("dd", null, use(on ? +s.mem.toFixed(1) : "0", s.memLimit, " GB", "Memory used"))),
      h("div", null, h("dt", null, "Disk"), h("dd", null, use(s.disk, s.diskLimit, " GB", "Disk used"))));
    return box;
  }

  // ---------- Power ----------
  function power(s, action) {
    function run() { api.power(s.id, action); say({ start: "Starting ", stop: "Stopping ", restart: "Restarting ", kill: "Forced to stop: " }[action] + nameOf(s)); render(); }
    if (action === "kill") return dialog({ title: "Force this server to stop?", body: h("p", null, "The game does not get the time to save. What happened since the last save is lost."), label: "Force stop", danger: true, ok: run });
    if (action !== "start" && s.players) return dialog({
      title: (action === "stop" ? "Stop " : "Restart ") + nameOf(s) + "?", body: h("p", null, s.players + (s.players > 1 ? " players are" : " player is") + " connected and will be disconnected. The game saves first."),
      label: action === "stop" ? "Stop server" : "Restart server", danger: true, ok: run });
    run();
  }
  function powerButtons(s, make, where) {
    if (!can("power")) return null;
    var st = s.status, off = { "aria-disabled": data.info.runtime.ok ? null : "true" }, p = where + "-" + s.id;
    function of(label) { return where === "row" ? label + " " + nameOf(s) : label; }
    if (st === "running") return [make(p + "-restart", of("Restart"), "restart", function () { power(s, "restart"); }, "", off), make(p + "-power", of("Stop"), "stop", function () { power(s, "stop"); }, "", off)];
    if (st === "stopping") return make(p + "-kill", of("Force stop"), "stop", function () { power(s, "kill"); }, ".danger", off);
    if (st === "stopped" || st === "crashed") return make(p + "-power", of("Start"), "play", function () { power(s, "start"); }, ".primary", off);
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
        h("td.c-players" + (on ? "" : ".none"), { role: "cell" }, h("span.unit", null, "Players "), s.players + "/" + s.max),
        h("td.c-ports", { role: "cell" }, h("span.unit", null, s.ports.length > 1 ? "Ports " : "Port "), s.ports.map(function (p) { return h("span.port", null, p.port, h("small", null, " " + p.proto)); })),
        h("td.c-load.c-cpu" + (on ? "" : ".none"), { role: "cell" }, h("span.unit", null, "CPU "), cpu),
        h("td.c-load.c-mem" + (on ? "" : ".none"), { role: "cell" }, h("span.unit", null, "Memory "), h("div", null, use(on ? +s.mem.toFixed(1) : 0, s.memLimit, " GB", "Memory used"))),
        h("td.c-load.c-disk", { role: "cell" }, h("span.unit", null, "Disk "), h("div", null, use(s.disk, s.diskLimit, " GB", "Disk used"))),
        h("td.c-act", { role: "cell" }, h("div.acts", null, powerButtons(s, iconBtn, "row"))));
    });
    return [head, h("div.content", null, runtimeNotice(),
      h("dl.card.strip", null, fact("Running", up.length + " of " + list.length), fact("Players", sum("players")), fact("CPU used", sum("cpu").toFixed(1) + " of " + i.cores + " cores", sum("cpu"), i.cores), fact("Memory used", gb(sum("mem")) + " of " + gb(i.memTotal), sum("mem"), i.memTotal)),
      h("div.overview", null,
        h("section.card.frame", { "data-scroll": "servers", tabindex: "0", "aria-label": "List of servers" }, h("table.tbl.t-servers", { role: "table" },
          h("thead", { role: "rowgroup" }, h("tr", { role: "row" }, ["Server", "State", "Players", "Ports", "CPU cores", "Memory", "Disk", "Actions"].map(function (t, n) { return h("th" + (n === 7 ? ".c-act" : ""), { role: "columnheader" }, t); }))),
          h("tbody", { role: "rowgroup" }, rows))),
        nasTrend(),
        h("aside.wide", { "aria-label": "This NAS" },
          card("This NAS", null, h("dl.pairs", null, pair("Address", i.address), pair("Processor", i.arch + ", " + i.cores + " cores"), pair("Memory free", gb(i.memFree)), pair("Storage free", gb(i.diskFree)), pair("Runtime", i.runtime.ok ? i.runtime.name : "Unavailable"))),
          portsCard())))];
  }
  function nasTrend() {
    var up = data.servers.filter(function (s) { return s.status === "running"; }), i = data.info;
    function sum(k) { return up.reduce(function (t, s) { return t + s[k]; }, 0); }
    return trendCard("Last hour", trend("CPU, last hour", sum("cpu").toFixed(1) + " cores now", i.cores + " cores", [30, 34, 28, 41, 52, 47, 38, 36, 44, 40, 39, 42]), trend("Memory, last hour", gb(sum("mem")) + " now", gb(i.memTotal), [18, 18, 19, 21, 24, 24, 25, 25, 26, 25, 26, 26]));
  }
  function trendCard(label) { return h("section.card.trend", { "aria-label": label }, Array.prototype.slice.call(arguments, 1)); }
  function trend(title, now, max, values, from) { return h("div", null, h("div.spread", null, h("h2", null, title), h("span.help.num", null, now)), h("div.plot", null, h("span.help", null, max), spark(values)), h("div.spread.help", null, h("span", null, from || "1 hour ago"), h("span", null, "Now"))); }
  function pair(k, v) { return h("div", null, h("dt", null, k), h("dd", null, v)); }

  function pageAdd() {
    var arch = data.info.arch;
    function runs(g) { return g.arch.indexOf(arch) >= 0; }
    var list = MOCK.games.filter(runs).concat(MOCK.games.filter(function (g) { return !runs(g); })); // those that cannot run come last
    function one(id, name, tags, action, off) { return h("li.card.game", { "data-off": off ? "true" : null }, tile(id), h("div.gametext", null, h("h2", null, name), tags.length > 0 && h("div.chips", null, tags.map(function (a) { return h("span.chip", null, a); })), off && h("p.reason", null, "Does not run on this NAS")), action); }
    var other = one("custom", "Another game", [], h("a.btn#set-import", { href: "#/add/import", "aria-label": "Import another game" }, "Import"));
    var cards = list.map(function (g) { return one(g.id, g.name, g.arch, runs(g) && h("a.btn#set-" + g.id, { href: "#/add/" + g.id, "aria-label": "Set up " + g.name }, "Set up"), !runs(g)); });
    cards.push(other);
    return [top("Add server", null, ["#/servers", "Back to servers"]), h("div.content", null, runtimeNotice(), h("div.stack2.always.choose", null, h("ul.catalog", null, cards),
      more(steps("How it works", ["Choose a game, a name and the resources to give.", "The app downloads the game and installs it. You can follow it in the console.", "Start the server and share its address."]), limitsCard(), portsCard()), nasTrend()))];
  }
  function pageForm(g) {
    var d = draft("add-" + g.id), wanted = demo("conflict") ? g.port : freePort(g.port, g.proto), user = owner(g.port, g.proto);
    if (!("port" in d)) d.port = wanted;
    var res = resources(d, g, g, "f"), msg = h("div#port-msg", { "aria-live": "polite" }), nameError = h("span.error#name-error");
    var name = h("input.input#f-name", { type: "text", maxlength: 80, value: d.name || "", placeholder: g.name + " server", "aria-describedby": "name-error", autocomplete: "off", oninput: function () { d.name = this.value; nameError.textContent = ""; } });
    var port = h("input.input#f-port", { type: "number", min: 1024, max: 65535, value: d.port, "aria-describedby": "port-msg", oninput: function () { d.port = +this.value; check(); } });
    function check() {
      var by = owner(d.port, g.proto), bad = !(d.port >= 1024 && d.port <= 65535);
      port.setAttribute("aria-invalid", String(!!by || bad));
      msg.replaceChildren();
      if (bad) add(msg, h("span.error", null, "Choose a port between 1024 and 65535."));
      else if (by) add(msg, [h("span.error", null, d.port + " " + g.proto + " is already used by " + nameOf(by) + "."), btn("port-fix", "Use " + freePort(d.port, g.proto), null, function () { d.port = freePort(d.port, g.proto); port.value = d.port; check(); port.focus(); }, ".sm")]);
      else add(msg, h("span.help", null, user && d.port !== g.port ? g.port + " is used by " + nameOf(user) + ", so " + d.port + " is proposed." : "This port is free."));
      return !by && !bad;
    }
    check();
    function create() {
      api.create({ name: d.name.trim(), game: g.id, cpu: d.cpu, mem: d.mem, disk: d.disk, ports: [{ use: "Game", port: d.port, inner: g.port, proto: g.proto, router: true }] }).then(function (s) { delete drafts["add-" + g.id]; go("#/server/" + s.id + "/console"); });
    }
    return [top("New " + g.name + " server", null, ["#/add", "Back to the games"], tile(g.id)), h("div.content", null, runtimeNotice(),
      h("div.stack2", null, h("form.two.fill", { novalidate: true, onsubmit: function (e) {
        e.preventDefault();
        if (!name.value.trim()) { nameError.textContent = "Give the server a name."; name.focus(); return; }
        if (visible(name.value) !== name.value) { nameError.textContent = "This name holds a hidden character. Delete it and type it again."; name.focus(); return; }
        if (!res.check()) return;
        if (!check()) { port.focus(); return; }
        if (!data.info.runtime.ok) { say("The server runtime is unavailable."); return; }
        if (g.licence) eula(create); else create();
      } },
        h("section.card.frame", { "data-scroll": "form" }, h("div.cardhead", null, h("h2", null, "Server")), h("div.fields", null,
          h("label.field.full", { "for": "f-name" }, h("span", null, "Server name"), name, nameError),
          (MOCK.vars[g.id] || MOCK.vars.other).map(function (f) { return field(d, f, "f"); }))),
        h("section.card.frame", { "data-scroll": "form2" }, h("div.cardhead", null, h("h2", null, "Resources")), res.node, h("div.fields.one", null,
          h("label.field", { "for": "f-port" }, h("span", null, "Port, " + g.proto), port), msg),
          h("div.bar", null, (g.licence || g.steam) && h("p.help", null, g.licence ? "Next: the Minecraft licence, for you to read and accept." : g.steam), h("button.btn.primary#f-install", { type: "submit" }, g.licence ? "Continue" : "Install server")))),
      more(steps("What happens next", ["The app downloads " + g.name + " and installs it. This can take a few minutes.", "Follow the installation in the console. You can close the window.", "Start the server. The address to join is next to the console.", "For friends outside your home, open the port on your router. The Ports tab says how."]), limitsCard(), portsCard())))];
  }
  function eula(ok) {
    dialog({ title: "Minecraft End User Licence Agreement",
      body: [h("p", null, "Mojang requires you to accept its licence before a Minecraft server can run. This app cannot accept it for you."), h("p", null, h("a", { href: "https://aka.ms/MinecraftEULA", target: "_blank", rel: "noopener noreferrer" }, "Read the licence (aka.ms/MinecraftEULA, opens a new window)"))],
      check: "I have read the Minecraft End User Licence Agreement and I accept it.", checkError: "Tick the box to accept the licence, or cancel.", label: "Accept and install", ok: ok });
  }
  function pageImport() {
    var d = draft("import"), file = h("input.sr#egg-file", { type: "file", accept: ".json,application/json", tabindex: "-1", onchange: read });
    function read() { ui.importError = ""; api.readEgg().then(function (egg) { ui.egg = egg; go("#/add/import/review"); }, function (e) { ui.importError = e.message; render(); }); }
    return [top("Import", null, ["#/add", "Back to the games"], tile("custom")), h("div.content", null, runtimeNotice(), ui.importError && notice("bad", "Import failed", ui.importError + " Nothing was installed."),
      h("div.stack2", null, h("div.two", null,
        card("Pterodactyl egg", null, h("p", null, "An egg is a JSON file that describes how to install and start a game server. Reading it runs nothing: you review it first."),
          h("div.fields.one", null, h("div.field", null, h("span", null, "From a file"), btn("egg-pick", "Choose a file", "upload", function () { file.click(); }), file),
            h("form.field", { onsubmit: function (e) { e.preventDefault(); if (d.url) read(); else say("Paste an address first."); } }, h("label", { "for": "i-url" }, "Or from an address"), h("div.join", null, h("input.input#i-url", { type: "url", value: d.url || "", placeholder: "https://", oninput: function () { d.url = this.value; } }), h("button.btn#egg-read", { type: "submit" }, "Read"))))),
        card("Custom server", null, h("p", null, "For a server that is already packaged as a container image."), h("div.fields.one", null,
          field(d, { id: "image", label: "Image", type: "text", value: "", placeholder: "docker.io/author/image:tag" }, "i"), field(d, { id: "start", label: "Start command", type: "text", value: "", help: "Optional. Empty: the command of the image." }, "i"), field(d, { id: "ports", label: "Ports", type: "text", value: "", placeholder: "27015/udp, 27015/tcp" }, "i")),
          h("div.bar", null, btn("custom-review", "Review", null, function () {
            if (!d.image) { say("Give the image of the server first."); document.getElementById("i-image").focus(); return; }
            ui.egg = { name: "Custom server", author: "", image: d.image, start: d.start || "(command of the image)", ports: (d.ports || "None").split(","), vars: [], script: "" }; go("#/add/import/review");
          })))),
        more(steps("Before you import", ["Get the egg from the site of its author, not from a copy.", "On the next page, read the image, the command and the script.", "Nothing is installed until you accept there."]), limitsCard(), portsCard())))];
  }
  function pageReview() {
    var e = ui.egg || MOCK.egg, d = draft("review"), res = resources(d, game("custom"), game("custom"), "r"), check = h("input#r-check", { type: "checkbox" }), error = h("span.error", { role: "alert" });
    return [top("Review before installing", null, ["#/add/import", "Back to import"]), h("div.content", null, runtimeNotice(),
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
        delete drafts.review;
        api.create({ name: visible(e.name).slice(0, 80), game: "custom", cpu: d.cpu, mem: d.mem, disk: d.disk, ports: [{ use: "Game", port: freePort(27015, "UDP"), inner: 27015, proto: "UDP", router: true }] }).then(function (s) { go("#/server/" + s.id + "/console"); });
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
    return [top(nameOf(s), [stateChip(s), h("div.acts", null, powerButtons(s, btn, "top"))], ["#/servers", "Back to servers"], tile(s.game)), h("div.tabrow", null, bar, usage(s)), panel];
  }

  function tabConsole(s) {
    var st = stateOf(s), log = h("div.log#log", { role: "log", "aria-live": "polite", "aria-relevant": "additions", "aria-label": "Console output", tabindex: "0", "data-scroll": "log-" + s.id }), shown = 0, follow = true;
    var jump = btn("jump", "Latest", null, function () { log.scrollTop = log.scrollHeight; log.focus(); }, ".sm.jump", { hidden: true });
    log.addEventListener("scroll", function () { follow = log.scrollHeight - log.scrollTop - log.clientHeight < 30; jump.hidden = follow; });
    function feed() {
      var all = api.lines(s);
      for (; shown < all.length; shown++) log.appendChild(h("div.ln", null, ansi(all[shown])));
      while (log.childElementCount > 1000) log.firstElementChild.remove();
      if (follow) log.scrollTop = log.scrollHeight;
    }
    if (window.ResizeObserver) new ResizeObserver(function () { if (follow) log.scrollTop = log.scrollHeight; }).observe(log);
    feed(); live.push(feed); after.push(function () { log.scrollTop = log.scrollHeight; });
    var past = ui.history.length;
    var input = h("input.input.mono#cmd", { type: "text", "aria-label": "Command", placeholder: st === "running" ? "Type a command" : "Not running", disabled: st !== "running", value: draft("cmd-" + s.id).text || "", oninput: function () { draft("cmd-" + s.id).text = this.value; }, autocomplete: "off", autocapitalize: "off", spellcheck: "false", enterkeyhint: "send", onkeydown: function (e) {
      if (e.key !== "ArrowUp" && e.key !== "ArrowDown") return;
      e.preventDefault(); past = Math.max(0, Math.min(ui.history.length, past + (e.key === "ArrowUp" ? -1 : 1))); this.value = ui.history[past] || "";
    } });
    var top = null, STEPS = ["Download the image", "Create the folder", "Run the installation", "First check"];
    if (st === "installing") top = h("section.card.install", { "aria-label": "Installation" }, h("div.spread", null, h("b", null, STEPS[s.step] + " (step " + (s.step + 1) + " of " + STEPS.length + ")"), h("span.num", null, s.progress + "%")), h("progress", { value: s.progress, max: 100, "aria-label": "Installation progress" }), h("p.help", null, "You can close this window. The installation continues on the NAS."));
    if (st === "crashed") top = notice("bad", "The server stopped unexpectedly", s.crash, can("admin") && h("a.btn#raise", { href: "#/server/" + s.id + "/settings" }, "Change the limits"));
    if (st === "stopping") top = notice("info", "Saving and stopping", "This can take up to a minute.");
    if (st === "starting") top = notice("info", "Starting", "Players can join when the state is Running.");
    var on = st === "running", address = data.info.address + ":" + s.ports[0].port;
    var cpu = h("dd.num", null, on ? cores(s) + " of " + s.cpuLimit + " cores" : "Not running");
    if (on) live.push(function () { cpu.textContent = cores(s) + " of " + s.cpuLimit + " cores"; });
    var full = s.disk >= s.diskLimit * 0.9 && notice("warn", "Storage is almost full", gb(s.disk) + " used of " + gb(s.diskLimit) + ". " + DISK[data.info.diskMode], can("admin") && h("a.btn#more-disk", { href: "#/server/" + s.id + "/settings" }, "Change the limits"));
    return [top, full, h("div.consolepage", null,
      h("section.card.term", null, h("div.logwrap", null, log.childElementCount ? null : h("p.nolines", null, "No output yet."), log, jump),
        can("console") ? h("form.cmd", { onsubmit: function (e) {
          e.preventDefault(); var v = input.value.trim(); if (!v) return;
          ui.history.push(v); past = ui.history.length; input.value = draft("cmd-" + s.id).text = ""; follow = true; api.command(s.id, v).then(feed); feed();
        } }, input, h("button.btn.primary#send", { type: "submit", disabled: !on }, "Send")) : h("p.cmd.help", null, "You can read this console, not send commands.")),
      h("aside.card.stats", { "aria-label": "Activity" },
        h("div.addr", null, h("span.lbl", null, "Address to join"), h("div.join", null, h("code", null, address), iconBtn("copy-addr", "Copy the address", "copy", function () { copy(address); }))),
        h("dl", null, h("div.graph", null, h("dt", null, "CPU"), cpu, on && spark([20, 24, 22, 40, 35, 28, 24, 30, 26, 22, 25, 23])),
          h("div.graph", null, h("dt", null, "Memory"), h("dd.num", null, on ? gb(s.mem) + " of " + gb(s.memLimit) : "Limit " + gb(s.memLimit)), on && spark([50, 52, 55, 60, 61, 66, 68, 70, 71, 72, 72, 73])),
          h("div", null, h("dt", null, "Players"), h("dd.num", null, s.players + " of " + s.max)), h("div", null, h("dt", null, "Running for"), h("dd", null, s.uptime || "Not running")))))];
  }

  function tabFiles(s) {
    var path = ui.path, parts = path ? path.split("/") : [], list = h("tbody", { role: "rowgroup" }), box = h("div.frame#files-box", { "data-scroll": "files" + path, tabindex: "0", "aria-label": "Files" }, h("p.pad", { role: "status" }, "Loading the folder…"));
    function open(p) { ui.path = p; ui.file = null; render("files-box", "file-0"); }
    function full(name) { return (path ? path + "/" : "") + name; }
    api.files(s.id, path).then(function (files) {
      if (!files.length) return box.replaceChildren(h("div.empty", null, h("p", null, "This folder is empty.")));
      files.forEach(function (f, i) {
        var edit = function () { ui.file = full(f.name); render("ed-close", "ed-text"); };
        list.appendChild(h("tr", { role: "row", "aria-current": ui.file === full(f.name) ? "true" : null },
          h("td.c-name", { role: "cell" }, h("div.fname", null, icon(f.dir ? "folder" : "file"), f.dir || !f.binary ? h("button.link#file-" + i, { type: "button", onclick: function () { if (f.dir) open(full(f.name)); else edit(); } }, visible(f.name)) : h("span", null, visible(f.name)))),
          h("td.c-size", { role: "cell" }, f.dir ? "Folder" : f.size), h("td.c-date", { role: "cell" }, f.date),
          h("td.c-act", { role: "cell" }, h("div.acts", null, !f.dir && !f.binary && iconBtn("edit-" + i, "Edit " + f.name, "edit", edit), iconBtn("down-" + i, "Download " + f.name + (f.dir ? " as a ZIP file" : ""), "download", function () { say("Downloading " + f.name); })))));
      });
      box.replaceChildren(h("table.tbl.t-files", { role: "table" }, h("thead", { role: "rowgroup" }, h("tr", { role: "row" }, ["Name", "Size", "Changed", "Actions"].map(function (t, n) { return h("th" + (n === 3 ? ".c-act" : ""), { role: "columnheader" }, t); }))), list)); refocus();
    }, function (e) { box.replaceChildren(h("div.pad", { role: "alert" }, h("p", null, e.message), btn("files-retry", "Try again", "restart", function () { render(); }))); });
    var pick = h("input.sr", { type: "file", multiple: true, tabindex: "-1", onchange: function () {
      Array.prototype.forEach.call(this.files, function (f) { (MOCK.files[path] = MOCK.files[path] || []).push({ name: f.name, size: Math.ceil(f.size / 1024) + " KB", date: "Now" }); }); say("Upload finished."); render();
    } });
    return h("div.files", { "data-open": ui.file ? "true" : null },
      h("section.card.browser", null, h("div.filebar", null, h("nav.crumbs", { "aria-label": "Folder" }, h("ol", null, h("li", null, crumb("Server folder", "", 0)), parts.map(function (p, i) { return h("li", null, crumb(p, parts.slice(0, i + 1).join("/"), i + 1)); }))), btn("upload", "Upload", "upload", function () { pick.click(); }), pick), box),
      ui.file ? editor(s, ui.file) : h("section.card.pick", null, h("p", null, "Choose a text file to edit it here.")));
    function crumb(label, p, i) { return i === parts.length ? h("span", { "aria-current": "page" }, visible(label)) : h("button.link#crumb-" + i, { type: "button", onclick: function () { open(p); } }, visible(label)); }
  }
  function editor(s, path) {
    var d = draft("file-" + s.id + path), text = h("textarea.code#ed-text", { "aria-label": "Content of the file", wrap: "off", spellcheck: "false", autocapitalize: "off", oninput: function () { d.text = this.value; state.textContent = "Not saved"; } });
    var state = h("span.help#ed-state", { "aria-live": "polite" }, "text" in d ? "Not saved" : "");
    if ("text" in d) text.value = d.text; else { text.disabled = true; api.file(s.id, path).then(function (t) { text.value = t; text.disabled = false; refocus(); }); }
    function close() { delete drafts["file-" + s.id + path]; ui.file = null; render("files-box", "file-0"); }
    return h("section.card.editor", { "aria-label": "Editor" }, h("div.filebar", null, btn("ed-close", "Close the file", "back", function () {
      if ("text" in d) dialog({ title: "Close without saving?", body: h("p", null, "The changes to this file are lost."), label: "Close without saving", danger: true, ok: close }); else close();
    }, ".icon"), h("code.path", null, visible(path)), state, btn("ed-save", "Save", null, function () { api.saveFile(s.id, path, text.value).then(function () { delete d.text; state.textContent = "Saved"; say("File saved."); }); }, ".primary")), text);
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
      h("div.card.consent", null, state, h("div.acts", null, btn("cfg-discard", "Discard", null, function () { done(false); }, ".onlydirty"), btn("cfg-save", "Save", null, function () { if (dirtyForm || dirtyRaw) done(true); else say("Nothing to save."); }, ".primary"))));
    mark(dirtyForm ? "form" : dirtyRaw ? "raw" : "");
    return box;
  }

  function tabPorts(s) {
    var edit = can("admin");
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
            h("td.c-proto", { role: "cell" }, h("span.chip", null, p.proto)), h("td.c-inner.num", { role: "cell" }, h("span.unit", null, "Inside: "), p.inner), h("td.c-ok", { role: "cell" }, h("span.chip", { "data-tone": bad ? "warn" : "ok" }, bad ? "Conflict" : "Free")));
        }))), h("p.help.pad", null, edit ? "A changed port applies at the next start." : "Only an administrator can change the ports.")),
      card("Ports to open on your router", null, h("p", null, "Only for friends outside your home. On your router, forward each of these ports to this NAS."),
        h("ul.plain", null, s.ports.map(function (p, i) {
          var bad = clash(s, i);
          return p.router && h("li", null, h("span.grow", null, h("b.num", null, p.port + " " + p.proto), h("span.help.blk", null, bad && bad.twin ? "Used twice. Fix the conflict before you open it." : "to " + data.info.address + ", port " + p.port)), !(bad && bad.twin) && iconBtn("copy-" + i, "Copy port " + p.port, "copy", function () { copy(String(p.port)); }));
        })),
        s.ports.some(function (p, i) { return !p.router && !(clash(s, i) || {}).twin; }) && h("p.help", null, "Do not open: " + s.ports.filter(function (p, i) { return !p.router && !(clash(s, i) || {}).twin; }).map(function (p) { return p.port + " " + p.proto + " (" + p.use.toLowerCase() + ")"; }).join(", ") + "."))),
      more(steps("Open a port on your router", ["Open the page of your router and find Port forwarding, or NAT.", "Add a rule to " + data.info.address + ", with the same port outside and inside, and the protocol shown here.", "Give your friends the public address of your router and the port."]),
        steps("Friends cannot join?", ["Check that the state of the server is Running.", "Check the protocol of the rule. TCP and UDP are two different rules.", "Some providers share one public address between homes (CGNAT). Ask yours for a public address."]), portsCard()))];
  }

  function tabPlayers(s) {
    if (s.game !== "minecraft") return h("div.stack2", null, h("div.two", null, h("div.card.void", null, h("div.empty", null, h("h2", null, "Not supported by this game"), h("p", null, game(s.game).name + " does not let this app see or manage its players."), h("a.btn#to-console", { href: "#/server/" + s.id + "/console" }, "Open the console"))),
      steps("What you can do instead", ["Set a password to join, in Config, if the game has one.", "Use the commands of the game in the console, if it has any.", "Give the address only to people you know."])),
      more(steps("Let friends in", ["Start the server.", "Give them the address: " + data.info.address + ":" + s.ports[0].port + ".", "From outside your home, open the port on your router first."]), limitsCard(), portsCard()));
    var act = can("console"), on = s.status === "running", L = MOCK.lists, names = { whitelist: ["Whitelist", "Only these players can join, if Whitelist only is on in Config."], ops: ["Operators", "They can use every command of the game."], bans: ["Banned", "They cannot join until you remove them."] };
    function drop(list, name) { var i = list.indexOf(name); if (i >= 0) list.splice(i, 1); }
    function leave(p) { MOCK.online.splice(MOCK.online.indexOf(p), 1); }
    return h("div.stack2", null, h("div.two.players", null,
      h("section.card.frame#connected", { tabindex: "0", "aria-label": "Connected players" }, h("div.cardhead", null, h("h2", null, "Connected"), h("span.help", null, on ? MOCK.online.length + " of " + s.max : "")),
        !on ? h("p.pad", null, "Start the server to see who is connected.") : !MOCK.online.length ? h("p.pad", null, "Nobody is connected.") :
        h("ul.plain.people", null, MOCK.online.map(function (p, i) {
          return h("li", null, h("span.grow", null, h("b", null, visible(p.name)), h("span.help.blk", null, (p.op ? "Operator, c" : "C") + "onnected for " + p.since)), act && h("div.acts", null,
            btn("op-" + i, p.op ? "Remove operator" : "Make operator", null, function () { p.op = !p.op; drop(L.ops, p.name); if (p.op) L.ops.push(p.name); say(p.name + (p.op ? " is an operator." : " is no longer an operator.")); render(); }, ".sm"),
            btn("kick-" + i, "Kick", null, function () { dialog({ title: "Kick " + p.name + "?", body: h("p", null, "The player is disconnected and can join again."), label: "Kick", danger: true, ok: function () { leave(p); render("connected"); } }); }, ".sm"),
            btn("ban-" + i, "Ban", null, function () { dialog({ title: "Ban " + p.name + "?", body: h("p", null, "The player is disconnected and cannot join again until you remove the ban."), label: "Ban", danger: true, ok: function () { leave(p); L.bans.push(p.name); render("connected"); } }); }, ".sm.danger")));
        }))),
      h("div.plists", { "data-list": ui.list }, h("div.segrow", null, seg("list", "List", [["whitelist", "Whitelist"], ["ops", "Operators"], ["bans", "Banned"]], ui.list, function (v) { ui.list = v; render(); })), Object.keys(names).map(one))),
      more(steps("Keep strangers out", ["Add your friends to the whitelist.", "Turn on Whitelist only in Config, then restart the server.", "Ban a player who misbehaves: the ban also works without the whitelist."]),
        trendCard("Players today", trend("Players, last 24 hours", s.players + " now", String(s.max), [5, 0, 0, 0, 5, 10, 10, 5, 20, 30, 25, 15], "24 hours ago"))));
    function one(key) {
      var d = draft("player-" + key), list = L[key], id = "pl-" + key;
      var input = h("input.input#" + id, { type: "text", maxlength: 40, value: d.name || "", "aria-label": "Player to add, " + names[key][0], placeholder: "Player name", autocomplete: "off", oninput: function () { d.name = this.value; } });
      return h("section.card.frame", { "data-key": key }, h("div.cardhead", null, h("h2", null, names[key][0]), h("span.help", null, list.length)), h("p.help", null, names[key][1]),
        act && h("form.join.pad", { onsubmit: function (e) { e.preventDefault(); var v = input.value.trim(); if (v && list.indexOf(v) < 0) list.push(v); delete d.name; render(id); } }, input, h("button.btn#" + id + "-add", { type: "submit" }, "Add")),
        list.length ? h("ul.plain", null, list.map(function (n, i) { return h("li", null, h("b.grow", null, visible(n)), act && btn(id + "-rm-" + i, "Remove", null, function () { drop(list, n); say(n + " removed."); render(id); }, ".sm", { "aria-label": "Remove " + n })); })) : h("p.pad", null, "This list is empty."));
    }
  }

  function tabSettings(s) {
    var d = draft("set-" + s.id), res = resources(d, game(s.game), { cpu: s.cpuLimit, mem: s.memLimit, disk: s.diskLimit }, "s", s.disk);
    return h("div.settings", { "data-scroll": "settings" },
      card("Resources", null, res.node,
        h("div.bar", null, h("p.help", null, "Applies at the next restart."), btn("lim-save", "Save resources", null, function () { if (!res.check()) return; s.cpuLimit = d.cpu; s.memLimit = d.mem; s.diskLimit = d.disk; delete drafts["set-" + s.id]; say("Resources saved. They apply at the next restart."); render(); }, ".primary"))),
      card("Update", null, h("dl.pairs", null, pair("Installed", s.version || "Not yet"), pair("Available", s.update || "Up to date")), h("p.help", null, "The server stops during the update. Worlds and settings are kept."), h("div.bar", null, s.update ? btn("upd", "Update to " + s.update, null, function () {
        dialog({ title: "Update to " + s.update + "?", body: h("p", null, "A newer version can convert the world, and the old version cannot open it again. Download the world folder from Files first."), label: "Update", ok: function () { s.version = s.update; s.update = ""; say("Updated."); render("lim-save"); } });
      }) : h("p.help", null, "Nothing to do."))),
      h("section.card.extra", null, h("div.cardhead", null, h("h2", null, "About")), h("dl.pairs", null, pair("Game", game(s.game).name), pair("Address", data.info.address + ":" + s.ports[0].port), pair("Running for", s.uptime || "Not running"), pair("Storage used", gb(s.disk) + " of " + gb(s.diskLimit)))),
      card("Backups", h("span.chip", null, "Later"), h("p", null, "Automatic backups come in a later version. For now, download the world folder from Files, with the server stopped.")),
      h("section.card.dangerzone", null, h("div.cardhead", null, h("h2", null, "Delete this server")), h("p.name", null, nameOf(s)), h("p", null, "Deletes the world, the settings and every file of this server."), h("div.bar", null, btn("del", "Delete server", null, function () {
        dialog({ title: "Delete this server?", body: h("p", null, "The world, the settings and every file of this server are deleted from the NAS. This cannot be undone."), typed: nameOf(s), label: "Delete forever", danger: true, ok: function () { api.remove(s.id).then(function () { go("#/servers"); say("Server deleted."); }); } });
      }, ".danger"))),
      h("div.extra", null, limitsCard()),
      trendCard("Last hour", trend("CPU, last hour", s.status === "running" ? cores(s) + " cores now" : "Not running", s.cpuLimit + " cores", [30, 34, 28, 41, 52, 47, 38, 36, 44, 40, 39, 42]), trend("Memory, last hour", s.status === "running" ? gb(s.mem) + " now" : "Not running", gb(s.memLimit), [60, 60, 61, 63, 66, 66, 68, 70, 71, 71, 72, 73])));
  }

  // ---------- Demo panel: remove with MOCK ----------
  function demoPanel() {
    var root = document.documentElement;
    function link(label, q, hash) { return h("li", null, h("a", { href: "index.html" + (q ? "?" + q : "") + (hash || "#/servers") }, label)); }
    dialog({ title: "Demo", body: [seg("theme", "Theme", [["", "System"], ["light", "Light"], ["dark", "Dark"]], root.className, function (v) {
      root.className = v; ["", "light", "dark"].forEach(function (x) { document.getElementById("theme-" + x).setAttribute("aria-pressed", String(x === v)); });
    }), h("ul.demolist", null, link("Default", ""), link("No server", "state=empty"), link("Loading", "state=loading"), link("App not answering", "state=error"), link("Runtime unavailable", "state=runtime"), link("ARM64 NAS", "state=arm64", "#/add"), link("Port conflict, new server", "state=conflict", "#/add/minecraft"), link("Port conflict, existing", "", "#/server/s5/ports"),
      link("Very long texts", "state=long"), link("40 servers", "state=many"), link("Strict storage limit", "state=strict", "#/add/minecraft"), link("Storage almost full", "", "#/server/s2/console"), link("Folder error", "state=fileserror", "#/server/s1/files"), link("Mindustry form", "", "#/add/mindustry"), link("Bad egg", "state=badegg", "#/add/import"), link("Import review", "", "#/add/import/review"), link("Installing", "", "#/server/s4/console"), link("Crashed", "", "#/server/s3/console"), link("Rights: view only", "rights=view"), link("Rights: view and start", "rights=view,power"), link("Rights: all but admin", "rights=view,console,files,power"))] });
  }

  // ---------- Router ----------
  var after = [], lastPage = null;
  function nav() {
    var on = route[0] === "add" ? "add" : "servers";
    function item(id, label) { return h("a#nav-" + id, { href: "#/" + id, "aria-current": on === id ? "page" : null }, icon(id), h("span", null, label)); }
    return h("nav.side", { "aria-label": "Main" }, h("button.skip#skip", { type: "button", onclick: function () { focusFirst(["title"]); } }, "Skip to content"), item("servers", "Servers"), (!data || can("admin")) && item("add", "Add server"), h("button#nav-demo.demo", { type: "button", onclick: demoPanel }, icon("demo"), h("span", null, "Demo")));
  }
  function page() {
    if (loadError) return [top("Servers"), h("div.content", null, h("div.empty", { role: "alert" }, h("h2", null, "The app does not answer"), h("p", null, "Your servers keep running. Check that the app is started in App Center, then try again."), btn("retry", "Try again", "restart", load)))];
    if (!data) return [top("Servers"), h("div.content", { "aria-busy": "true" }, h("p.sr", { role: "status" }, "Loading the servers"), h("div.card.skel", null, [1, 2, 3, 4, 5].map(function () { return h("div", null, h("i"), h("i"), h("i")); })))];
    if (route[0] === "server") {
      var s = server(route[1]);
      return s ? pageServer(s, route[2]) : [top("Server not found", null, ["#/servers", "Back to servers"]), h("div.content", null, h("div.empty", null, h("h2", null, "This server does not exist"), h("p", null, "It may have been deleted.")))];
    }
    if (route[0] === "add" && can("admin")) {
      if (route[1] === "import") return route[2] === "review" ? pageReview() : pageImport();
      var g = MOCK.games.filter(function (x) { return x.id === route[1] && x.arch.indexOf(data.info.arch) >= 0; })[0];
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
  // What is not there yet (a list or a file that loads) gets the focus when it arrives, unless the user moved.
  var pending = "", pendingFrom = null;
  function refocus() { if (pending && (document.activeElement === pendingFrom || document.activeElement === document.body) && focusFirst([pending])) pending = ""; }
  // focus: id to focus. later: id to focus once loaded. Without them, the focus and the scroll stay where they were,
  // or go to the closest thing that still exists.
  function render(focus, later) {
    if (typeof focus !== "string") focus = later = "";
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
      pending = "";
      if (focus || same && was) {
        focusFirst([focus, was, near, "tab-" + route[2], "title"]);
        var el = document.activeElement;
        if (caret && el.id === was && caret[0] != null) try { el.setSelectionRange(caret[0], caret[1]); el.scrollTop = caret[2]; } catch (e) { /* a number field has no caret */ }
        if (later || el.id !== was) { pending = later || was; pendingFrom = el; }
      } else if (lastPage !== null && !same) focusFirst([tabbed && was, "title"]);
    }
    var t = document.getElementById("title"); document.title = (t ? t.textContent + " - " : "") + "Game servers";
    lastPage = key;
  }
  function load() { loadError = ""; data = null; render(); api.state().then(function (d) { data = d; render(); }, function (e) { loadError = e.message; render(); }); }
  function onRoute() {
    var next = location.hash.replace(/^#\/?/, "").split("/").map(function (x) { try { return decodeURIComponent(x); } catch (e) { return x; } });
    if (!next[0]) next = ["servers"];
    if (next[1] !== route[1]) { ui.path = ""; ui.file = null; }
    route = next; render();
  }
  window.addEventListener("hashchange", function () { document.querySelectorAll("dialog").forEach(function (d) { d.close(); }); onRoute(); });
  setInterval(function () { // the poll: patches the numbers, never the page
    if (!data) return;
    MOCK.servers.forEach(function (s) { if (s.status === "running") s.cpu = Math.max(0.1, Math.min(s.cpuLimit, s.cpu + Math.random() * 0.3 - 0.15)); });
    live.forEach(function (f) { f(); });
  }, 2000);
  onRoute(); load();
})();
