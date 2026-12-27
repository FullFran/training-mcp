#!/usr/bin/env bash
# Usage: stop.sh RUN_DIR [--purge]
# Stops the instance recorded in RUN_DIR (stop file first, then its PID only).
# --purge also removes RUN_DIR. Evidence lives elsewhere and is kept.
set -euo pipefail
run="${1:?usage: stop.sh RUN_DIR [--purge]}"
[ -d "$run" ] || { echo "stop.sh: no such run dir: $run" >&2; exit 1; }
if [ -f "$run/pid" ]; then
  pid="$(cat "$run/pid")"
  touch "$run/stop"
  for _ in $(seq 1 50); do kill -0 "$pid" 2>/dev/null || break; sleep 0.1; done
  # Signal only if the PID still belongs to the binary this run started.
  if kill -0 "$pid" 2>/dev/null && [ "$(readlink "/proc/$pid/exe")" = "$(cat "$run/bin")" ]; then
    kill "$pid"
  fi
  rm -f "$run/pid"
fi
if [ "${2:-}" = "--purge" ]; then
  [ -f "$run/build" ] || [ -f "$run/overlay.json" ] || { echo "stop.sh: not a run dir, not removing: $run" >&2; exit 1; }
  rm -rf "$run"
fi
