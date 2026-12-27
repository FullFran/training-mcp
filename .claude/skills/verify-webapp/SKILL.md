---
name: verify-webapp
description: "Trigger: verify the phone web app, verify-webapp, check accessibility, axe, touch targets, reflow, contrast, prove a set is logged, after changing internal/websrv. Launch the real web app with seed data and drive it in Chromium."
license: MIT
metadata:
  author: "fullfran"
  version: "1.0"
---

## Activation Contract

Load after any change to `internal/websrv` (templates, static files, handlers) and before saying a screen works. It drives the phone web app as a user would and keeps evidence.

## Hard Rules

- All commands run from the repository root. `V=.claude/skills/verify-webapp`.
- Each run owns a `mktemp -d` run dir, random ports and a fresh database. Stop only through `$V/stop.sh <run dir>`, never by process name. [safety]
- Data is throwaway. The harness never touches a real database, account or network service. [safety]
- A failing journey is a finding. Do not weaken a check or edit product code to pass it. [safety]
- Journeys drive by role, accessible name and computed style. The names they rely on are in `NAMES` in `lib/verify.js`; when the copy changes on purpose, update them and the feature file.

## Launch

Once per checkout:

    (cd $V && npm ci --no-audit --no-fund)

Needs Go and Chromium at `~/.cache/ms-playwright/chromium-1255` (override with `CHROME_PATH`).

The real binary serves the web app only behind OAuth, with no dev bypass. `launch.sh` therefore builds `harness/serve_test.go` into the `websrv` test binary (`go test -c -overlay`, nothing is written into `internal/`) and serves the real handlers, templates and static files on `127.0.0.1:0` as a fixed user. What this does not cover: login, the session cookie, CSRF enforcement and the real coach and connectors (both are the package's fakes).

    RUN=$($V/launch.sh | tail -n 1)     # ready when it prints the run dir
    cat $RUN/ready.json                 # {"seeded": url, "empty": url, "pid": n}

- `seeded`: two routines, five past sessions, today's session with one set, bodyweight, one body assessment, one meal, one memory, one pending coach proposal. `seed.json` holds today's date and session id.
- `empty`: a second user (a real `users` row) with nothing, on the same server.
- The server clock starts at 2026-01-14 10:00 UTC on the first launch and runs from there. The browser keeps real time.
- `$V/launch.sh $RUN` after a stop restarts on the same data.
- The binary embeds the sources at build time: relaunch with a new run dir after changing the app.

## Doctor

Read-only. Run before driving by hand and after any unexpected failure.

    $V/doctor.sh $RUN

`OK` means the PID is the binary this run started, `/` answers 200 and `internal/websrv` has not changed since the build.

## Drive

All journeys, each on its own fresh instance (about 4 minutes):

    $V/run-all.sh                       # or: $V/run-all.sh reflow dialogs

One line per journey (`PASS` or `FAIL`, checks, failures, results path); exit 1 if any failed, 2 if the harness could not start. A single journey is also executable on its own: `$V/journeys/log-set.js`.

To see that a check notices a change, inject a script into every page of the browser (no product file is touched):

    echo 'addEventListener("DOMContentLoaded",()=>document.body.style.setProperty("transition","opacity 1s","important"))' > /tmp/break.js
    INJECT_JS=/tmp/break.js $V/journeys/motion.js      # must FAIL
    rm /tmp/break.js

For exploring by hand, open the `seeded` URL from `ready.json` in any browser.

Features and their journeys: `features/README.md`.

## Evidence

`$V/evidence/<timestamp>/` (override with `EVIDENCE=<dir>`), ignored by git:

- `summary.txt`: the lines printed by `run-all.sh`; `build.txt`: commit and a hash of the web sources.
- `<journey>/results.json`: `checks`, `failures` (where, message, offending elements by accessible name) and `notes` (what was skipped).
- `<journey>/*.png`: a screenshot of each failing page or state; `log-set` and `motion` keep every step.

The data is synthetic, so the evidence holds no secrets.

## Cleanup

`run-all.sh` and the journeys remove their run dirs. After a manual launch:

    $V/stop.sh $RUN --purge

Evidence is kept.
