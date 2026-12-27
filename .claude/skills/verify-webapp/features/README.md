# Features of the phone web app

## Shared

- Seed data: see `../SKILL.md`, Launch. Today is 2026-01-14 and today's session has the routine `Torso A` with one `press banca` set.
- Driving: Chromium at 390x844 with touch, `es-ES`, dark scheme, service workers blocked.
- Routes checked (seeded and empty account): `/`, `/?modo=entrenar|planificar|progreso|tu`, `/plans`, `/review`, `/memory`, `/blocks`, `/meals`, `/catalogue`, `/landmarks`, `/import`, `/units/fix`, `/sessions/past`, `/coach/connectors`. Seeded only: `/s/{today}`, `/s/{today}?editar=1`, `/body/{id}`, `/meals/{id}`, `/progress/exercise?name=press+banca`. A new route must be added to `routes()` in `../lib/verify.js`.
- Opened states: the finish dialog, the entry sheet (empty account), the past-session form after the server rejects it, the meal form filled by hand.

## Index

| Feature | Journeys | Status |
|---|---|---|
| [Accessible pages](accessibility.md) | `a11y`, `structure`, `contrast` | driven 2026-12-27 f9a1a8e9 |
| [Phone layout](layout.md) | `targets`, `reflow` | driven 2026-12-27 f9a1a8e9 |
| [Logging a set](log-set.md) | `log-set` | driven 2026-12-27 f9a1a8e9 |
| [Dialogs and motion](dialogs-motion.md) | `dialogs`, `motion` | driven 2026-12-27 f9a1a8e9 |
| [Clean console and loads](console.md) | `console` | driven 2026-12-27 cb42f653 |

Not mapped yet: creating and editing routines, coach chat, connectors, meals, body measurements, import, the lb fix, review accept and undo. Their pages are only checked for accessibility and layout.

The known-defect baseline was run on a `git archive HEAD` copy of f9a1a8e9 (`../evidence/baseline-f9a1a8e9`); `build.txt` in each run records the sources it built.
