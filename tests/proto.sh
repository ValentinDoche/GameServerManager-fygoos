#!/bin/bash
# Plays the app for real, in its two processes: the broker as root, the web
# server as a user without any group. One game, from its installation to its
# removal, through the Unix socket as the FygoOS gateway would, the refusals,
# both processes killed under a running game, and the cleanup of the removal.
# Needs Docker and root. Touches only its own folder and the containers of its
# servers. "cleanup" removes the containers of the app whoever made them: that
# step is skipped when there are others than ours.
#   GOOS=linux CGO_ENABLED=0 go build -o ../.cache/gsm .   (in src/)
#   timeout 3000 bash tests/proto.sh .cache/gsm
set -u
BIN=$(readlink -f "${1:?usage: proto.sh <binary>}")
PORT=${PORT:-18500}
GAME=${GAME:-14000}
WEB_UID=${WEB_UID:-64190}
GAME_UID=${GAME_UID:-64200} # the first of 20
OTHER_UID=64191
DOCKER_SOCK=/var/run/docker.sock
PRE=/app/gameservermanager

[ "$(id -u)" = 0 ] || { echo "run as root"; exit 2; }
T=$(mktemp -d -p /var/tmp gsm-proto.XXXXXX)
[ -n "$T" ] && [ -d "$T" ] || exit 2
WEB=''
BROKER=''
SSE=''
IDS=''
FAILS=0

cleanup() {
  for p in $SSE $WEB $BROKER; do kill "$p" 2>/dev/null && wait "$p" 2>/dev/null; done
  for i in $IDS; do
    docker rm -f "gsm-test-$i" >/dev/null 2>&1
    docker ps -aq --filter "label=gsm.managed=true" --filter "label=gsm.server=$i" | xargs -r docker rm -f >/dev/null
    docker network ls -q --filter "label=gsm.managed=true" --filter "label=gsm.server=$i" | xargs -r docker network rm >/dev/null
  done
  [ "$FAILS" = 0 ] || { echo "--- log of the broker"; tail -30 "$T/broker.log"; echo "--- log of the web server"; tail -30 "$T/web.log"; }
  case $T in /var/tmp/gsm-proto.??????) rm -rf "$T" ;; esac
}
trap cleanup EXIT

step() { printf '\n== %s\n' "$*"; }
ok() { echo "ok   $*"; }
bad() { echo "FAIL $*"; FAILS=$((FAILS + 1)); }
has() { case $2 in *"$3"*) ok "$1" ;; *) bad "$1: no '$3' in: $(tail -c 600 <<<"$2")" ;; esac; }

cp "$BIN" "$T/gsm" && chmod 755 "$T/gsm" && chmod 711 "$T"
mkdir "$T/share" "$T/private" "$T/private/web" "$T/run" "$T/run/web" && chmod 711 "$T/share" "$T/private" "$T/run"
chown $WEB_UID:$WEB_UID "$T/private/web" "$T/run/web" && chmod 700 "$T/private/web"
printf 'port_access=false\nport=%s\n' "$PORT" >"$T/run/settings"
SERVERS=$T/share/servers
APPSOCK=$T/run/web/app.sock
BSOCK=$T/run/broker.sock

as() { local u=$1; shift; setpriv --reuid "$u" --regid "$u" --clear-groups --no-new-privs "$@"; }
start_broker() { # docker socket
  "$T/gsm" broker -socket "$BSOCK" -docker "${1:-$DOCKER_SOCK}" -servers "$SERVERS" -state "$T/private/broker" \
    -web-uid $WEB_UID -web-gid $WEB_UID -game-uid $GAME_UID -game-gid $GAME_UID 2>>"$T/broker.log" &
  BROKER=$!
  for _ in $(seq 50); do curl -m 5 -fs --unix-socket "$BSOCK" http://b/v1/templates >/dev/null && return; sleep 0.1; done
  bad "the broker does not answer"; exit 1
}
start_web() { # extra flags
  # exec: $! must be the server itself, it gets killed by PID
  (exec setpriv --reuid $WEB_UID --regid $WEB_UID --clear-groups --no-new-privs \
    "$T/gsm" serve -socket "$APPSOCK" -broker "$BSOCK" -state "$T/private/web" "$@") 2>>"$T/web.log" &
  WEB=$!
  for _ in $(seq 50); do win GET /api/servers | grep -q '^\[' && return; sleep 0.1; done
  bad "the web server does not answer"; exit 1
}
stop() { kill "$1" "$2"; wait "$2" 2>/dev/null; }

# The FygoOS window: root on the socket, admin header.
win() { curl -m 5 -s --unix-socket "$APPSOCK" -H 'X-Trim-Isadmin: true' -H 'X-Requested-With: gameservermanager' -X "$1" ${3:+-d "$3"} "http://x$PRE$2"; }
watch() { curl -m "$1" -sN --unix-socket "$APPSOCK" -H "X-Trim-Isadmin: ${3:-true}" "http://x$PRE/api/servers/$2/console"; }
state() { win GET "/api/servers/$1" | sed 's/.*"state":"\([a-z_]*\)".*/\1/'; }
wait_state() { # id state seconds
  local s last=''
  for _ in $(seq $(($3 * 4))); do
    s=$(win GET "/api/servers/$1" | grep -o '"state":"[a-z_]*"\(,"progress":{[^}]*}\)\?')
    [ "$s" = "$last" ] || echo "     $s"
    last=$s
    case $s in *"\"$2\""*) ok "state $2"; return 0 ;; esac
    sleep 0.25
  done
  bad "state $2 never came"; win GET "/api/servers/$1"; return 1
}
create() { # json -> NEW
  local a; a=$(win POST /api/servers "$1"); echo "     $a"
  NEW=$(echo "$a" | sed -n 's/^{"id":"\([0-9a-f]\{16\}\)".*/\1/p')
  IDS="$IDS $NEW"
}
container() { docker ps -aq --no-trunc --filter label=gsm.role=game --filter "label=gsm.server=$1"; }

step "two processes, and what each may do"
start_broker
start_web
echo "     broker: $(ps -o uid=,gid=,supgrp=,args= -p "$BROKER" | cut -c1-90)"
echo "     web:    $(ps -o uid=,gid=,supgrp=,args= -p "$WEB" | cut -c1-90)"
stat -c '     %a %u:%g %n' "$BSOCK" "$APPSOCK" "$T/private/broker" "$T/private/web" "$SERVERS"
has "the web server is an ordinary user in no group" "$(ps -o uid=,supgrp= -p "$WEB" | tr -s ' ')" "$WEB_UID -"
D() { local u=$1; shift; as "$u" curl -m 5 -sS -w ' %{http_code}' "$@" 2>&1; }
a=$(D $WEB_UID --unix-socket $DOCKER_SOCK http://d/version); echo "     $a"; has "that user cannot open the Docker socket" "$a" 'Could not connect'
a=$(D $WEB_UID --unix-socket "$BSOCK" http://b/v1/runtime); echo "     $a"; has "it can talk to the broker" "$a" ' 200'
for u in $OTHER_UID $GAME_UID; do a=$(D $u --unix-socket "$BSOCK" http://b/v1/runtime); echo "     $a"; has "uid $u cannot" "$a" 'Could not connect'; done
chmod 666 "$BSOCK"
a=$(D $OTHER_UID --unix-socket "$BSOCK" http://b/v1/runtime); echo "     $a"
case $a in *' 200') bad "answered to uid $OTHER_UID" ;; *) ok "refused by its uid too, when the mode of the socket lets it in" ;; esac
has "and the broker says so" "$(cat "$T/broker.log")" "connection refused to uid $OTHER_UID"
chmod 600 "$BSOCK"
as $WEB_UID ls "$T/private/broker" >/dev/null 2>&1 && bad "the web server reads the registry" || ok "the registry is closed to the web server"
a=$("$T/gsm" serve -socket "$T/run/r.sock" -broker "$BSOCK" -state "$T/none" 2>&1); has "serve refuses root" "$a" 'refused as root'
a=$(as $WEB_UID "$T/gsm" broker -socket "$T/r" -servers "$T/s" -state "$T/b" -web-uid 1 -web-gid 1 -game-uid 2 -game-gid 2 2>&1); has "broker wants root" "$a" 'must run as root'
a=$("$T/gsm" broker -socket "$T/run/web/b.sock" -servers "$SERVERS" -state "$T/private/broker" -web-uid $WEB_UID -web-gid $WEB_UID -game-uid $GAME_UID -game-gid $GAME_UID 2>&1)
echo "     $a"; has "broker refuses a folder that the web server could replace" "$a" "$T/run/web"
has "the window of an admin" "$(win GET /api/runtime | tee /dev/stderr)" '"reachable":true,"canEdit":true'
ss -Hltnp | grep "pid=$WEB," && bad "a TCP port is open" || ok "no TCP port"

step "the broker, asked by root, refuses what is not a verb"
V() { local w=$1 want=$2; shift 2; local a; a=$(curl -m 5 -s --path-as-is -w ' %{http_code}' --unix-socket "$BSOCK" "$@"); echo "     $a"; has "$w" "$a" "$want"; }
Q='"template":"openttd","variables":{"SERVER_NAME":"x"},"ports":{"SERVER_PORT":14009},"cpu":1,"memory_mb":384,"disk_mb":768'
for f in '"image":"alpine"' '"binds":["/:/host"]' '"cmd":["sh"]' '"privileged":true' '"network":"host"'; do V "field $f" 400 -X PUT -d "{$Q,$f}" http://b/v1/servers/0123456789abcdef; done
V "id ../" 404 -L -X POST http://b/v1/servers/../../etc/start
V "unknown server" '"not_found"' -X POST http://b/v1/servers/0123456789abcdef/start
V "unknown verb" 404 -X POST http://b/v1/servers/0123456789abcdef/exec
V "Docker API" 404 http://b/containers/json

step "creation and installation"
create "{\"name\":\"My town\",\"template\":\"openttd\",\"cpu\":1.5,\"memory_mb\":384,\"disk_mb\":768,\"ports\":{\"SERVER_PORT\":$GAME},\"variables\":{\"SERVER_NAME\":\"My town\"}}"
A=$NEW
[ -n "$A" ] || { bad "not created"; exit 1; }
wait_state "$A" stopped 1200 || exit 1

step "start, console, command"
curl -m 900 -sN --unix-socket "$APPSOCK" -H "X-Trim-Isadmin: true" "http://x$PRE/api/servers/$A/console" >"$T/sse" & SSE=$!
win POST "/api/servers/$A/start" >/dev/null
wait_state "$A" running 40 || exit 1
win POST "/api/servers/$A/command" '{"command":"server_info"}'
win POST "/api/servers/$A/command" '{"command":"say \"hello from the window\""}'
for _ in $(seq 20); do grep -q 'hello from the window' <(grep stdout "$T/sse") && break; sleep 0.25; done
grep -A2 '^id:' "$T/sse" | grep '^data' | tail -8 | sed 's/^/     /'
has "answer of the game in the SSE stream" "$(grep stdout "$T/sse")" 'Current/maximum clients:'
has "chat in the SSE stream" "$(grep stdout "$T/sse")" 'hello from the window'
kill $SSE; wait $SSE 2>/dev/null; SSE=''
ss -Hlntu "sport = :$GAME" | sed 's/^/     /'

step "hardening, as Docker sees it"
C=$(container "$A")
I=$(docker inspect -f 'User={{.Config.User}} CapDrop={{.HostConfig.CapDrop}} CapAdd={{.HostConfig.CapAdd}} SecurityOpt={{.HostConfig.SecurityOpt}} Privileged={{.HostConfig.Privileged}} ReadonlyRootfs={{.HostConfig.ReadonlyRootfs}} NanoCpus={{.HostConfig.NanoCpus}} Memory={{.HostConfig.Memory}} MemorySwap={{.HostConfig.MemorySwap}} Pids={{.HostConfig.PidsLimit}} Net={{.HostConfig.NetworkMode}} Restart={{.HostConfig.RestartPolicy.Name}} Tty={{.Config.Tty}} Mounts={{range .Mounts}}[{{.Type}} {{.Source}} {{.Destination}} rw={{.RW}}]{{end}} Ports={{json .HostConfig.PortBindings}} Labels={{json .Config.Labels}}' "$C")
echo "     $I"
for w in "User=$GAME_UID:$GAME_UID " 'CapDrop=[ALL] CapAdd=<no value> ' 'SecurityOpt=[no-new-privileges] ' 'Privileged=false ReadonlyRootfs=true ' \
  'NanoCpus=1500000000 Memory=402653184 MemorySwap=402653184 Pids=256 ' "Net=$(docker network inspect -f '{{.Id}}' "gsm-$A") " "Mounts=[bind $SERVERS/$A /data rw=true] "; do has "$w" "$I" "$w"; done
P=$(docker exec "$C" sh -c 'grep -hE "^(Uid|CapEff|CapBnd|NoNewPrivs|Seccomp):" /proc/1/status | tr "\n" " "; cat /sys/fs/cgroup/cpu.max /sys/fs/cgroup/memory.max /sys/fs/cgroup/pids.max | tr "\n" " "; ls /var/run/docker.sock 2>&1; touch /x 2>&1')
echo "$P" | sed 's/^/     /'
has "no capability in the container" "$P" 'CapEff:	0000000000000000'
N=$(docker network inspect -f '{{.Name}} {{.Driver}} icc={{index .Options "com.docker.network.bridge.enable_icc"}} bridge={{index .Options "com.docker.network.bridge.name"}} labels={{json .Labels}} containers={{len .Containers}}' "gsm-$A"); echo "     $N"
has "a network of its own" "$N" "gsm-$A bridge icc=false"
echo "     processes of the game: $(docker top "$C" -eo pid,uid,args | tail -n +2 | tr -s ' ' | tr '\n' ';')"
sleep 11
U=$(win GET "/api/servers/$A" | grep -o '"usage":{[^}]*}'); echo "     $U"
has "usage is measured" "$U" '"memory_mb":'

step "both processes are killed under a running game, which is found again"
stop -9 "$WEB"
has "web killed: container still running" "$(docker inspect -f '{{.State.Running}} {{.State.StartedAt}}' "$C" | tee "$T/before")" true
stop -9 "$BROKER"
start_broker "$T/no-docker.sock"
start_web
a=$(win DELETE "/api/servers/$A"); echo "     $a"; has "no deletion while Docker does not answer" "$a" '"engine_unavailable"'
[ -d "$SERVERS/$A/app" ] && ok "folder untouched" || bad "folder deleted"
stop -TERM "$BROKER"
a=$(win GET /api/runtime); echo "     $a"; has "without the broker, the window says so" "$a" '"broker_unavailable"'
start_broker
wait_state "$A" running 15
stop -TERM "$WEB"; start_web
wait_state "$A" running 10
has "same container" "$(container "$A")" "$C"
has "never restarted" "$(docker inspect -f '{{.State.Running}} {{.State.StartedAt}}' "$C")" "$(cat "$T/before")"
H=$(watch 2 "$A")
has "history is back" "$H" 'Current/maximum clients:'
win POST "/api/servers/$A/command" '{"command":"getdate"}'; sleep 1
H=$(watch 2 "$A" | grep '^data' | tail -4); echo "$H" | sed 's/^/     /'
has "a command still works" "$H" '"Date: '

step "what others than admins see"
for path in "" "/$A" "/$A/console"; do
  a=$(curl -m 3 -s --unix-socket "$APPSOCK" -H 'X-Trim-Isadmin: false' "http://x$PRE/api/servers$path"); echo "     $a"; has "nothing in the window of another user: servers$path" "$a" '"forbidden"'
done

step "refusals"
R() { local w=$1; shift; local a; a=$(curl -m 5 -s -w ' %{http_code}' "$@"); echo "     $a"; has "$w" "$a" "$W"; }
S=(--unix-socket "$APPSOCK"); X='X-Requested-With: gameservermanager'; ADM='X-Trim-Isadmin: true'
W='"bad_origin"' R "from the page of another site" "${S[@]}" -X POST -H "$X" -H "$ADM" -H 'Origin: https://evil.example' "http://x/api/servers/$A/stop"
W='"bad_origin"' R "said by the browser" "${S[@]}" -X POST -H "$X" -H "$ADM" -H 'Sec-Fetch-Site: cross-site' "http://x/api/servers/$A/stop"
W='"forbidden"' R "window without the admin header" "${S[@]}" -X POST -H "$X" "http://x/api/servers/$A/stop"
W='"forbidden"' R "admin header twice" "${S[@]}" -X POST -H "$X" -H "$ADM" -H "$ADM" "http://x/api/servers/$A/stop"
W='"missing_header"' R "without X-Requested-With" "${S[@]}" -X POST -H "$ADM" "http://x/api/servers/$A/stop"
a=$(as $OTHER_UID curl -m 5 -s "${S[@]}" -X POST -H "$X" -H "$ADM" "http://x/api/servers/$A/stop"); has "another local user on the socket" "$a" '"forbidden"'
W=' 404' R "id with ../" "${S[@]}" --path-as-is -X DELETE -H "$X" -H "$ADM" "http://x/api/servers/../../etc"
W=' 404' R "id with %2e%2e%2f" "${S[@]}" -X DELETE -H "$X" -H "$ADM" "http://x/api/servers/%2e%2e%2f%2e%2e%2fetc"
B() { local a; a=$(win POST /api/servers "$2"); echo "     $a"; has "$1" "$a" "\"$3\""; }
B "port of another server" "{\"name\":\"B\",\"template\":\"openttd\",\"ports\":{\"SERVER_PORT\":$GAME}}" port_taken
BUSY=$(ss -Hltn | awk '{n=split($4,a,":"); if (a[n]>1024) {print a[n]; exit}}')
[ -n "$BUSY" ] && B "port in use on the host" "{\"name\":\"B\",\"template\":\"openttd\",\"ports\":{\"SERVER_PORT\":$BUSY}}" port_taken
B "too many cores" '{"name":"B","template":"openttd","cpu":4096}' bad_cpu
B "too little memory" '{"name":"B","template":"openttd","memory_mb":1}' bad_memory
B "more memory than the NAS has left" "{\"name\":\"B\",\"template\":\"openttd\",\"ports\":{\"SERVER_PORT\":$((GAME + 1))},\"memory_mb\":$(($(awk '/MemTotal/{print int($2/1024)}' /proc/meminfo) - 100))}" over_memory
B "too much storage" '{"name":"B","template":"openttd","disk_mb":999999999}' bad_disk
B "shell in a variable" '{"name":"B","template":"openttd","variables":{"SERVER_NAME":"$(id)"}}' bad_variable
W2=$(win DELETE "/api/servers/$A"); has "delete while running" "$W2" '"must_stop"'
has "nothing changed" "$(state "$A")" running

step "a flood of refusals does not fill the logs"
flood() { # name, user, log, curl options
  local n; n=$(as "$2" timeout 60 curl -s -o /dev/null -w '%{http_code}\n' "${@:4}" | grep -c '^4'); echo "     $n refusals, $(stat -c %s "$3") bytes in the log"
  [ "$n" = 20000 ] && [ "$(stat -c %s "$3")" -lt 100000 ] && ok "$1" || bad "$1"
}
flood "any local user, to the web server" $OTHER_UID "$T/web.log" "${S[@]}" -X POST -H "$X" -H 'Origin: https://evil.example' 'http://x/api/servers/[1-20000]/start'
flood "the web server, to the broker" $WEB_UID "$T/broker.log" --unix-socket "$BSOCK" -X POST 'http://b/v1/servers/[1-20000]/start'

step "a folder that was replaced is never mounted"
win POST "/api/servers/$A/stop" >/dev/null
wait_state "$A" stopped 40
mkdir "$T/target" && mv "$SERVERS" "$SERVERS.old" && mkdir "$SERVERS" && ln -s "$T/target" "$SERVERS/$A"
has "a link instead of the folder: refused" "$(win POST "/api/servers/$A/start")" '"start_failed"'
rm "$SERVERS/$A" && mkdir "$SERVERS/$A"
has "another folder: refused" "$(win POST "/api/servers/$A/start")" '"start_failed"'
[ -z "$(container "$A")$(ls -A "$T/target" "$SERVERS/$A" | grep -v :)" ] && ok "no container, nothing written there" || bad "it ran"
grep 'was replaced' "$T/broker.log" | tail -1 | cut -c1-200 | sed 's/^/     /'
rm -r "$SERVERS" && mv "$SERVERS.old" "$SERVERS"
chmod 770 "$T/share"
has "a parent open to a group: refused" "$(win POST "/api/servers/$A/start")" '"start_failed"'
chmod 711 "$T/share"
win POST "/api/servers/$A/start" >/dev/null
wait_state "$A" running 40

step "clean stop, then start from the save"
win POST "/api/servers/$A/stop" >/dev/null
wait_state "$A" stopped 40
grep -qi 'sigterm\|did not stop' "$T/broker.log" && bad "needed a SIGTERM" || ok "stopped on its own command"
has "exit code 0" "$(win GET "/api/servers/$A")" '"exitCode":0'
has "the game saved" "$(ls "$SERVERS/$A/save")" gsm.sav
win POST "/api/servers/$A/start" >/dev/null
wait_state "$A" running 40

step "over the storage limit (written by the game's own container)"
# The broker is killed first, and finds the server again. Then the folder is
# replaced by a link under the running game: the measure must not follow it.
stop -9 "$BROKER"; start_broker
mkdir "$T/decoy" && mv "$SERVERS" "$SERVERS.old" && mkdir "$SERVERS" && ln -s "$T/decoy" "$SERVERS/$A"
docker exec "$(container "$A")" sh -c 'mkdir -p /data/locked/in && touch /data/locked/in/x && chmod 0 /data/locked/in /data/locked && head -c 600M /dev/zero > /data/big'
t=$SECONDS
wait_state "$A" disk_full 60
t=$((SECONDS - t)); [ $t -le 20 ] && ok "stopped $t s after the write" || bad "stopped only $t s after the write"
rm -r "$SERVERS" && mv "$SERVERS.old" "$SERVERS"
win GET "/api/servers/$A" | sed 's/^/     /'
has "start refused" "$(win POST "/api/servers/$A/start")" '"disk_full"'

step "deletion, with folders the game has locked"
win DELETE "/api/servers/$A"
[ -z "$(docker ps -aq --filter "label=gsm.server=$A")" ] && ok "container gone" || bad "container left"
[ -z "$(docker network ls -q --filter "label=gsm.server=$A")" ] && ok "network gone" || bad "network left"
[ ! -e "$SERVERS/$A" ] && ok "folder gone" || bad "folder left"
has "list is empty" "$(win GET /api/servers)" '[]'
step "the audit log"
stat -c '     %a %u %n' "$T/private/web/"* "$T/private/broker/"*
cut -c1-170 "$T/private/web/audit.log" | tail -5 | sed 's/^/     /'
grep -q 'hello from the window' "$T/private/web/audit.log" && bad "a typed command is in the audit log" || ok "no typed command in it"

step "-dev"
stop -TERM "$WEB"
start_web -dev -settings "$T/run/settings"
DEV=http://127.0.0.1:$PORT/api/servers/0123456789abcdef/start
for _ in $(seq 50); do curl -m 5 -s "http://127.0.0.1:$PORT/api/runtime" >/dev/null && break; sleep 0.1; done
a=$(curl -m 5 -s -X POST -H "$X" "$DEV"); has "changes allowed on 127.0.0.1" "$a" '"not_found"'
a=$(curl -m 5 -s -X POST -H "$X" -H 'Host: evil.example' "$DEV"); has "not under another name" "$a" '"forbidden"'

step "cleanup, as the removal of the app does"
create "{\"name\":\"Last\",\"template\":\"openttd\",\"memory_mb\":384,\"disk_mb\":768,\"ports\":{\"SERVER_PORT\":$GAME}}"
Z=$NEW
wait_state "$Z" stopped 1200
win POST "/api/servers/$Z/start" >/dev/null
wait_state "$Z" running 40
stop -TERM "$WEB"; stop -TERM "$BROKER"; WEB=''; BROKER=''
has "both stopped: container still running" "$(docker inspect -f '{{.State.Running}}' "$(container "$Z")")" true
others=$(docker ps -aq --filter label=gsm.managed=true | xargs -r docker inspect -f '{{index .Config.Labels "gsm.server"}}' | grep -v "^$Z\$")
if [ -n "$others" ]; then bad "SKIPPED: containers of somebody else's servers are here: $others"; else
  docker network create --label gsm.managed=true --label "gsm.server=$Z" "gsm-test-$Z" >/dev/null
  docker run -d --rm --name "gsm-test-$Z" --network "gsm-test-$Z" --entrypoint sleep "$(docker inspect -f '{{.Config.Image}}' "$(container "$Z")")" 300 >/dev/null
  a=$("$T/gsm" cleanup -docker $DOCKER_SOCK -timeout 60s 2>&1; echo "exit code $?"); echo "$a" | sed 's/^/     /'
  has "a network that somebody else's container still uses: exit code 1" "$a" 'exit code 1'
  has "and it is named" "$a" "still there: network gsm-$Z"
  docker rm -f "gsm-test-$Z" >/dev/null
  a=$("$T/gsm" cleanup -docker $DOCKER_SOCK -timeout 60s 2>&1; echo "exit code $?"); echo "$a" | sed 's/^/     /'
  has "nothing left: exit code 0" "$a" 'exit code 0'
  [ -z "$(docker ps -aq --filter label=gsm.managed=true)" ] && ok "no container left" || bad "container left"
  [ -z "$(docker network ls -q --filter label=gsm.managed=true)" ] && ok "no network left" || bad "network left"
  has "the game saved before" "$(ls "$SERVERS/$Z/save")" gsm.sav
fi
a=$("$T/gsm" cleanup -docker "$T/no-docker.sock" 2>&1; echo " exit code $?"); echo "     $a"; has "without Docker: exit code 2" "$a" 'exit code 2'

echo
[ "$FAILS" = 0 ] && echo "ALL OK" || echo "$FAILS FAILED"
exit $((FAILS > 0))
