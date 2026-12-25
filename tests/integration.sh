#!/bin/bash
# Integration test of the package scripts, played the way FygoOS does: install,
# start, status, failed starts, upgrade, stop, uninstall.
#   tests/integration.sh [package.fpk] [fake program]
#
# As a user (first): with a fake program (tests/fake), which records how it is
# run; built here with Go when it is not given.
# As root (then, sudo): tests/root.sh, in a root folder and a process list of
# its own: real users and rights, real deletion in a stand-in volume, and the
# programs of the package itself, without Docker.
# GSM_TEST_DOCKER=1, as root, also gives it the real Docker: the uninstall then
# removes EVERY container of Game Server Manager of this machine. Only for a
# throwaway machine, such as a CI runner.
set -u
HERE="$(cd "$(dirname "$0")" && pwd)"
PKG="${1:-dist/gameservermanager.fpk}" FAKE="${2:-}"
. "$HERE/lib.sh"
W="$(readlink -f "$(mktemp -d)")" && [ -n "$W" ] && [ -d "$W" ] || exit 1
APP="$W/app" VAR="$W/var" CMD="$W/pkg/cmd" OUT="$W/out" SHARE="$W/share/GameServers"

cleanup() {
  local p
  for p in $(pids serve) $(pids broker); do kill -KILL "$p" 2>/dev/null; done
  rm -rf "${W:?}"
}
trap cleanup EXIT

if [ -z "$FAKE" ]; then
  command -v go >/dev/null || { echo "FAIL Go is needed to build tests/fake, or give a built one"; exit 1; }
  FAKE="$W/fake-program"
  CGO_ENABLED=0 go build -o "$FAKE" "$HERE/fake/main.go" || exit 1
fi
FAKE="$(readlink -f "$FAKE")"
mkdir -p "$W/pkg" "$APP" "$OUT" "$SHARE"
tar -xzf "$PKG" -C "$W/pkg" || { echo "FAIL cannot extract $PKG"; exit 1; }

if [ "$(id -u)" = 0 ]; then
  echo "As root: the checks that need it, in a sandbox. Run this test as a user too."
  mkdir "$W/root"
  # The mounts and the processes end with it.
  unshare --mount --pid --fork --kill-child bash "$HERE/root.sh" outside "$W/root" "$W/pkg" "$FAKE"
  exit
fi

export TRIM_APPDEST="$APP" TRIM_PKGVAR="$VAR" TRIM_TEMP_LOGFILE="$W/err" TRIM_APPNAME=gameservermanager
export TRIM_DATA_SHARE_PATHS="$SHARE" TRIM_API_TOKEN=secret

### The package
manifest() { sed -n "s/^$1 *= *//p" "$W/pkg/manifest"; }
check "no CRLF in cmd/*" 0 "$(grep -l $'\r' "$CMD"/* | wc -l)"
check "cmd/main is executable" yes "$(yes [ -x "$CMD/main" ])"
check "no service_port" "" "$(manifest service_port)"
check "changelog of 250 characters at most" yes "$(yes [ "$(manifest changelog | wc -m)" -le 251 ])"
check "no wizard/config without a setting" no "$(yes [ -e "$W/pkg/wizard/config" ])"
check "no form says failed" 0 "$(cat "$W"/pkg/wizard/* | grep -ci failed)"
check "deleting is not the default" 1 "$(grep -c '"initValue": "false"' "$W/pkg/wizard/uninstall")"
unpack "$W/pkg" "$APP"
for a in amd64 arm64; do check "program for $a" yes "$(yes [ -x "$APP/bin/gameservermanager-$a" ])"; done
check "version of the program" yes "$(yes grep -qF "$(manifest version)" <<< "$("$APP/bin/$BIN" version 2>&1)")"
use_fake

### Install and start
cp "$APP/ui/config" "$W/entry"
check install_init 0 "$(cmd install_init)"
check install_callback 0 "$(cmd install_callback)"
check "desktop entry of the scripts = of the package" yes "$(yes cmp "$W/entry" "$APP/ui/config")"
check "desktop entry for administrators only" 1 "$(grep -c '"allUsers": false' "$APP/ui/config")"
check "status before the start" 3 "$(cmd main status)"

export TRIM_DATA_SHARE_PATHS="$W/missing/GameServers"
check "start without the shared folder: refused" 1 "$(cmd main start)"
check "start without the shared folder: message" 1 "$(grep -c 'shared folder was not found' "$W/err")"
check "start without the shared folder: said in the log" "1 1" "$(logged "shared folder: not found, FygoOS says \"$W/missing/GameServers\"") $(logged 'error: .*shared folder was not found')"
check "start without the shared folder: no program" 0 "$(count broker)"
check "start without the shared folder: no other folder" no "$(yes [ -e "$VAR/servers" ])"
export TRIM_DATA_SHARE_PATHS="$SHARE"

mkdir "$W/elsewhere" && ln -s "$W/elsewhere" "$SHARE/servers"
check "start with a link in place of servers: refused" 1 "$(cmd main start)"
rm "$SHARE/servers"
chmod 777 "$SHARE"
check "start with a shared folder open to all: refused" 1 "$(cmd main start)"
check "start with a shared folder open to all: message" 1 "$(grep -c "^The folder $SHARE can be changed by others than root (owner .*mode 777.*ls -ldn $SHARE$" "$W/err")"
check "start with a shared folder open to all: no program" 0 "$(count broker)"
check "start with a shared folder open to all: said in the log" "1 1" "$(logged "start: $SHARE: owner $(id -u), group [0-9]*, mode 777, ") $(logged "error: The folder $SHARE can be changed by others")"
chmod 755 "$SHARE"

r="$(cmd main start)"; check start 0 "$r"; [ "$r" = 0 ] || dump
dir="$SHARE/x"
while [ "$dir" != / ]; do
  dir="$(dirname "$dir")"
  check "log: rights of $dir" "[1-9]" "$(logged "start: $dir: $(stat -c 'owner %u, group %g, mode %a' "$dir"), ")"
done
check "log: says if Docker answers" yes "$(yes [ "$(logged 'start: Docker \(answers\|does not answer\)')" -ge 1 ])"
check "log: end of the start" 1 "$(logged 'start: both programs are running')"
check "log: for its owner only, no token" "600 0" "$(stat -c %a "$VAR/scripts.log") $(logged secret)"
check status 0 "$(cmd main status)"
check "window answers" 200 "$(code)"
check "broker: servers folder" "$SHARE/servers" "$(arg broker servers)"
check "broker: state folder" "$VAR/broker" "$(arg broker state)"
check "broker: docker socket" /var/run/docker.sock "$(arg broker docker)"
check "web and games: two users" yes "$(yes [ "$(arg broker web-uid)" != "$(arg broker game-uid)" ])"
check "web server: its socket, behind the link" "$APP/run/app.sock run/app.sock" "$(arg serve socket) $(readlink "$APP/app.sock")"
check "web server: broker socket" "$VAR/broker.sock" "$(arg serve broker)"
check "web server: state folder" "$VAR/web" "$(arg serve state)"
check "web server: prefix" /app/gameservermanager "$(arg serve prefix)"
check "no option for local trials" 0 "$(grep -cE -e ' -(dev|settings)' "$CMD/main")"
check "no variable of FygoOS in the programs" 0 "$(grep -cE 'env=[^ ]*(TRIM|wizard)' "$APP/fake/calls")"
check "private folders" "700 700" "$(stat -c %a "$VAR/broker" "$VAR/web" | xargs)"
check "nothing but servers in the shared folder" servers "$(ls "$SHARE")"
check "lock not kept by the programs" yes "$(yes flock -n "$VAR/lock" true)"

before="$(pids broker) $(pids serve)"
check "second start" 0 "$(cmd main start)"
check "second start: same programs" "$before" "$(pids broker) $(pids serve)"

### Two starts at once, and programs that end or hang
check stop 0 "$(cmd main stop)"
check "status after stop" 3 "$(cmd main status)"
check "no program left" "0 0" "$(count broker) $(count serve)"
check "sockets removed" "no no no" "$(yes [ -L "$APP/app.sock" ]) $(yes [ -e "$APP/run/app.sock" ]) $(yes [ -e "$VAR/broker.sock" ])"
check "stop: no game server stopped" 0 "$(calls cleanup)"
check "second stop" 0 "$(cmd main stop)"

bash "$CMD/main" start >/dev/null 2>&1 & one=$!
bash "$CMD/main" start >/dev/null 2>&1 & two=$!
wait "$one"; a=$?; wait "$two"; b=$?
check "two starts at once" "0 0" "$a $b"
check "two starts at once: one of each program" "1 1" "$(count broker) $(count serve)"

kill_program serve
check "web server killed: stale socket present" yes "$(yes [ -S "$APP/app.sock" ])"
check "web server killed: status" 3 "$(cmd main status)"
check "web server killed: start" 0 "$(cmd main start)"
check "web server killed: window answers" 200 "$(code)"
check "web server killed: one of each program" "1 1" "$(count broker) $(count serve)"
kill_program broker
check "broker killed: status" 3 "$(cmd main status)"
check "broker killed: start" 0 "$(cmd main start)"
check "broker killed: one of each program" "1 1" "$(count broker) $(count serve)"

# A binary replaced under the running programs: they are still found.
old="$(pids broker) $(pids serve)"
use_fake
check "binary replaced: status" 0 "$(cmd main status)"
check "binary replaced: start" 0 "$(cmd main start)"
check "binary replaced: old programs ended" "" "$(for p in $old; do [ ! -d "/proc/$p" ] || echo "$p"; done)"
check "binary replaced: one of each program" "1 1" "$(count broker) $(count serve)"
check "stop after it" 0 "$(cmd main stop)"

for m in broker-exits broker-no-socket serve-exits serve-no-socket; do
  mode "$m"
  check "$m: start refused" 1 "$(cmd main start)"
  check "$m: message" 1 "$(grep -c 'did not start. See' "$W/err")"
  check "$m: said in the log" 1 "$(tail -n 1 "$VAR/scripts.log" | grep -c 'error: .* did not start. See')"
  check "$m: nothing left" "0 0 no no" "$(count broker) $(count serve) $(yes [ -L "$APP/app.sock" ]) $(yes [ -e "$VAR/broker.sock" ])"
done
mode serve-ignores-term
check "web server that ignores the stop: start" 0 "$(cmd main start)"
check "web server that ignores the stop: stop" 0 "$(cmd main stop)"
check "web server that ignores the stop: ended" "0 0" "$(count broker) $(count serve)"
mode ""

### Logs and links
head -c 1100000 /dev/zero | tr '\0' x > "$VAR/server.log"
inode="$(stat -c %i "$VAR/server.log")"
check "start with a large log" 0 "$(cmd main start)"
check "large log copied" 1100000 "$(stat -c %s "$VAR/server.log.1")"
check "large log emptied, same file" "$inode yes" "$(stat -c %i "$VAR/server.log") $(yes [ "$(stat -c %s "$VAR/server.log")" -lt 1000 ])"
echo mine > "$W/target"
mv "$APP/ui/config" "$W/config.bak" && ln -s "$W/target" "$APP/ui/config"
check "desktop entry that is a link: refused" 1 "$(cmd upgrade_callback)"
check "desktop entry that is a link: target untouched" mine "$(cat "$W/target")"
rm "$APP/ui/config" && mv "$W/config.bak" "$APP/ui/config"

### Upgrade: nothing removed, no game server stopped
mkdir -p "$SHARE/servers/a1/world" "$SHARE/backups/a1"
echo world > "$SHARE/servers/a1/world/level.dat"
echo backup > "$SHARE/backups/a1/1.tar.gz"
echo mine > "$SHARE/personal.txt"
echo '{"kept":1}' > "$VAR/broker/servers.json"
files() { (cd "$W" && find share var -type f ! -name '*.log' | sort); }
before="$(files)" cleanups="$(calls cleanup)"
mkdir "$W/new" && tar -xzf "$PKG" -C "$W/new"
upgrade "$W/new"
check "upgrade: no file removed" "" "$(diff <(echo "$before") <(files))"
check "upgrade: no game server stopped" "$cleanups" "$(calls cleanup)"
check "upgrade: window answers" 200 "$(code)"
check "upgrade: desktop entry" yes "$(yes cmp "$W/entry" "$APP/ui/config")"

### Uninstall. This folder is not in a volume: even "Delete" must refuse to
### touch it. Never loosen that guard for a test.
uninstall() { export wizard_delete_data="$1"; cmd uninstall_callback; }
before="$(files)" cleanups="$(calls cleanup)"
check "uninstall, keep" 0 "$(uninstall false)"
check "uninstall, keep: programs ended" "0 0" "$(count broker) $(count serve)"
check "uninstall, keep: game servers removed" $((cleanups + 1)) "$(calls cleanup)"
check "uninstall, keep: says where the worlds are" 1 "$(grep -c "kept in the GameServers shared folder: $SHARE" "$OUT/stdout")"
check "uninstall, keep: nothing deleted" "" "$(diff <(echo "$before") <(files))"
check "uninstall, no answer" 0 "$(cmd uninstall_callback)"
check "uninstall, no answer: nothing deleted" "" "$(diff <(echo "$before") <(files))"
check "uninstall, delete" 0 "$(uninstall true)"
check "uninstall, delete: folders outside a volume refused" 2 "$(stderr_has '^Unexpected folder, nothing deleted')"
check "uninstall, delete: nothing deleted" "" "$(diff <(echo "$before") <(files))"

finish "as a user; the checks that need root were not run"
