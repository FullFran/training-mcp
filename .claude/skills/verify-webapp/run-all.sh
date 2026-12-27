#!/usr/bin/env bash
# Usage: run-all.sh [journey...]
# Builds once, runs each journey on its own freshly seeded instance, prints one
# line per journey, removes the scratch state and keeps the evidence.
set -uo pipefail
skill="$(cd "$(dirname "$0")" && pwd)"
[ -d "$skill/node_modules/playwright-core" ] || { echo "run-all.sh: run 'npm ci' in $skill first" >&2; exit 2; }
journeys=("$@")
[ ${#journeys[@]} -gt 0 ] || journeys=(a11y targets reflow structure contrast log-set dialogs motion console)

build="$("$skill/launch.sh" --build-only)" || { echo "run-all.sh: build failed" >&2; exit 2; }
trap 'rm -rf "$build"' EXIT
export VERIFY_BIN="$build/websrv.test"
export EVIDENCE="${EVIDENCE:-$skill/evidence/$(date +%Y%m%d-%H%M%S)-$$}"
mkdir -p "$EVIDENCE"
printf 'commit=%s\nsources=%s\n' "$(git -C "$skill" rev-parse --short HEAD 2>/dev/null || echo unknown)" "$("$skill/lib/sources.sh")" > "$EVIDENCE/build.txt"

status=0
for j in "${journeys[@]}"; do
  timeout 600 "$skill/journeys/$j.js" 2>&1 | tail -n 5 | tee -a "$EVIDENCE/summary.txt"
  [ "${PIPESTATUS[0]}" = 0 ] || status=1
done
echo "evidence: $EVIDENCE"
exit $status
