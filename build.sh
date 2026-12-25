#!/bin/bash
# Build dist/gameservermanager.fpk:
#   1. test and compile the program for arm64 and amd64,
#   2. pack with fnpack, then fix file modes (fnpack on Windows packs scripts
#      as 0666).
#   ./build.sh                          on x86-64 Linux: downloads fnpack
#   FNPACK=/path/to/fnpack ./build.sh   elsewhere
# Needs Go and Python 3 (python3 or python).
set -e
cd "$(dirname "$0")"
FNPACK_URL=https://static2.fnnas.com/fnpack/fnpack-1.3.4-linux-amd64
FNPACK_SHA256=f1c8579c161b4dea79cbe193343a32a52b238a77312c73ade7672880408a0269

if [ ! -f src/go.mod ] || [ ! -f src/main.go ]; then echo "src/ is missing: there is no program to build." >&2; exit 1; fi

# On Windows python3 may be a stub that only opens the Store: run it to know.
PYTHON=""
for p in python3 python; do
  if "$p" -c "import sys; sys.exit(sys.version_info < (3, 9))" >/dev/null 2>&1; then PYTHON="$p"; break; fi
done
[ -n "$PYTHON" ] || { echo "Python 3.9 or later is needed." >&2; exit 1; }

if [ -z "${FNPACK:-}" ]; then
  [ "$(uname -sm)" = "Linux x86_64" ] || { echo "Set FNPACK to the path of fnpack." >&2; exit 1; }
  FNPACK="$PWD/.cache/${FNPACK_URL##*/}"
  if ! echo "$FNPACK_SHA256  $FNPACK" | sha256sum -c --status 2>/dev/null; then
    mkdir -p .cache
    curl -fsSL --retry 3 "$FNPACK_URL" -o "$FNPACK.new"
    echo "$FNPACK_SHA256  $FNPACK.new" | sha256sum -c -
    mv -f "$FNPACK.new" "$FNPACK"
  fi
  chmod +x "$FNPACK"
fi

version="$(sed -n 's/^version=//p' package/manifest)"
rm -rf package/app/bin
mkdir -p package/app/bin
(cd src && GOOS=linux go vet ./... && go test ./...)
for arch in arm64 amd64; do
  (cd src && CGO_ENABLED=0 GOOS=linux GOARCH=$arch \
    go build -trimpath -ldflags="-s -w -X main.version=$version" -o "../package/app/bin/gameservermanager-$arch" .)
done

(cd package && "$FNPACK" build --nosign)
mkdir -p dist
mv package/*.fpk dist/gameservermanager.fpk
"$PYTHON" -I tools/fixperms.py dist/gameservermanager.fpk
echo "Built dist/gameservermanager.fpk ($version)"
