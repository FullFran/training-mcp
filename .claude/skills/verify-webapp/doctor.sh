#!/usr/bin/env bash
# Usage: doctor.sh RUN_DIR. Read-only: is this our instance, and the current build?
set -uo pipefail
skill="$(cd "$(dirname "$0")" && pwd)"
run="${1:?usage: doctor.sh RUN_DIR}"
fail() { echo "doctor: FAIL $*"; exit 1; }
[ -f "$run/pid" ] && [ -f "$run/ready.json" ] || fail "no running instance in $run"
pid="$(cat "$run/pid")"
[ "$(readlink "/proc/$pid/exe")" = "$(cat "$run/bin")" ] || fail "pid $pid is not the binary this run started"
url="$(sed -n 's/.*"seeded":"\([^"]*\)".*/\1/p' "$run/ready.json")"
code="$(curl -s -o /dev/null -w '%{http_code}' --max-time 5 "$url/")"
[ "$code" = 200 ] || fail "$url/ answered $code"
built="$(sed -n 's/^sources=//p' "$run/build")"
now="$("$skill/lib/sources.sh")"
[ "$built" = "$now" ] || fail "internal/websrv changed since launch; restart to test the current pages"
echo "doctor: OK pid=$pid url=$url $(tr '\n' ' ' < "$run/build")"
