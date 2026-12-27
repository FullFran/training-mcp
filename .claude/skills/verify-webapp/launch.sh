#!/usr/bin/env bash
# Usage: launch.sh [--build-only] [RUN_DIR]
# Builds the harness binary (unless VERIFY_BIN points to one), starts it on the
# data in RUN_DIR (a new mktemp dir by default), waits for ready.json and prints
# RUN_DIR. Launching again on the same RUN_DIR restarts on the same data.
set -euo pipefail
skill="$(cd "$(dirname "$0")" && pwd)"
repo="$(cd "$skill/../../.." && pwd)"

build_only=0
if [ "${1:-}" = "--build-only" ]; then build_only=1; shift; fi
run="${1:-$(mktemp -d "${TMPDIR:-/tmp}/verify-webapp.XXXXXX")}"
mkdir -p "$run/gotmp"

bin="${VERIFY_BIN:-}"
if [ -z "$bin" ]; then
  bin="$run/websrv.test"
  if [ ! -x "$bin" ]; then
    printf '{"Replace":{"%s":"%s"}}\n' "$repo/internal/websrv/zz_verify_webapp_test.go" "$skill/harness/serve_test.go" > "$run/overlay.json"
    (cd "$repo" && GOTMPDIR="$run/gotmp" GOFLAGS=-mod=readonly go test -c -overlay="$run/overlay.json" -o "$bin" ./internal/websrv) >&2
  fi
fi
if [ "$build_only" = 1 ]; then echo "$run"; exit 0; fi

if [ -f "$run/pid" ] && kill -0 "$(cat "$run/pid")" 2>/dev/null; then
  echo "launch.sh: $run already has a running instance" >&2; exit 1
fi
rm -f "$run/stop" "$run/ready.json"
printf '%s\n' "$bin" > "$run/bin"
printf 'commit=%s\nsources=%s\n' \
  "$(git -C "$repo" rev-parse --short HEAD 2>/dev/null || echo unknown)" "$("$skill/lib/sources.sh")" > "$run/build"
VERIFY_DIR="$run" nohup "$bin" -test.run '^TestVerifyWebappServe$' -test.v -test.timeout 30m > "$run/server.log" 2>&1 &
echo $! > "$run/pid"

for _ in $(seq 1 300); do
  [ -f "$run/ready.json" ] && { echo "$run"; exit 0; }
  kill -0 "$(cat "$run/pid")" 2>/dev/null || break
  sleep 0.1
done
echo "launch.sh: server not ready; last log lines:" >&2
tail -n 20 "$run/server.log" >&2
kill "$(cat "$run/pid")" 2>/dev/null || true
exit 1
