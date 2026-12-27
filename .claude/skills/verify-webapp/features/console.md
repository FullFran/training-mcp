# Clean console and loads

A page that logs an error or misses a file is broken even when it looks right.

## Behaviors
- `clean-console`: no browser console error and no uncaught error on any route or opened state.
- `own-requests`: no same-origin page or asset answers 4xx or 5xx or fails to load, and no write answers 5xx.

## Entry points
- Every route of `routes()` in `../lib/verify.js`, seeded and empty, and the opened states.

## Driving it
live-safe: no. It opens a seeded instance. Script: `journeys/console.js`.
- **Visit**: load each route, wait for it to settle, collect what was reported.

## Gotchas
- A refused form answers 4xx with its own page; only its GET loads and 5xx count.
- Loads cancelled by leaving a page are ignored.
- To see it fail, run it with `INJECT_JS` pointing to a script that logs `console.error("x")`.
