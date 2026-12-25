# Body measurements

Objective: the person can record skinfolds and circumferences over several messages or in the app, on any day, next to the bodyweight they already log, and compare them across years.
Branch: `feat/body-measurements` from `main` (626f507c). Delivery: one PR. Test runner: `go test ./internal/... ./cmd/...`. Closes #150, refs #45.

## Specs

- S1 (issue #150, verbatim): "Store user-scoped observations with local date, optional time, units and optional context (fasted, device, protocol, side, self-measured vs assisted, notes). Allow backdated and partial entries."
- S2 (issue #150, verbatim): "Weight in kg. Check #6 for existing weight storage and reuse it where available."
- S3 (issue #150, verbatim): "Skinfolds in mm by site (pectoral, abdominal, anterior thigh, triceps, medial calf, suprailiac, subscapular, midaxillary). Preserve repeated readings and expose the median per site."
- S4 (issue #150, verbatim): "Circumferences in cm by landmark (lower abdomen, navel, upper abdomen, neck, relaxed arm, flexed arm, mid-thigh, maximal calf, chest and hips). Keep distinct sites and muscle states separate."
- S5 (issue #150, verbatim): "Provide log, amend, delete and history operations via MCP and PWA with existing approval semantics. Return a stable record ID so follow-up messages can add readings without overwriting earlier ones. Resolve ambiguous dates/records explicitly."
- S6 (issue #150, verbatim): "Compare dates and show trends for individual readings and the sum of pectoral + abdominal + thigh skinfolds. Mark incomplete sums as unavailable."
- S7 (issue #150, verbatim): "Keep estimates separate from observations. Support storing method, formula version, inputs, units and provenance for body fat %, fat mass, fat-free mass, FFMI and skeletal muscle mass. Distinguish Jackson–Pollock 3-site + Siri, US Navy and Lee estimates. Never equate fat-free mass with skeletal muscle. Automatic calculation can follow separately."
- S8 (issue #150, verbatim): "Log weight, then skinfolds, then circumferences in separate turns without a workout. Reload in the PWA and verify a single complete record."
- S9 (issue #150, verbatim): "Retrying a write creates no duplicates. Intentional repeat readings and separate same-day assessments remain possible."
- S10 (issue #150, verbatim): "Correct one site without changing the others. Recompute or invalidate dependent estimates. Missing inputs stay missing."
- S11 (issue #150, verbatim): "Retrieve and compare historical records by date range, including partial records. No implicit carry-forward between dates."
- S12 (issue #150, verbatim): "Test user isolation, unit validation, persistence across restart and approval/rejection. Use synthetic fixtures only."

## Tasks

- [x] T1 (S1-S7, S9-S11) inline: migration 035, domain, store, undo. Commit 67c1c728.
- [x] T2 (S5, S7, S9, S12) inline: MCP tools, annotations, isolation cases. Commit f8ce4a51.
- [x] T3 (S5, S6, S8) inline: PWA Cuerpo form, records and changes; review labels and summaries. Commit e03980dd.
- [x] T4 inline: docs/tools.md, README. Commit f8ce4a51, e03980dd.

## Log

- L1 (2026-12-25, owner, verbatim): "vamos a continuar! haz triaje de issues y vamos a priorizar la ultima y a ver si podemos las de alimentacion"
- L2 (2026-12-25, owner, verbatim, accepting the proposal that weight stays one entry a day in `bodyweight`, skinfolds and circumferences get new tables joined by date, and automatic estimates come later): "vamos a ello! hazlo"
- L3 (2026-12-25): decisions. Logging on a date with one assessment adds to it, with none creates one, with several is refused naming their ids. An estimate keeps a snapshot of its inputs and is reported stale when a current value differs, so nothing is rewritten on a correction.
- L4 (2026-12-25): suite green in parallel shards (`go test ./...`, all packages). Phone-width captures with synthetic data found the date field black in the light theme and an unstyled time field; both fixed. S1-S12 covered by `bodymeasure_test.go` in sqlitestore, mcpsrv and websrv, and the isolation tables. Known limits: "fasted" cannot go back to unknown once said; the app adds readings, corrects and deletes, but estimates are entered only through the assistant.
- Risk: item 1 (migration 035, additive: three new tables, no existing row touched) and item 3 (`LogSets` now shares the idempotency helpers).
- L5 (2026-12-25): independent verifier. Migration 035 and `LogSets` pass. Six defects proven: a correction page opened earlier overwrote newer readings; saving it untouched flattened a multi-line note; a key reused with another stated date was replayed; ids of deleted assessments were reused; the web's changes ignored assessments past the latest 100; an estimate approved after its readings changed looked current. All fixed, each with a regression test; 035 was edited in place because it is unreleased. Also refused now: a correction without the side of a sided reading, and future dates. `go vet` and the whole suite (sharded) pass.
- L6 (2026-12-25): the automatic review of PR #151 found that reading ids could be reused, so undoing a log removed a later equal reading. Reproduced, fixed in migration 035 (unreleased) with AUTOINCREMENT, and covered by a regression test.
