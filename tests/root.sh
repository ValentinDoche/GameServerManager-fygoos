#!/bin/bash
# The part of tests/integration.sh that needs root. It runs in its own mounts
# and processes, then in its own root folder: /vol1, /var/apps and the accounts
# are stand-ins in memory, /usr is read-only. Nothing of the machine is touched.
#   root.sh outside <empty folder> <unpacked package> <fake program>
set -u

if [ "${1:-}" = outside ]; then
  R="${2:?}"
  [ "$$" = 1 ] && [ -d "$R" ] && [ -z "$(ls -A "$R")" ] || { echo "FAIL not in a sandbox"; exit 1; }
  mount --make-rprivate / && mount -t tmpfs -o mode=755 tmpfs "$R" || exit 1
  mkdir -p "$R"/{usr,proc,dev,etc,run,root,var,vol1,test} && mkdir -m 1777 "$R/tmp" || exit 1
  mount --bind /usr "$R/usr" && mount -o remount,bind,ro "$R/usr" && mount -t proc proc "$R/proc" || exit 1
  for d in null zero urandom; do touch "$R/dev/$d" && mount --bind "/dev/$d" "$R/dev/$d" || exit 1; done
  ln -s /proc/self/fd "$R/dev/fd"
  for d in bin sbin lib lib64; do [ ! -e "/$d" ] || ln -s "usr/$d" "$R/$d"; done
  ln -s /run "$R/var/run"
  printf 'root:x:0:0::/root:/bin/sh\npackage:x:990:990::/:/usr/sbin/nologin\n' > "$R/etc/passwd"
  printf 'root:x:0:\npackage:x:990:\n' > "$R/etc/group"
  cp -a /etc/alternatives /etc/ld.so.cache "$R/etc/" 2>/dev/null
  if [ "${GSM_TEST_DOCKER:-}" = 1 ]; then
    touch "$R/run/docker.sock" && mount --bind /var/run/docker.sock "$R/run/docker.sock" || exit 1
  fi
  cp -r "$3" "$R/test/pkg" && cp "$4" "$R/test/fake" && cp "$(dirname "$0")"/*.sh "$R/test/" || exit 1
  touch "$R/test/sandbox"
  exec chroot "$R" /bin/bash /test/root.sh inside
fi

[ "${1:-}" = inside ] && [ -f /test/sandbox ] || { echo "Started by tests/integration.sh only."; exit 1; }
. /test/lib.sh
FAKE=/test/fake OUT=/test/out
APP=/vol1/@appcenter/gameservermanager VAR=/vol1/@appdata/gameservermanager SHARE=/vol1/@appshare/GameServers
HOME_DIR=/var/apps/gameservermanager CMD=/var/apps/gameservermanager/cmd
WEB=2000005190 GAME=2000005191 PACKAGE=990

# As FygoOS lays an app out, in the worst case: the user of the package owns
# the data and the shared folder (measured on FygoOS 1.2.1010).
lay_out() {
  mkdir -p "$OUT" "$APP" "$VAR" "$SHARE" "$HOME_DIR/shares"
  [ -d "$CMD" ] || cp -r /test/pkg/cmd "$CMD"
  ln -sfn "$APP" "$HOME_DIR/target"; ln -sfn "$VAR" "$HOME_DIR/var"; ln -sfn "$SHARE" "$HOME_DIR/shares/GameServers"
  unpack /test/pkg "$APP"
  chown -R $PACKAGE:$PACKAGE "$VAR" "$SHARE"
  chown -R root:root "$APP"; chmod 775 "$APP" # measured too
  chmod 700 "$SHARE"
}
as_web() { setpriv --reuid=$WEB --regid=$WEB --clear-groups "$@"; }
line() { grep "^$1 " "$APP/fake/calls" | tail -n 1; }
uninstall() { export TRIM_APP_STATUS=UNINSTALL wizard_delete_data="$1"; cmd uninstall_callback; }
export TRIM_APPDEST=$HOME_DIR/target TRIM_PKGVAR=$HOME_DIR/var TRIM_TEMP_LOGFILE=/tmp/err
export TRIM_APPNAME=gameservermanager TRIM_USERNAME=package TRIM_DATA_SHARE_PATHS=$SHARE

### Users and rights
lay_out; use_fake
check install_callback 0 "$(cmd install_callback)"
r="$(cmd main start)"; check start 0 "$r"; [ "$r" = 0 ] || dump
check status 0 "$(cmd main status)"
check "window answers" 200 "$(code)"
check "broker runs as root" 1 "$(line broker | grep -c 'uid=0 gid=0 ')"
check "web server: its own number, no group, no capability" 1 "$(line serve | grep -c "uid=$WEB gid=$WEB groups=\[\] capbnd=0000000000000000 ")"
check "broker is told both users" "$WEB $WEB $GAME $GAME" "$(arg broker web-uid) $(arg broker web-gid) $(arg broker game-uid) $(arg broker game-gid)"
check "folders of the broker belong to root" "0:0 700 0:0 711 0:0 700" "$(stat -c '%u:%g %a' "$SHARE/servers" "$VAR" "$VAR/broker" | xargs)"
check "folder of the web server is its own" "$WEB:$WEB 700" "$(stat -c '%u:%g %a' "$VAR/web")"
check "shared folder of the package user: given to root" "0:0 755" "$(stat -c '%u:%g %a' "$SHARE")"
check "shared folder: before and after in the log" 1 "$(logged "start: $SHARE given to root: before, owner $PACKAGE, group $PACKAGE, mode 700; after, owner 0, group 0, mode 755$")"
check "log: what the web server may do" "1 1 1" "$(logged "^.* ready: $SHARE: .* may: r-x$") $(logged "^.* ready: $SHARE/servers: .* may: ---$") $(logged "^.* ready: $VAR/broker: .* may: ---$")"
check "web server cannot read the broker's folder" no "$(yes as_web ls "$VAR/broker")"
check "web server cannot replace the broker's folder" no "$(yes as_web mv "$VAR/broker" "$VAR/broker2")"
check "web server cannot change the program" no "$(yes as_web sh -c "echo x >> $APP/bin/$BIN")"
check "web server cannot replace the program" no "$(yes as_web mv "$APP/bin" "$APP/bin2")"
check "web server cannot change the desktop entry" no "$(yes as_web sh -c "echo x >> $APP/ui/config")"
check "web server cannot write in the folder of the app" no "$(yes as_web touch "$APP/x")"
check "web server cannot replace app.sock" "no no no" "$(yes as_web rm -f "$APP/app.sock") $(yes as_web ln -sfn /tmp "$APP/app.sock") $(yes as_web mv "$APP/run" "$APP/run2")"
check "folder of the app: root, run/ for the web server only" "0:0 755 $WEB:$WEB 755" "$(stat -c '%u:%g %a' "$APP" "$APP/run" | xargs)"
check "window answers to a user we do not know" 200 "$(setpriv --reuid=33 --regid=33 --clear-groups curl -s -m 5 -o /dev/null -w '%{http_code}' --unix-socket "$APP/app.sock" http://x/app/gameservermanager/)"
for id in $WEB $GAME $((GAME + 1)); do
  check "probe: user $id, without any right" 1 "$(logged "probe: as $id:$id, groups $id, capabilities 0000000000000000, control=yes$")"
  check "probe: user $id gets nothing" "3 0" "$(logged "probe: as $id in .*: read-0644=no read-0600=no list=no create=no$") $(logged "probe: as $id in .*=yes")"
done
check "probe: nothing left" "" "$(find "$SHARE/servers" "$VAR/broker" -name '.probe*')"
check "web server cannot write to the servers" no "$(yes as_web touch "$SHARE/servers/x")"
check "logs for root only" 600 "$(stat -c %a "$VAR/broker.log" "$VAR/server.log" | sort -u)"
check "without Docker: started, said in the log" "$([ "${GSM_TEST_DOCKER:-}" = 1 ] && echo no || echo yes)" "$(yes grep -q 'Docker does not answer' "$VAR/scripts.log")"

# A process of the web user that calls itself the broker.
kill_program broker
setpriv --reuid=$WEB --regid=$WEB --clear-groups "$APP/bin/$BIN" broker -socket /tmp/x.sock -docker x -servers x -state /tmp -web-uid 1 -web-gid 1 -game-uid 1 -game-gid 1 >/dev/null 2>&1 &
false_broker=$!
for ((n = 0; n < 50; n++)); do [ "$(count broker)" = 1 ] && break; sleep 0.1; done
check "a broker that is not root is not the broker" "1 3" "$(count broker) $(cmd main status)"
kill -KILL "$false_broker"; wait "$false_broker" 2>/dev/null
check stop 0 "$(cmd main stop)"

refused() { # name, message
  check "$1: start refused" 1 "$(cmd main start)"
  check "$1: message" 1 "$(grep -c "$2" /tmp/err)"
  check "$1: said in the log" 1 "$(tail -n 1 "$VAR/scripts.log" | grep -c "error: .*${2#^}")"
  check "$1: no program" "0 0" "$(count broker) $(count serve)"
}
# The web server, then the first, one and the last of the 20 game servers.
for id in $WEB $GAME $((GAME + 7)) $((GAME + 19)); do
  echo "someone:x:$id:$id::/:/bin/sh" >> /etc/passwd
  refused "user $id taken" "number $id,.*already used"
  sed -i /someone/d /etc/passwd
  echo "someone:x:$id:" >> /etc/group
  refused "group $id taken" "number $id,.*already used"
  sed -i /someone/d /etc/group
done
echo "someone:x:$((GAME + 20)):$((GAME + 20))::/:/bin/sh" >> /etc/passwd
check "number after the last one taken: start" 0 "$(cmd main start)"
check "number after the last one taken: stop" 0 "$(cmd main stop)"
sed -i /someone/d /etc/passwd
broker_alone() { timeout 10 /test/real broker -socket "$VAR/x.sock" -docker /none -servers "$SHARE/servers" -state "$VAR/broker" -web-uid $WEB -web-gid $WEB -game-uid $GAME -game-gid $GAME 2>&1; }
# Each folder on the path is for root only: its owner, group, mode, and the text.
# The mode is the last one set: chown takes the sticky bit away.
open_to() { # name, folder, owner:group, mode
  local was; was="$(stat -c '%u:%g %a' "$2")"
  chown "$3" "$2" && chmod "$4" "$2"
  refused "$1" "^The folder $2 can be changed by others than root (owner ${3%:*}, group ${3#*:}, mode $4).*ls -ldn $2$"
  # A broker started without the script says the same.
  check "$1: broker" 1 "$(broker_alone | grep -c "the folder $2 can be changed by others than root")"
  chown "${was% *}" "$2" && chmod "${was#* }" "$2"
}
tar -xzOf /test/pkg/app.tgz "$(tar -tzf /test/pkg/app.tgz | grep "bin/$BIN$")" > /test/real && chmod 755 /test/real
# The shared folder itself is given to root, not what is in it. The broker alone
# still refuses it.
taken() { # name, owner:group, mode
  chown "$2" "$SHARE" && chmod "$3" "$SHARE"
  check "$1: broker" 1 "$(broker_alone | grep -c "the folder $SHARE can be changed by others than root")"
  r="$(cmd main start)"; check "$1: start" 0 "$r"; [ "$r" = 0 ] || dump
  check "$1: given to root" "0:0 755" "$(stat -c '%u:%g %a' "$SHARE")"
  check "$1: stop" 0 "$(cmd main stop)"
}
echo mine > "$SHARE/personal.txt"; chown 1000:1000 "$SHARE/personal.txt"
taken "shared folder of the package" $PACKAGE:$PACKAGE 700
taken "shared folder of the web server" $WEB:$WEB 700
taken "shared folder writable by any group" 0:64999 2770
taken "shared folder open to all" 0:0 777
check "shared folder: files in it keep their owner" 1000:1000 "$(stat -c %u:%g "$SHARE/personal.txt")"
chown $PACKAGE:$PACKAGE "$SHARE"; mount --bind "$SHARE" "$SHARE" && mount -o remount,bind,ro "$SHARE"
refused "shared folder that cannot be given to root" "^Cannot give the folder $SHARE to root (owner $PACKAGE,.*Read-only"
umount "$SHARE"
chmod 1777 "$(dirname "$SHARE")"
refused "shared folder of the package in a folder open to all" "^The folder $(dirname "$SHARE") can be changed by others"
chmod 755 "$(dirname "$SHARE")"; chown 0:0 "$SHARE"; chmod 755 "$SHARE"
open_to "folder above of another user" "$(dirname "$SHARE")" 1000:0 755
open_to "folder above, sticky, of another user" "$(dirname "$SHARE")" 1000:0 1777
chmod 1777 "$(dirname "$SHARE")"
r="$(cmd main start)"; check "folder above open to all but sticky, as /tmp: start" 0 "$r"; [ "$r" = 0 ] || dump
chmod 755 "$(dirname "$SHARE")"

# FygoOS may close a volume to numbers without an account: say which folder.
check "stop before the closed volume" 0 "$(cmd main stop)"
chmod 700 /vol1
refused "volume closed to the web server" "^User number $WEB, .*may not enter /vol1:"
check "volume closed to the web server: rights in the log" 1 "$(tail -n 60 "$VAR/scripts.log" | grep -c "start: /vol1: owner 0, group 0, mode 700, user $WEB may: ---")"
chmod 755 /vol1

# The socket is there a moment before the web server may use it.
mode broker-slow-rights
r="$(cmd main start)"; check "broker that opens its socket slowly: start" 0 "$r"; [ "$r" = 0 ] || dump
mode ""

### Upgrade
mkdir -p "$SHARE/servers/a1/world" "$SHARE/backups/a1" /vol1/other
echo world > "$SHARE/servers/a1/world/level.dat"
ln -s /vol1/other "$SHARE/servers/a1/link"
echo mine > "$SHARE/personal.txt"; echo mine > /vol1/other/file
chown -hR $GAME:$GAME "$SHARE/servers/a1"
cleanups="$(calls cleanup)"
cp -r /test/pkg /test/new
chown $PACKAGE:$PACKAGE "$SHARE"; chmod 700 "$SHARE" # as FygoOS may do
upgrade /test/new
check "upgrade: shared folder given to root again" "0:0 755" "$(stat -c '%u:%g %a' "$SHARE")"
check "upgrade: worlds kept, same owner" "world $GAME" "$(cat "$SHARE/servers/a1/world/level.dat") $(stat -c %u "$SHARE/servers/a1/world/level.dat")"
check "upgrade: settings kept" yes "$(yes [ -f "$VAR/broker/state.json" ])"
check "upgrade: no game server stopped" "$cleanups" "$(calls cleanup)"

### Uninstall
check "uninstall, keep" 0 "$(uninstall false)"
check "uninstall, keep: worlds and settings kept" "world yes" "$(cat "$SHARE/servers/a1/world/level.dat") $(yes [ -f "$VAR/broker/state.json" ])"
check "uninstall, keep: game servers removed" $((cleanups + 1)) "$(calls cleanup)"

check "start again" 0 "$(cmd main start)"
mode cleanup-error
check "game servers not removed: uninstall, delete" 0 "$(uninstall true)"
check "game servers not removed: worlds kept" world "$(cat "$SHARE/servers/a1/world/level.dat")"
check "game servers not removed: message" 1 "$(stderr_has '^Nothing deleted: a game server may still')"
mode ""

mv "$SHARE/backups" /vol1/other/backups && ln -s /vol1/other/backups "$SHARE/backups"
mkdir -p "$SHARE/servers/a1/mounted" && mount --bind /vol1/other "$SHARE/servers/a1/mounted"
check "folder mounted in servers: uninstall, delete" 0 "$(uninstall true)"
check "folder mounted in servers: not deleted" "world mine" "$(cat "$SHARE/servers/a1/world/level.dat") $(cat /vol1/other/file)"
check "backups is a link: not followed" "yes yes" "$(yes [ -L "$SHARE/backups" ]) $(yes [ -d /vol1/other/backups/a1 ])"
umount "$SHARE/servers/a1/mounted" && rm "$SHARE/backups" && mkdir -p "$SHARE/backups/a1"

check "start before the last uninstall" 0 "$(cmd main start)"
check "uninstall, delete" 0 "$(uninstall true)"
check "uninstall, delete: no message" "" "$(cat "$OUT/stderr")"
check "uninstall, delete: servers and backups gone, the rest kept" personal.txt "$(ls "$SHARE")"
check "uninstall, delete: settings gone" "" "$(ls -A "$VAR")"
check "uninstall, delete: target of a link kept" mine "$(cat /vol1/other/file)"
check "uninstall, delete: no program left" "0 0" "$(count broker) $(count serve)"

mkdir -p "$SHARE/servers/a1"
rm "$APP/bin/$BIN"
check "program gone: uninstall, delete" 0 "$(uninstall true)"
check "program gone: worlds kept" yes "$(yes [ -d "$SHARE/servers/a1" ])"

### The programs of the package
# A Docker of the sandbox, without containers, or with one that stays ("left").
docker_pid=""
stand_in() {
  local n
  [ -z "$docker_pid" ] || { kill "$docker_pid"; wait "$docker_pid" 2>/dev/null; }
  rm -f /run/docker.sock
  /test/fake docker /run/docker.sock "$@" & docker_pid=$!
  for ((n = 0; n < 50; n++)); do [ -S /run/docker.sock ] && return; sleep 0.1; done
}
lay_out
container=""
if [ "${GSM_TEST_DOCKER:-}" = 1 ]; then
  # A container of someone else must survive the stop and the uninstall.
  image="gsm-scripts-test:$RANDOM"
  tar -cC /test fake | docker import - "$image" >/dev/null
  container="$(docker run -d --network none "$image" /fake sleep)"
fi
r="$(cmd main start)"; check "package: start" 0 "$r"; [ "$r" = 0 ] || dump
check "package: status" 0 "$(cmd main status)"
check "package: window answers" "[23]..|403" "$(code)"
[ -n "$container" ] || check "package, no Docker: the window says so" 1 "$(curl -s -m 10 -H 'X-Trim-Isadmin: true' --unix-socket "$APP/app.sock" http://x/app/gameservermanager/api/runtime | grep -c '"reachable":false.*"canRead":true.*Docker is not reachable')"
check "package: users" "0 $WEB" "$(stat -c %u "/proc/$(pids broker)") $(stat -c %u "/proc/$(pids serve)")"
check "package: web server refuses root" "[1-9]|1[01].|12[0-3]" "$(timeout 10 "$APP/bin/$BIN" serve -socket /tmp/r.sock -broker "$VAR/broker.sock" -state /tmp -prefix /x >/dev/null 2>&1; echo $?)"
export TRIM_APP_STATUS=UPGRADE
check "package: upgrade" "0 0 0" "$(cmd main stop) $(cmd uninstall_callback) $(cmd main start)"
unset TRIM_APP_STATUS
if [ -z "$container" ]; then
  # What the program says when it cannot tell, or when a container is left: the
  # worlds must stay.
  check "package, no Docker: uninstall, delete" 0 "$(uninstall true)"
  check "package, no Docker: worlds and settings kept" "yes yes" "$(yes [ -d "$SHARE/servers/a1" ]) $(yes [ -d "$VAR/broker" ])"
  check "package, no Docker: message" 1 "$(stderr_has '^Docker does not answer')"
  stand_in left
  check "package, a container left: uninstall, delete" 0 "$(uninstall true)"
  check "package, a container left: worlds and settings kept" "yes yes" "$(yes [ -d "$SHARE/servers/a1" ]) $(yes [ -d "$VAR/broker" ])"
  check "package, a container left: message" 1 "$(stderr_has '^Some game servers could not be removed')"
  stand_in
  check "package: start with a Docker that answers" 0 "$(cmd main start)"
fi
check "package: uninstall, delete" 0 "$(uninstall true)"
check "package: nothing left but the user's file" "0 0 1" "$(count broker) $(count serve) $(find "$SHARE" "$VAR" -mindepth 1 | wc -l)"
if [ -n "$container" ]; then
  check "container of someone else still running" true "$(docker inspect -f '{{.State.Running}}' "$container")"
  docker rm -f "$container" >/dev/null; docker rmi "$image" >/dev/null
else
  echo "skip real Docker: GSM_TEST_DOCKER=1, on a throwaway machine only"
fi
finish "as root"
