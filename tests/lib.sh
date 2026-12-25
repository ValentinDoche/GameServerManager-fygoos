#!/bin/bash
# Shared by tests/integration.sh and tests/root.sh.
fails=0

check() { # name, expected (regex), actual
  if [[ "$3" =~ ^($2)$ ]]; then echo "ok   $1 ($3)"; else echo "FAIL $1: got '$3', want '$2'"; fails=$((fails + 1)); fi
}
yes() { if "$@" >/dev/null 2>&1; then echo yes; else echo no; fi; }

case "$(uname -m)" in aarch64|arm64) BIN=gameservermanager-arm64 ;; *) BIN=gameservermanager-amd64 ;; esac

# The folder of the running package is $APP, its data $VAR, its scripts $CMD.
cmd() { bash "$CMD/$1" "${@:2}" >"$OUT/stdout" 2>"$OUT/stderr"; echo $?; }
code() { curl -s -m 5 -o /dev/null -w '%{http_code}' --unix-socket "$APP/app.sock" "http://x/app/gameservermanager/"; }
calls() { grep -c "^$1 " "$APP/fake/calls"; } # runs of one command of the fake
arg() { sed -n "s/^$1 .* args=.*-$2 \([^ ]*\).*/\1/p" "$APP/fake/calls" | tail -n 1; }
mode() { echo "$1" > "$APP/fake/mode"; }
logged() { grep -c -- "$1" "$VAR/scripts.log"; }
stderr_has() { grep -c "$1" "$OUT/stderr"; }

# PIDs of one of our programs, found without the scripts.
pids() {
  local p args
  for p in $(find /proc/[0-9]*/exe -maxdepth 0 -lname "$APP/bin/gameservermanager-*" 2>/dev/null); do
    p="${p%/exe}"
    mapfile -d '' -t args 2>/dev/null < "$p/cmdline"
    [ "${args[1]:-}" != "$1" ] || echo "${p#/proc/}"
  done
}
count() { pids "$1" | wc -l; }
kill_program() { # verb: as a crash
  local n
  # shellcheck disable=SC2046
  kill -KILL $(pids "$1")
  for ((n = 0; n < 50; n++)); do [ "$(count "$1")" = 0 ] && return; sleep 0.1; done
}

# Unpack the package as FygoOS does, then put the fake in place of the program.
unpack() { # unpacked package, folder of the app
  rm -rf "${2:?}/bin" "${2:?}/ui"
  tar -xzf "$1/app.tgz" -C "$2" || exit 1
}
use_fake() {
  mkdir -p "$APP/bin" "$APP/fake"
  cp --remove-destination "$FAKE" "$APP/bin/$BIN" && chmod 755 "$APP/bin/$BIN"
  : >> "$APP/fake/calls"; : >> "$APP/fake/mode"
  chmod 666 "$APP/fake/calls"
}

dump() { echo "--- stderr"; cat "$OUT/stderr"; echo "--- logs"; tail -n 20 "$VAR"/*.log 2>/dev/null; }

# An upgrade, in the order measured on FygoOS 1.2.1202.
upgrade() { # unpacked new package
  local step r
  export TRIM_APP_STATUS=UPGRADE
  check "upgrade: old main stop" 0 "$(cmd main stop)"
  check "upgrade: new upgrade_init" 0 "$(CMD="$1/cmd"; cmd upgrade_init)"
  for step in uninstall_init uninstall_callback; do
    # Even if an answer of the uninstall form were there.
    check "upgrade: old $step" 0 "$(export wizard_delete_data=true; cmd "$step")"
  done
  rm -rf "${APP:?}/bin" "${APP:?}/ui"
  check "upgrade: new install_init, without bin" 0 "$(CMD="$1/cmd"; cmd install_init)"
  unpack "$1" "$APP"
  use_fake
  for step in install_callback upgrade_callback; do
    check "upgrade: new $step" 0 "$(CMD="$1/cmd"; cmd "$step")"
  done
  r="$(CMD="$1/cmd"; cmd main start)"
  check "upgrade: new main start" 0 "$r"; [ "$r" = 0 ] || dump
  unset TRIM_APP_STATUS
}

finish() {
  if [ "$fails" -eq 0 ]; then echo "All checks passed ($1)."; else echo "$fails check(s) failed ($1)."; exit 1; fi
}
