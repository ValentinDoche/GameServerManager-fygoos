# The broker

Written for whoever reviews its security. The code is in `broker/`; what both
sides share is in `wire/`.

The app is two processes. Whoever holds the Docker socket is root on the NAS, so
only one small process holds it.

| | `broker` | `serve` |
|---|---|---|
| User | root | web user, no rights, no groups |
| Docker socket | yes | cannot open it |
| Talks to | `serve` only, on a Unix socket | the FygoOS gateway, and the broker |
| Knows | the games, the containers, the folders | names, who may do what, consoles |

**What is assumed:** `serve` may be taken over by an attacker. He can then do what
the verbs below do to the servers of the app, and nothing else on the NAS. The
broker does not know who the FygoOS users are: rights are checked by `serve`.

## Who may talk to it

- The socket is `0600`, owned by the web user, made under a closed umask.
- Each connection is checked with `SO_PEERCRED`: only the uid of the web user and
  0 pass. The others are closed before a byte is read.
- The broker does not start unless `-servers`, `-state`, the folder of `-socket`
  and every folder above them belong to root, with no writing for a group or for
  others (`/tmp`-like sticky folders are fine above, not as the last one). The
  message names the folder and its rights. `package/cmd/main` applies the same
  rule first, after it gave the shared folder itself to root (0755): FygoOS makes
  the user of the package its owner. A POSIX ACL that lets somebody write shows in
  the group bits of the mode, so it is refused too. An access rule of FygoOS that
  the mode does not show is not seen by this check: to be measured.
- The games take 20 users and groups, from `-game-uid` and `-game-gid` on. The
  broker does not start if the web user is one of them, or if one is root.

## Verbs

HTTP and JSON. An `id` is exactly 16 characters of `0-9a-f`. Unknown fields, extra
data, a body or a query that a verb does not take, and bodies over 16 KiB are
refused. An error is a code only: `{"code":"port_taken"}`. The details go to the
log of the broker.

| Verb | Parameters | Refused when |
|---|---|---|
| `GET /v1/runtime` | none | Docker does not answer |
| `GET /v1/templates` | none | |
| `GET /v1/servers` | none | never: state and usage of every server |
| `PUT /v1/servers/{id}` (install) | `template`, `variables`, `ports`, `cpu`, `memory_mb`, `disk_mb` | the id exists; the game is unknown or not for this processor; a variable is unknown or does not match its pattern; a port is under 1024, taken by another server or in use on the NAS; a limit is out of range; the limits of all servers together would be more than the NAS has, with the memory of the installations under way; there are 20 servers |
| `POST /v1/servers/{id}/start` | none | not installed, already running, busy, over its storage limit |
| `POST /v1/servers/{id}/stop` | none | not running |
| `POST /v1/servers/{id}/kill` | none | not running |
| `POST /v1/servers/{id}/input` | `line`: one line, 512 bytes at most, no control character | not running |
| `GET /v1/servers/{id}/logs` | `since`: a time | no container yet |
| `POST /v1/servers/{id}/remove` | none | running |
| `POST /v1/servers/{id}/delete-files` | none | Docker was not asked, or still has a container of this server |

**No verb takes** an image, a command, a script, a path, a mount, a network, a
capability or any Docker option. These come from the game files embedded in the
program (`broker/templates/`), or are constants in `docker.go`.

At most 128 requests at a time, 64 of them for logs.

Its log takes 1 MB at most, while it runs too: when it is full, it starts again
from its last 256 KB. A refusal is logged 5 times a minute for each code, then
counted.

## What it acts on

- A container needs the label `gsm.managed=true` **and** a server that is in the
  registry of the broker. Containers are listed again before each action, and
  nothing is deleted before Docker has answered.
- The registry (`servers.json` in `-state`) is written atomically, and the version
  before is kept. If it cannot be read, the broker does not start.
- Folders are reached by id under `-servers` only, through `os.Root`: a link made
  by a game leads nowhere else.
- Docker only takes a path for a mount, and looks it up itself, when it makes and
  when it starts a container. (`/proc/<pid>/fd/<n>` of the opened folder does not
  work: `runc` mounts from the mount namespace of the container, and the kernel
  refuses a folder opened in another one, EINVAL.) So just before each of the two,
  the broker checks again that the path is the folder it opened (same inode, no
  link on the way) and that only root could change it, as at the start. If not, the
  container is removed, not started. What is left: whoever is root, or who gets
  the right to write from root between the check and the mount, a few tenths of a
  second later. Containers already running keep the folder they were given.
- `cleanup` is the exception: it removes every container and network with our
  label, in the registry or not. It touches no folder. It exits with 0 only after
  Docker, asked again at the end, has none left; 1 when something is left, named on
  stderr; 2 when Docker does not answer. Files may only be deleted after a 0.

- Each server has a user and a group of its own: the first one plus its slot (0 to
  19), kept in the registry. A slot is not given again while a server has it, or
  while its user owns a folder in `-servers`, even one the registry forgot. The
  folder of a server is `0700` to its user, so a program that a game leaves behind
  with the setuid bit opens nothing of the other servers.

## What every container gets

User = the one of this server (never root, never the web user), all capabilities dropped,
`no-new-privileges`, the seccomp profile of Docker, read-only root, `/tmp` of 64
MB without exec, one mount (the folder of the server on `/data`), CPU, memory (no
swap) and 256 processes at most, bounded logs, no restart by Docker, ports of 1024
and more. The installation runs with the same limits.

Images are pinned by digest (`name@sha256:...`), and what Docker holds after the
pull must have this digest.

A value typed by a user is an environment variable of the container. It is never
pasted into a script.

## Network, and where a filter would go

Each server has its own bridge network (`gsm-<id>`), removed with it. Two servers
cannot reach each other through it.

**Not done:** a game can still open connections to the internet, to the local
network and to the services of the NAS. A filter would match the bridges by name:
they all start with `gsm-` (`gsm-` and the first 11 characters of the id). The
place for it is the `DOCKER-USER` chain for the local network, and `INPUT` for the
NAS itself, set in `Network` in `docker.go` before the first start.

## Storage

`disk_mode` is `watched`: the broker measures, nothing prevents the writes. Every
10 seconds it adds up the allocated blocks of a running server, one measure at a
time per server, 64 folders deep, one million files and 20 seconds at most. What
cannot be read or goes over these bounds counts as over the limit. The server is
then stopped: its own stop command, 5 seconds, `SIGKILL`. The measure does not wait
for the other questions to Docker (processor, memory).

How long a game may stay over its limit: up to 10 seconds until the next measure,
the time of the measure (under a second for a few thousand files; twice if the
game went over just after a measure had passed), then 5 seconds at most to stop:
about 15 seconds. At worst, a folder made to be slow to read takes 20 seconds each
time: 55 seconds. Longer only while Docker does not answer, since nothing can be
stopped then, or while the server is already being stopped by the user (the time
its game is given to save). What it writes meanwhile depends on the disk only.

Known limits: a game can write past its limit between two measures. A deleted file
that is still open is not counted. A hard link is counted twice.

A real quota would be another `Meter` (`meter.go`), with its own `disk_mode`.
