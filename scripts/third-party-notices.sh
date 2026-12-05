#!/bin/sh
# Prints the license notices of every third-party component that ships in a
# Foldstow binary or image: Go modules linked into cmd/foldstow (any OS) and
# npm packages bundled into the web UI.
#
#   scripts/third-party-notices.sh          # both parts (needs Go and web/node_modules)
#   scripts/third-party-notices.sh go       # Go modules only
#   scripts/third-party-notices.sh web      # web UI packages only (needs node + pnpm)
#   WEB_NOTICES_FILE=f scripts/third-party-notices.sh   # use pre-generated web notices
set -eu
part="${1:-all}"
root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"

if [ "$part" = all ]; then
  echo "Foldstow includes third-party software under the licenses below."
  echo "Foldstow itself is licensed under the Apache License 2.0 (see LICENSE)."
  echo
fi

print_dir() { # $1 = name@version, $2 = directory
  found=0
  for f in "$2"/LICENSE* "$2"/LICENCE* "$2"/COPYING* "$2"/NOTICE* "$2"/license* "$2"/License*; do
    [ -f "$f" ] || continue
    if [ $found = 0 ]; then
      echo "================================================================================"
      echo "$1"
      echo "================================================================================"
    fi
    found=1
    echo "--- $(basename "$f")"
    cat "$f"
    echo
  done
  if [ $found = 0 ]; then
    echo "!! no license file found for $1" >&2
  fi
}

if [ "$part" = all ] || [ "$part" = go ]; then
  echo "## Go modules"
  echo
  for os in linux darwin windows; do
    GOOS=$os GOFLAGS=-mod=mod go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}}@{{.Version}}{{"\t"}}{{.Dir}}{{end}}{{end}}' ./cmd/foldstow
  done | sort -u | while IFS="	" read -r mod dir; do
    print_dir "$mod" "$dir"
  done
fi

if [ "$part" = all ] || [ "$part" = web ]; then
  echo "## Web UI packages"
  echo
  if [ -n "${WEB_NOTICES_FILE:-}" ]; then
    cat "$WEB_NOTICES_FILE" # produced earlier by scripts/web-notices.mjs (Docker build)
  else
    node "$root/scripts/web-notices.mjs"
  fi
fi
