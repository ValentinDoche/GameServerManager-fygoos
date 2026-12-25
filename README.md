<div align="center">

<img src="package/ICON_256.PNG" width="96" alt="Game Server Manager icon">

# Game Server Manager for FygoOS

Install, start and manage game servers on your NAS, from the FygoOS desktop. Each server runs in its own Docker container, with the CPU, memory and storage you give it.

[![Release](https://img.shields.io/github/v/release/ValentinDoche/GameServerManager-fygoos?label=release)](../../releases/latest)
[![Support me on Ko-fi](https://img.shields.io/badge/Ko--fi-Support_me-2EA44F?logo=kofi&logoColor=white)](https://ko-fi.com/valentindoche/donate)

</div>

Not affiliated with the game publishers. The names and logos of the games belong to their owners.

**In development: there is no release yet.**

## Before you install

- You need **FygoOS 1.2.1010 or later** (System Settings → Device Information shows your version), with Docker running.
- The app is for the administrators of the NAS.
- The app runs as **root**, the account that can do everything on the NAS. Creating Docker containers requires it. [What this means](#why-root).
- You install it by hand: the FygoOS store does not accept apps that run as root.

## Install

1. Download `gameservermanager.fpk` from the [latest release](../../releases/latest).
2. In FygoOS, open **App Center → Manual install** and pick the file. The package is unsigned, so FygoOS shows a warning.
3. Open **Game Server Manager** from the desktop and add your first server.

## Your worlds

- The files of your servers are in the **GameServers** shared folder, which you can open in Files: `servers` for the servers, `backups` for the backups.
- A backup on the same disk does not protect you if the disk fails. Copy the ones that matter somewhere else.
- **Stopping or updating the app does not stop your game servers.** People can keep playing. Stop a server from the app itself.

## Uninstall

Uninstalling stops every game server and removes its container. FygoOS asks first what to do with your worlds:

- **Keep them** (the default): everything stays in the GameServers shared folder, and a reinstall finds the settings again.
- **Delete them**: the `servers` and `backups` folders and the settings of the app are deleted. This cannot be undone. Your other files in the shared folder are kept.

## If the app does not start

FygoOS shows the reason. The most common ones:

- *The GameServers shared folder was not found*: it was deleted. Reinstall the app to create it again.
- *The folder … can be changed by others than root*: another program of the NAS could replace your servers. Only root may own this folder and write in it.
- *Cannot give the folder … to root*: at each start, the app gives the GameServers folder itself to root, so that no other program can replace your servers. Your files in it are not changed.

If the app opens but says that Docker is not available, start Docker in FygoOS.

## For developers

### Why root

Whoever can talk to Docker can do anything on the machine, so the app keeps this power in a small part:

- **The broker** runs as root. It is the only one that talks to Docker, and it offers a short list of actions on our own containers.
- **The web server**, which you see in the window, runs as a user without rights (number 2000005190). It never sees the Docker socket and cannot write to the program, the servers or the settings of the broker.
- **The games** run in their containers each as a user of its own (numbers 2000005191 to 2000005210, one per server, 20 servers at most), never as root.

These numbers belong to no account of the NAS. The app does not start if one of them is taken.

Logs are in `/var/apps/gameservermanager/var/`: `broker.log`, `server.log` and `scripts.log`.

### Build

`./build.sh` needs Go and Python 3. On x86-64 Linux it downloads fnpack and checks it; elsewhere, set `FNPACK` to its path. The package is `dist/gameservermanager.fpk`, for ARM64 and x86-64.

### Test

```
bash tests/integration.sh        # the package scripts, as a user
sudo bash tests/integration.sh   # users, rights and deletion, in a sandbox
```

The second one does not touch your Docker. With `GSM_TEST_DOCKER=1` it does, and removes every game server of the machine: for a throwaway machine only.

### Documents

- [Architecture](docs/ARCHITECTURE.md): options, risks and decisions
- [UI spec](design/SPEC.md) and [mockups](design/mockups/)
