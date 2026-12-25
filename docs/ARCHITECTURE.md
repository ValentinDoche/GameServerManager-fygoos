# Architecture

Status: proposal, 2026-12-25. Nothing here is validated by the owner. The choices taken for now are listed in `CLAUDE.md`, "Open decisions".

Each fact is marked **V** (verified: where and how is said), **R** (read in source code or documentation, not run) or **S** (supposed).

## Summary of the recommendation

| Question | Recommendation |
|---|---|
| 1. Running servers | Docker only, through the Engine API. Package `run-as: root`, two processes: a small root broker that owns the Docker socket, and the web server under a dedicated user |
| 2. Pterodactyl eggs | Our own game model inside. Eggs are an import format, converted, partial, after V1 |
| 3. Import by users | V1: built-in games, plus import of an existing server folder for one of them. Egg import next, admins only, with a full review screen |
| 4. Multi-user | V1: FygoOS administrators only. The data model has owner and rights per server from day one. Never accounts of our own |
| 5. ARM64 | Show x86-64 only games greyed out with the reason, refuse the install on the server side. No emulation in V1 |
| 6. Storage | Servers and backups in a shared folder visible in Files. Settings and secrets in the private folder. Uninstall keeps the worlds unless the user ticks the delete option |

## Facts

### FygoOS (test NAS, FygoOS 1.2.1202, ARM64 rk3588, 16 GB; read-only session as an admin user without root)

- **V** Docker is installed and enabled by the OS: docker-ce 28.5.2 from Docker's repository, compose, `dockerd` as root, unit shipped by the OS package. `data-root` on the first volume, `live-restore: true`, cgroup v2 with cpu, memory, pids, no `userns-remap`. Rootless is not ready (`newuidmap` missing).
- **V** Docker socket `root:docker` 0660, group `docker` empty. The Docker API is refused to the admin user.
- **V** `run-as: package`: a dedicated user with only its own group and no capability. `run-as: root`: scripts as root.
- **R** Root is refused in the official store for a long-running service, accepted for a manual install (our way of distributing; appvpn-fygoos already runs as root).
- **V** The only declarative Docker mechanism is `docker-project`: fixed compose projects shipped in the package, started and stopped by the App Center (seen on an installed app). Nothing documented or seen lets a `package` app create containers.
- **S** `join-groups: ["docker"]` in `config/privilege` might give the socket to the package user. Not tested. The `docker` group equals root anyway.
- **V** Native apps live in the cgroup of the App Center (`KillMode=process`): no CPU or memory limit per server without root.
- **V** No x86 emulation on the ARM64 NAS (`binfmt_misc` holds nothing for it; no qemu-user, box64, FEX). 4K pages.
- **V** The last OS update purged Docker and installed a newer one. **S** Images, containers and data survive it (they are on the volume), with the servers cut during the update. A package added to the OS by hand may be lost.
- **V** Identity: nginx, then the OS CGI (root), then the app's Unix socket, with `X-Trim-Userid`, `X-Trim-Username`, `X-Trim-Isadmin`. **R** The OS checks the session first. **V** Our gateway keeps these headers on the socket and removes them on the TCP port; the socket is 0666, so any local user can forge them: the peer of the socket must be checked (`SO_PEERCRED`, root). **S** The OS overwrites `X-Trim-*` sent by the browser.
- **V** nginx cuts a silent connection to an app after 300 s: a live console needs a keep-alive.
- **V** Storage: private folders per app, and shared folders declared by the package (`data-share`), 0700, owned by the app's user, visible in Files. Volumes: btrfs (NVMe) and ext4 (hard disk). Uninstall removes only what the package's script removes; leftovers of uninstalled apps were found.
- **V** App upgrade order: old `main stop`, old uninstall scripts with `TRIM_APP_STATUS=UPGRADE`, new install, start about 5 s later (measured by appvpn-fygoos).
- **V** OS firewall off by default. **S** A published port is reachable on the LAN at once.

Not verifiable without root: `docker info`, the real firewall rules, btrfs quotas.

### Eggs (read in the source of Wings and the egg repos; nothing was run)

- **R** Formats: PTDL_v1, PTDL_v2 (Pterodactyl), PLCN_v3 (Pelican, YAML or JSON).
- **R** An egg holds: Docker images to choose from, an install script run in a separate container (root in practice) with the server folder mounted, a `startup` line evaluated by a shell inside the image, variables with Laravel validation rules (PCRE regex), `startup.done`, `stop` (command or signal), `config.files` (parsers: properties, yaml, json, ini, xml, toml, file).
- **R** Licenses: Pterodactyl panel, Wings, yolks and the pelican-eggs repos are MIT. The Pelican panel is AGPL-3.0: none of its code is copied. The license of an egg does not cover the game.
- **R** yolks images: java, dotnet, debian and installers are amd64 + arm64; steamcmd, wine and most Steam games are amd64 only.
- **R** Wings gives a server container: non-root user, `no-new-privileges`, read-only root, a list of dropped capabilities, tmpfs `/tmp`, 512 PIDs, memory and CPU limits. It does not block traffic to the LAN, and its disk limit is a watch, not a quota. CVE-2023-32080 was an escape to the host from Wings' install container.
- **R** In Pterodactyl, importing an egg is for admins, with no analysis of its content.

### Prototype (branch `proto/first-game`)

See "Prototype" at the end: filled in with what was really run.

## 1. Running the servers

| Option | For | Against |
|---|---|---|
| A. Docker, Engine API | Limits per server, isolation, containers live in `dockerd` and survive the app, same images as eggs, already on the NAS | The socket equals root on the NAS |
| B. Native processes, `run-as: package` | Simplest package, no root | All servers share one user, no limit per server, no isolation from a hostile game definition, die with the App Center cgroup rules, almost no egg works |
| C. Both | Covers everything | Two code paths and two security models to test |

**Recommendation: A, Docker only.**

How the app reaches the socket:

| Way | Verdict |
|---|---|
| `run-as: root`, one process | Works, but the whole web server (HTTP, file manager, egg reader) is root |
| `run-as: root`, **broker + web server** | **Recommended.** A small root process owns the Docker socket and offers about ten verbs (install, create, start, stop, remove, logs, console, stats) on its own Unix socket, peer checked by `SO_PEERCRED`. It builds the container configuration itself, takes no host path and no Docker option from the caller, and only touches containers with our label. The web server drops to a dedicated user and never sees the Docker socket |
| group `docker` for the package user | Not tested on FygoOS, and it is root in disguise: the whole web server could ask Docker for anything |
| generic socket proxy (filter by URL) | A filter on routes lets a dangerous `create` body through |
| `docker-project` | Fixed compose files in the package: cannot create N servers from the UI |

Every server container: non-root uid:gid, `cap-drop ALL`, `no-new-privileges`, read-only root where the game allows it, tmpfs `/tmp`, PID, memory and CPU limits, one mount (the server's folder), only the declared ports published, never `privileged`, host network, devices or the Docker socket. The install container (root inside, as eggs need) is short-lived, limited, sees only the server's folder and no secret.

Limits of this isolation, to say plainly in the UI and README:
- Disk: the owner asked for a storage limit chosen at creation, with CPU and memory. CPU and memory are hard limits of the container. For disk, Docker has no size limit on a bind mount. Two levels: a watch on the folder size that stops the server cleanly at the limit (works everywhere, not a guarantee: a server can overshoot between two measures), and a real quota set by the root broker where the volume allows it. **V** the hard disk volume of the test NAS is ext4 mounted with `prjquota`; **S** project quotas (ext4) and qgroups on a subvolume per server (btrfs) can be driven by the broker. To test in a FygoOS VM. The UI says which of the two a server has.
- Network: a container can reach the LAN and the NAS's own services by default. Blocking it needs firewall rules owned by the broker. To study before any import of third-party definitions.

Lifecycle:
- App stopped or upgraded: the game servers keep running (they belong to `dockerd`). At start the app finds them by label and reattaches the console. `main stop` never stops them.
- Uninstall (real one, not `TRIM_APP_STATUS=UPGRADE`): servers stopped cleanly, containers and our network removed, worlds kept unless the delete option is ticked.
- OS update: servers are cut while Docker is replaced (S). `live-restore` may keep them through a plain daemon restart. To test in a FygoOS VM.

Risk: a flaw in the broker gives root on the NAS. It must stay small and be reviewed and fuzzed. If it cannot stay small, the choice is to be reopened.

## 2. Pterodactyl eggs

**Recommendation: our own model inside, eggs as an import format.**

- An egg mixes running, installing and UI, speaks to a hosting company (not to a home user), and exists in three formats that keep moving. Ours carries what eggs lack: architectures, EULA, several named ports, what to back up, player commands, the easy-config form.
- V1 ships 3 to 5 definitions written and tested by us, images pinned by digest, reusing the yolks images (MIT, attribution in `THIRD_PARTY_LICENSES`). No catalogue downloaded, no silent update of a definition.
- After V1: a converter for PTDL_v2 first, then PLCN_v3. Wording: "partial import", never "Pterodactyl compatible".

| Part of an egg | Plan |
|---|---|
| Images, startup, variables, `done`, `stop` | Converted |
| Install script | Run as is in the install container |
| Validation rules | The common ones (required, string, integer, boolean, min, max, in, regex within RE2). An unknown rule or a PCRE-only regex is refused, never ignored |
| `config.files` | properties, json, yaml, ini, file first. YAML is not in Go's standard library: a small own reader or a dependency, to decide then |
| Will not work | amd64-only images on ARM64 (steamcmd, wine), xml and toml parsers at first, eggs that need several ports without saying so (asked from the user), `config.logs` and inheritance (not needed in exports) |

## 3. Import by users

- **V1**: built-in games, and "import an existing server folder" for one of them (copied, never moved, symlinks not followed): the real need of someone who already has a world.
- **Next**: egg by file, then the "custom server" assistant (image, command, ports, variables), URL last (the server fetching a URL is an SSRF risk).
- Admins only. Before anything runs, one screen shows the image, the whole install script, the start command, the ports and the variables, with "This runs code from an unknown author".
- Refused whatever the definition asks: any mount, capability, device, network mode or Docker option. The definition chooses an image, a script and a command, nothing else.
- The warning will be clicked through without reading: the container must be enough alone. This is why LAN isolation is studied before imports ship.

## 4. Multi-user

- **V1: FygoOS administrators only**, checked on every request on the server side (socket peer is root, exactly one valid `X-Trim-Isadmin`, `X-Requested-With` on changes). The TCP port carries no identity: off or view-only.
- Never accounts of our own: passwords and recovery to protect for nothing, since FygoOS already gives the user id.
- In the data model from day one: `owner_uid` per server, a table (server, uid, rights) with view, console, files, power, admin, one access check per action in a single place, an audit log with the author.
- Console and files are strong rights: they often allow running code inside the container. Not to be shown as minor.
- To verify in a FygoOS VM: that the OS overwrites `X-Trim-*` sent by a browser, what a non-admin can open, whether a uid is reused after an account is deleted.

## 5. ARM64

- The catalogue shows every game. One that has no ARM64 server is greyed out, last, with the text "x86-64 only: does not run on this NAS", visible without hover. The server refuses the install too. Architectures are read from the image manifest.
- No emulation in V1. qemu-user is too slow to play (5 to 16 % of native in the box64 author's 2022 figures), box64 is 37 to 53 % in the same figures and unmeasured for a game server on rk3588, and adding binfmt changes the OS and may vanish at an OS update. Later, possibly, as an "experimental" image that carries box64 inside itself, after a measure on a real rk3588.

## 6. Storage

| What | Where | Why |
|---|---|---|
| Server files | Shared folder, `servers/<id>/` | Visible in Files, the user can copy a world without us |
| Backups | Same shared folder, `backups/<id>/` | Same. Said in the UI: a backup on the same disk does not protect from a disk failure |
| Settings, server list, rights, secrets (RCON passwords) | Private folder of the app, 0600 | A secret must not be visible in Files |
| Docker volumes | Not used | Invisible and hard to recover |

- Folder names are ids we generate, never a name typed by the user. File access goes through `os.Root`: a game can plant a symlink.
- Uninstall: keeps worlds and backups by default and says so. With the delete option: removes only the folders it created, by name, after resolving the path.
- To verify: ownership between the container's uid and the 0700 share, on btrfs and ext4; which volume when the NAS has several.

## Features: V1 or later

| V1 | Later |
|---|---|
| Install, start, stop, restart, update, delete | Scheduled tasks |
| CPU, memory and storage chosen at creation, changed later in the server's settings | |
| Live console, history, commands | Mods and plugins |
| Files inside the server's folder | Notifications |
| Easy config form and raw editor | CPU and RAM charts (V1 shows current values only) |
| Ports: assignment, conflicts, TCP/UDP, what to open on the router | Egg import, custom server assistant |
| Players, where the game has the commands | Rights per user in the UI |
| Restart after a crash (off by default, with a limit) | Emulation on ARM64 |
| Manual backup and restore | Scheduled backups |

## Games proposed for V1

| Game | Server on ARM64 | Server on x86-64 | Memory | EULA or license to accept | Steam account |
|---|---|---|---|---|---|
| Minecraft Java (Paper) | yes (Java) | yes | 2 GB (S) | Minecraft EULA, ticked by the user (`eula.txt`) | no |
| Terraria (TShock) | yes (R) | yes | about 1 GB | none to tick; TShock is GPL-3.0 on top of the proprietary Terraria server | no |
| Factorio 2.1+ | yes, native since 2.1 (R; glibc need to check) | yes | 1 to 2 GB (S) | proprietary; headless server downloadable without an account (R) | no |
| Mindustry | yes (Java) | yes | 512 MB (S) | none, GPL-3.0 | no |
| Valheim | **no** | yes | 4 GB | Steam subscriber agreement terms; SteamCMD anonymous (R) | no |

Four of five run on both architectures; Valheim shows the "x86-64 only" case. Whether each license lets us download the server for the user is to be read again game by game before it ships.

## Opinions of three devs

Asked independently, same brief, without the Lead's conclusion.

| Question | Dev 1 | Dev 2 | Dev 3 |
|---|---|---|---|
| 1. Running | Docker only, root broker + web under a user | Docker only, narrow root component + web under a user | Docker only, root component + web under a user |
| 2. Eggs | Own model, partial import in V1.1 | Own model, eggs as import later | Own model, no promise of compatibility |
| 3. Import in V1 | Our model by file, existing folder | Existing folder only | Existing folder only |
| 4. Multi-user | Model now, UI later, FygoOS admins | FygoOS admins only, model now, no TCP port for the UI | Later but prepared, FygoOS admins |
| 5. ARM64 | Show, filter, no emulation | Show, install disabled with the reason, no emulation | Show greyed out, no emulation |
| 6. Storage | Shared folder + private folder, no volumes | **Servers private, only backups shared** | Same |

The three agree on questions 1 to 5. One disagreement, on storage: Dev 2 (security angle) keeps the server folders private, because they are written by untrusted code and a symlink planted there traps anything privileged that reads it. The Lead keeps the shared folder (the user must be able to reach a world from Files, two opinions of three), with Dev 2's conditions: file access through `os.Root`, never as root, secrets outside the mounted folder, and a container uid distinct from the app's user.

Added from the opinions: check `Origin` on changes (CSRF), show game output as text only (a player name is enough for an XSS), never publish an RCON port, never claim to analyse an install script, never present the disk limit as a guarantee. Firewall rules to cut a container from the LAN touch the system's firewall: the owner's decision.

What would change their mind: the OS purging containers at its updates; the official store becoming a goal (root is refused there); the broker not staying small; share permissions forcing root containers.

## Read on the test NAS after the base was written (2026-12-25, read-only)

- **V** A `run-as: root` app still gets a package user: the root apps installed there each have one, with an ACL on their app and data folders.
- **V** The shared folder of the one root app that has a share belongs to its package user, mode 0700, not to root. Its `resource` file gives that user `rw` on the share.
- **V** `/vol1` and `/vol1/@appshare` are owned by root with mode 000, and yet an admin account without root lists them: access to the volumes does not follow the plain Unix rights. **R** The developer guide of fnOS says that shared folders use a Windows ACL model, not POSIX ACLs, and that the user of the app is given access.

Measured in the FygoOS 1.2.1010 VM of ci-fygoos (x86-64, ext4, new install, 2026-12-25):

- **V** Our shared folder `/vol1/@appshare/GameServers` belongs to the package user (owner 999, group 991), mode 0700, although the package is `run-as: root` and declares no `permission`. The start was refused for that; it now gives the folder itself to root, 0755, each time.
- **V** `/vol1` and `/vol1/@appshare` are root, mode 0. `/vol1/@appdata/gameservermanager` is root 0770, `/vol1/@appcenter/gameservermanager` root 0775.
- **V** The user 2000005190, without an account, group or capability, enters all of them, the 0700 folder of the package user included. The volume does not keep the web server out. Not measured yet for the users of the games.
- **V** The web server could not make `app.sock` in the folder of the app, given to its group with mode 1775 (`bind: permission denied`). **S** That folder has an ACL: chmod then changes the mask, not what the group may do. Reproduced outside FygoOS with such an ACL. The socket is now in `run/`, owned by the web user, behind a link made by root. Not tested yet: the gateway of FygoOS going through that link.
- So the mode does not tell the whole truth: a user entered where it says no. Whether such a user can also read or write a folder that is root 0700 or 0755 there is not known, and the split between the web server and the broker rests on it. `scripts.log` now says it at each start (`ready:` lines).
- **V** There is no `/var/run/docker.sock` on this new install, although the Docker icon is on the desktop. On the test NAS (1.2.1202) Docker runs. **S** Docker has to be set up once in its own window (where to store its data) before it runs.
- **R** The manifest has `install_dep_apps` (other apps, installed and started first), documented for runtimes and databases, not for Docker. `docker-project` (a compose folder in `config/resource`) is run by the App Center; the example of the guide declares no dependency for it. **S** `install_dep_apps=docker`: seen in one third-party package, not tested.

## To verify before V1 (needs a FygoOS VM or the owner's test NAS)

1. Dropping privileges at launch under `run-as: root`, and the broker's socket rights.
2. Servers kept through a real app upgrade, and through an OS update that replaces Docker.
3. The OS overwriting `X-Trim-*` headers sent by a browser.
4. What the users of the games and of the web server may do in the shared and private folders, on btrfs and ext4.
5. Reaching the LAN from a container, and how to block it.
6. `join-groups: ["docker"]`, only to know whether a rootless-package variant exists at all.

## GitHub description

The repo says "Native package, no Docker". With this recommendation it would become: "Game Server Manager for FygoOS (fnOS): install, start and manage game servers from your NAS desktop. Each server runs in its own Docker container."

## Prototype

Branch `proto/first-game`, 7 commits, throwaway. One game from install to deletion: OpenTTD 14.1 (GPL v2, no EULA, no account), installed from Debian packages into the server's folder, in `debian:trixie-slim` (amd64 and arm64 in its manifest).

**V**, run on 2026-12-25 against Docker 29.9 in WSL (x86-64), scenario `tests/proto.sh` replayed by the Lead, all checks passing:

- Install with pull progress, start until `running` (detected in the log), console line received by SSE, command sent and its answer read.
- `docker inspect` of the game container: non-root user, `CapDrop=[ALL]`, `no-new-privileges`, read-only root, CPU, memory (swap equal to memory) and PID limits, one bind mount, bridge network. The install container has the same hardening and needs no root.
- App killed (`kill -9`) and started again: same container still running, state and console history back.
- Clean stop on the game's own command (exit code 0, save written), start again from the save.
- CPU, memory and storage chosen at creation and refused out of bounds. Storage over the limit: server stopped, state `disk_full`, start refused. It is a watch every 10 s, not a quota.
- Deletion: container and folder gone.
- Refused: a change through the TCP port, without the admin header, with it twice, without `X-Requested-With`, from another local user on the socket; an id with `../`; a port already taken; a shell expression in a variable.
- `go vet` and `go test` pass on Windows and Linux; the arm64 binary builds.

**Not tested**: a real FygoOS, ARM64 at run time, a real game client joining, the package scripts (there is no package yet), an OS or Docker update under running servers, the broker split (the prototype is one process, in the group of the Docker socket).

Security QC of the prototype (independent, real attacks in WSL): no change without rights, no path escape, no injection, and the container hardening held. What it showed, as requirements for V1:

- The storage limit must be a real quota. A watch on the folder size can be blinded by the game (unreadable folders, deleted files kept open, very deep trees) and stops too late on a fast writer. Until a quota exists: count allocated blocks, bound the walk in depth, files and time, treat an unreadable folder as over the limit, kill quickly once over, keep a reserve of free space.
- No action that deletes files before the app has found its containers again.
- A game can make its own folder hard to delete: deletion restores rights without following links, and a failed deletion blocks the server.
- The TCP port gives no console, no variables and no typed commands. Typed commands go to admins only.
- The admin header is accepted on one exact value, read on a real FygoOS.
- Game containers reach the host and the LAN on the default bridge: a network per server plus filtering, with the owner's agreement on firewall rules.
- A uid for the games distinct from the app's, which needs the root broker.
- Limits promised to all servers are summed against the NAS (CPU, memory, disk).
- Images pinned by digest; `servers.json` keeps its previous version; a quota of console readers per origin.

The first four points are being fixed on the prototype branch; the others depend on the architecture.

Found on the way:
- Without root, the app cannot give the files to another user: the games run under the app's uid. A distinct uid for the games needs the root broker.
- Game containers are on the default bridge: nothing stops a game from reaching the LAN.
- OpenTTD reads two lines received together on standard input late (the second waits for the next one): the app spaces lines by 250 ms. The cause is outside this repo; the workaround was made while the owner was away and is his to confirm.
