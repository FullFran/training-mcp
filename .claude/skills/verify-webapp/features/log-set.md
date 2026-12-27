# Logging a set

During a workout one tap stores the next set, and the person knows when it did not.

## Behaviors
- `set-stored`: the logged weight and reps appear in the session history after a server restart.
- `set-offline`: with no network, a visible status or alert says the set was not saved.

## Entry points
- The check button on a set row of the workout screen (driven).
- The `Registrar una serie` / `Ajustar` sheet and the quick `Registrar` bar (not driven).

## Driving it
live-safe: no. It writes a set. Script: `journeys/log-set.js`.
Preconditions: seeded session with a pending set; marker values 83.5 and 91.5 absent.
- **Log**: `/?modo=entrenar`, fill `Peso`, `Reps`, `RPE` beside `Registrar serie N`, tap it. The POST answers 2xx.
- **Prove**: stop and start the server on the same data, open `/s/{today}`: `83.5 ... 5` is in the text.
- **Offline**: browser offline, fill 91.5, tap. An element with role `alert` or `status` matching `notSaved` is visible within 5s; the set is absent from history afterwards.

## Gotchas
- The message wording must match `NAMES.notSaved` in `lib/verify.js`.
- Service workers are blocked, so the offline page cache is not exercised.
