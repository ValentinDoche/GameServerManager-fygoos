#!/bin/bash
# Plays the prototype for real: one game, from its installation to its removal,
# through the Unix socket as the FygoOS gateway would, plus the refusals.
# Needs Docker and root (to become the test user and to be an allowed peer of
# the socket). The app itself runs as an ordinary user in the group of the
# Docker socket. Touches only its own folder and the containers of its servers.
#   GOOS=linux CGO_ENABLED=0 go build -o ../.cache/gsm .   (in src/)
#   bash tests/proto.sh .cache/gsm
set -u
BIN=$(readlink -f "${1:?usage: proto.sh <binary>}")
PORT=${PORT:-18480}
GAME=${GAME:-13979}
RUN_UID=64201
DOCKER_SOCK=/var/run/docker.sock
PRE=/app/gameservermanager

[ "$(id -u)" = 0 ] || { echo "run as root"; exit 2; }
T=$(mktemp -d -p /var/tmp gsm-proto.XXXXXX)
[ -n "$T" ] && [ -d "$T" ] || exit 2
APP=''
IDS=''
FAILS=0

cleanup() {
  [ -n "$APP" ] && kill "$APP" 2>/dev/null && wait "$APP" 2>/dev/null
  for i in $IDS; do
    docker ps -aq --filter "label=gsm.managed=true" --filter "label=gsm.server=$i" | xargs -r docker rm -f >/dev/null
  done
  [ "$FAILS" = 0 ] || { echo "--- log of the app"; tail -40 "$T/log"; }
  case $T in /var/tmp/gsm-proto.??????) rm -rf "$T" ;; esac
}
trap cleanup EXIT

step() { printf '\n== %s\n' "$*"; }
ok() { echo "ok   $*"; }
bad() { echo "FAIL $*"; FAILS=$((FAILS + 1)); }
has() { case $2 in *"$3"*) ok "$1" ;; *) bad "$1: no '$3' in: $(tail -c 600 <<<"$2")" ;; esac; }

cp "$BIN" "$T/gsm" && chmod 755 "$T" "$T/gsm"
mkdir "$T/data" "$T/run"
printf 'port_access=false\nport=%s\n' "$PORT" >"$T/run/settings"
chown -R $RUN_UID:$RUN_UID "$T/data" "$T/run"

start_app() { # extra flags
  setpriv --reuid $RUN_UID --regid $RUN_UID --groups "$(stat -c %g $DOCKER_SOCK)" --no-new-privs \
    "$T/gsm" -socket "$T/run/app.sock" -settings "$T/run/settings" -data "$T/data" "$@" 2>>"$T/log" &
  APP=$!
  for _ in $(seq 50); do curl -m 5 -fs "http://127.0.0.1:$PORT/api/runtime" >/dev/null && return; sleep 0.1; done
  bad "the app does not answer"; exit 1
}
stop_app() { kill "$1" "$APP"; wait "$APP" 2>/dev/null; APP=''; }

# The FygoOS window: root on the socket, admin header.
win() { curl -m 5 -s --unix-socket "$T/run/app.sock" -H 'X-Trim-Isadmin: true' -H 'X-Requested-With: gameservermanager' -X "$1" ${3:+-d "$3"} "http://x$PRE$2"; }
watch() { curl -m "$1" -sN --unix-socket "$T/run/app.sock" -H "X-Trim-Isadmin: ${3:-true}" "http://x$PRE/api/servers/$2/console"; }
port() { curl -m 5 -s "http://127.0.0.1:$PORT$1"; }
state() { port "/api/servers/$1" | sed 's/.*"state":"\([a-z_]*\)".*/\1/'; }
wait_state() { # id state seconds
  local s last=''
  for _ in $(seq $(($3 * 4))); do
    s=$(port "/api/servers/$1" | grep -o '"state":"[a-z_]*"\(,"progress":{[^}]*}\)\?')
    [ "$s" = "$last" ] || echo "     $s"
    last=$s
    case $s in *"\"$2\""*) ok "state $2"; return 0 ;; esac
    sleep 0.25
  done
  bad "state $2 never came"; port "/api/servers/$1"; return 1
}
create() { # json -> NEW
  local a; a=$(win POST /api/servers "$1"); echo "     $a"
  NEW=$(echo "$a" | sed -n 's/^{"id":"\([0-9a-f]\{16\}\)".*/\1/p')
  IDS="$IDS $NEW"
}
container() { docker ps -aq --no-trunc --filter label=gsm.role=game --filter "label=gsm.server=$1"; }

step "runtime, seen from the port and from the window"
start_app
has "port: view only" "$(port /api/runtime | tee /dev/stderr)" '"reachable":true,"canEdit":false'
has "window: may change" "$(win GET /api/runtime)" '"canEdit":true'
echo "     app: $(ps -o uid=,gid=,supgrp=,args= -p "$APP")"

step "creation and installation"
create "{\"name\":\"My town\",\"template\":\"openttd\",\"cpu\":1.5,\"memory_mb\":384,\"disk_mb\":768,\"ports\":{\"SERVER_PORT\":$GAME},\"variables\":{\"SERVER_NAME\":\"My town\"}}"
A=$NEW
[ -n "$A" ] || { bad "not created"; exit 1; }
wait_state "$A" stopped 400 || exit 1

step "start, console, command"
curl -m 900 -sN --unix-socket "$T/run/app.sock" -H "X-Trim-Isadmin: true" "http://x$PRE/api/servers/$A/console" >"$T/sse" & SSE=$!
win POST "/api/servers/$A/start" >/dev/null
wait_state "$A" running 40 || exit 1
win POST "/api/servers/$A/command" '{"command":"server_info"}'
win POST "/api/servers/$A/command" '{"command":"say \"hello from the window\""}'
for _ in $(seq 20); do grep -q 'hello from the window' <(grep stdout "$T/sse") && break; sleep 0.25; done
grep -A2 '^id:' "$T/sse" | grep '^data' | tail -8 | sed 's/^/     /'
has "answer of the game in the SSE stream" "$(grep stdout "$T/sse")" 'Current/maximum clients:'
has "chat in the SSE stream" "$(grep stdout "$T/sse")" 'hello from the window'
kill $SSE; wait $SSE 2>/dev/null
ss -Hlntu "sport = :$GAME" | sed 's/^/     /'

step "hardening, as Docker sees it"
C=$(container "$A")
I=$(docker inspect -f 'User={{.Config.User}} CapDrop={{.HostConfig.CapDrop}} CapAdd={{.HostConfig.CapAdd}} SecurityOpt={{.HostConfig.SecurityOpt}} Privileged={{.HostConfig.Privileged}} ReadonlyRootfs={{.HostConfig.ReadonlyRootfs}} NanoCpus={{.HostConfig.NanoCpus}} Memory={{.HostConfig.Memory}} MemorySwap={{.HostConfig.MemorySwap}} Pids={{.HostConfig.PidsLimit}} Net={{.HostConfig.NetworkMode}} Restart={{.HostConfig.RestartPolicy.Name}} Tty={{.Config.Tty}} Mounts={{range .Mounts}}[{{.Type}} {{.Source}} {{.Destination}} rw={{.RW}}]{{end}} Ports={{json .HostConfig.PortBindings}} Labels={{json .Config.Labels}}' "$C")
echo "     $I"
for w in "User=$RUN_UID:$RUN_UID " 'CapDrop=[ALL] CapAdd=<no value> ' 'SecurityOpt=[no-new-privileges] ' 'Privileged=false ReadonlyRootfs=true ' \
  'NanoCpus=1500000000 Memory=402653184 MemorySwap=402653184 Pids=256 ' 'Net=bridge ' "Mounts=[bind $T/data/servers/$A /data rw=true] "; do has "$w" "$I" "$w"; done
P=$(docker exec "$C" sh -c 'grep -hE "^(Uid|CapEff|CapBnd|NoNewPrivs|Seccomp):" /proc/1/status | tr "\n" " "; cat /sys/fs/cgroup/cpu.max /sys/fs/cgroup/memory.max /sys/fs/cgroup/pids.max | tr "\n" " "; ls /var/run/docker.sock 2>&1; touch /x 2>&1')
echo "$P" | sed 's/^/     /'
has "no capability in the container" "$P" 'CapEff:	0000000000000000'
sleep 11
U=$(port "/api/servers/$A" | grep -o '"usage":{[^}]*}'); echo "     $U"
has "usage is measured" "$U" '"memory_mb":'

step "the app is killed: the game lives on, and is found again"
stop_app -9
has "container still running" "$(docker inspect -f '{{.State.Running}}' "$C")" true
start_app -docker "$T/no-docker.sock"
a=$(win DELETE "/api/servers/$A"); echo "     $a"; has "no deletion while Docker does not answer" "$a" '"engine_unavailable"'
[ -x "$T/data/servers/$A/app/usr/games/openttd" ] && ok "folder untouched" || bad "folder deleted"
stop_app -TERM
start_app
wait_state "$A" running 10
has "same container" "$(container "$A")" "$C"
H=$(watch 2 "$A")
has "history is back" "$H" 'Current/maximum clients:'
win POST "/api/servers/$A/command" '{"command":"getdate"}'; sleep 1
H=$(watch 2 "$A" | grep '^data' | tail -4); echo "$H" | sed 's/^/     /'
has "a command still works" "$H" '"Date: '

step "what others than admins see"
a=$(port "/api/servers/$A/console"); echo "     $a"; has "no console through the port" "$a" '"forbidden"'
a=$(port /api/servers); echo "     $a"; has "states through the port" "$a" '"state":"running"'
case $a in *variables*) bad "variables through the port" ;; *) ok "no variables through the port" ;; esac
a=$(watch 2 "$A" false); has "console in the window of another user" "$a" '"Date: '
case $a in *'"input"'* | *variables*) bad "typed commands or variables shown" ;; *) ok "neither typed commands nor variables there" ;; esac
has "typed commands for an admin" "$(watch 2 "$A")" '"input"'

step "refusals"
R() { local w=$1; shift; local a; a=$(curl -m 5 -s -w ' %{http_code}' "$@"); echo "     $a"; has "$w" "$a" "$W"; }
S=(--unix-socket "$T/run/app.sock"); X='X-Requested-With: gameservermanager'; ADM='X-Trim-Isadmin: true'
W='"forbidden"' R "stop through the port" -X POST -H "$X" -H "$ADM" "http://127.0.0.1:$PORT/api/servers/$A/stop"
W='"forbidden"' R "window without the admin header" "${S[@]}" -X POST -H "$X" "http://x/api/servers/$A/stop"
W='"forbidden"' R "admin header twice" "${S[@]}" -X POST -H "$X" -H "$ADM" -H "$ADM" "http://x/api/servers/$A/stop"
W='"missing_header"' R "without X-Requested-With" "${S[@]}" -X POST -H "$ADM" "http://x/api/servers/$A/stop"
a=$(setpriv --reuid 65534 --regid 65534 --clear-groups curl -m 5 -s "${S[@]}" -X POST -H "$X" -H "$ADM" "http://x/api/servers/$A/stop"); has "another local user on the socket" "$a" '"forbidden"'
W=' 404' R "id with ../" "${S[@]}" --path-as-is -X DELETE -H "$X" -H "$ADM" "http://x/api/servers/../../etc"
W=' 404' R "id with %2e%2e%2f" "${S[@]}" -X DELETE -H "$X" -H "$ADM" "http://x/api/servers/%2e%2e%2f%2e%2e%2fetc"
B() { local a; a=$(win POST /api/servers "$2"); echo "     $a"; has "$1" "$a" "\"$3\""; }
B "port of another server" "{\"name\":\"B\",\"template\":\"openttd\",\"ports\":{\"SERVER_PORT\":$GAME}}" port_taken
B "port in use on the host" "{\"name\":\"B\",\"template\":\"openttd\",\"ports\":{\"SERVER_PORT\":$PORT}}" port_taken
B "too many cores" '{"name":"B","template":"openttd","cpu":4096}' bad_cpu
B "too little memory" '{"name":"B","template":"openttd","memory_mb":1}' bad_memory
B "too much storage" '{"name":"B","template":"openttd","disk_mb":999999999}' bad_disk
B "shell in a variable" '{"name":"B","template":"openttd","variables":{"SERVER_NAME":"$(id)"}}' bad_variable
W2=$(win DELETE "/api/servers/$A"); has "delete while running" "$W2" '"must_stop"'
has "nothing changed" "$(state "$A")" running

step "clean stop, then start from the save"
win POST "/api/servers/$A/stop" >/dev/null
wait_state "$A" stopped 40
grep -q 'did not stop on its own' "$T/log" && bad "needed a SIGTERM" || ok "stopped on its own command"
has "exit code 0" "$(port "/api/servers/$A")" '"exitCode":0'
has "the game saved" "$(ls "$T/data/servers/$A/save")" gsm.sav
win POST "/api/servers/$A/start" >/dev/null
wait_state "$A" running 40

step "over the storage limit (written by the game's own container)"
docker exec "$(container "$A")" sh -c 'mkdir -p /data/locked/in && touch /data/locked/in/x && chmod 0 /data/locked/in /data/locked && head -c 600M /dev/zero > /data/big'
wait_state "$A" disk_full 60
port "/api/servers/$A" | sed 's/^/     /'
has "start refused" "$(win POST "/api/servers/$A/start")" '"disk_full"'

step "deletion, with folders the game has locked"
win DELETE "/api/servers/$A"
[ -z "$(docker ps -aq --filter "label=gsm.server=$A")" ] && ok "container gone" || bad "container left"
[ ! -e "$T/data/servers/$A" ] && ok "folder gone" || bad "folder left"
has "list is empty" "$(port /api/servers)" '[]'
stat -c '     %a %U %n' "$T/data/servers.json"

step "-dev"
stop_app -TERM
start_app -dev
a=$(curl -m 5 -s -X POST -H "$X" "http://127.0.0.1:$PORT/api/servers/0123456789abcdef/start"); has "changes allowed on 127.0.0.1" "$a" '"not_found"'
a=$(curl -m 5 -s -X POST -H "$X" -H 'Host: evil.example' "http://127.0.0.1:$PORT/api/servers/0123456789abcdef/start"); has "not under another name" "$a" '"forbidden"'
a=$(cd "$T/run" && timeout 5 "$T/gsm" -dev -data "$T/none" -socket "$T/run/r.sock" 2>&1); has "refused as root" "$a" 'refused as root'

echo
[ "$FAILS" = 0 ] && echo "ALL OK" || echo "$FAILS FAILED"
exit $((FAILS > 0))
