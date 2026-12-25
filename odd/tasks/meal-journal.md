# Meal journal

Objective: a person logs, corrects and deletes meals from the coach or the app, and sees each day's intake, and their own targets if they set any, without invented numbers.
Branch: `feat/meal-journal`. Delivery: one PR for #120. Test runner: `go test ./internal/... ./cmd/...`. Refs #120, #118.

## Specs

All quotes are from issue #120.

- S1: "`meal` (stable ID, local date/time and timezone, free-text notes, optional meal type) with ordered `meal_items` (catalogue food ID or explicit manual item, amount + unit, source/version snapshot, optional user corrections)."
- S2: "Preserve nutritional totals per item and daily rollups from the stored quantities, not from model-generated prose. If an entry is approximate, display uncertainty/provenance."
- S3: "`nutrition_goals`: optional user-defined energy, protein and other daily targets; no speculative targets or implicit weight-loss recommendations. Use user-scoped storage."
- S4: "Strong semantics for grams, milliliters, servings and raw/cooked values; explicit local-day boundaries and DST behavior."
- S5: "PWA screen to review/correct/delete meals and see daily intake. Keep the training live session usable offline; nutrition cannot break recording sets."
- S6: "`log_meal`: one atomic meal with multiple items, idempotency key, and proposal status."
- S7: "`get_daily_nutrition(date?)`: intake totals, targets if explicitly configured, unknown portions and completeness flags."
- S8: "`get_nutrition_history(from?, to?)`: bounded date aggregates with missing-day distinction (not a false 0 intake)."
- S9: "`update_meal` and `delete_meal`: explicit, unambiguous edits/deletion via existing proposal/undo policy."
- S10: "`get_nutrition_goals` and `set_nutrition_goals`: consent-based preference/goal storage."
- S11: "Duplicate retry does not double-log a meal, and failed multi-item writes are atomic."
- S12: "Intake totals and target comparisons are correct for units and local dates; automated tests cover DST, missing days, unit mismatches, different preparation methods and corrected entries."
- S13: "Auth isolation and read-only/write annotation tests analogous to training tools."
- S14: "E2E: user says “Comí 150 g de arroz cocido y 2 huevos”, assistant retrieves candidates, disambiguates when needed, proposes the meal, and reports daily totals only when accepted."
- S15: "Historical measurements remain reproducible even if the food catalogue source is updated later."
- S16: "Existing training workouts, session timer and coach features keep passing regression tests."
- S17 (owner's comment on the issue): "For ambiguous quantities or food identities, get user clarification, do not guess grams or nutrients."

## Tasks

- [x] T1 (51ea5902) (S1-S4, S7, S8, S11, S12, S15) inline: domain, migration 037, store, undo.
- [x] T2 (246f6c60) (S6-S11, S13, S14, S17) inline: MCP tools, approval summaries, isolation cases, docs.
- [x] T3 (53839b89) (S2, S5, S16) inline: the app's Comidas page.

## Log

- L1 (2026-12-25, owner, verbatim, answering "Lo siguiente es el diario de comidas (#120), que ya puede apoyarse en este catálogo."): "hazlo!"
- L2 (2026-12-25): decisions. An item stores its values when it is logged, so later catalogue changes never reach it. Totals add only known values and name the nutrients some item lacks. Targets are dated: a past day is compared with the targets it had. Seven tools, none of them a generic dispatcher.
- L3 (2026-12-25): independent review of migration 037 and the journal. No migration, isolation or atomicity defect. Eight findings fixed in 6f382642: a deletion approved late took items added since; a stale targets form cleared newer targets; "2.000" was read as 2; saving an unchanged portion took today's catalogue values; a false warning for hand-written items without an amount; the wrong error for a removed item; a retry did not say its meal had been deleted; year 0 returned 500. The approval summary now also shows an approximate item without an amount, and carbohydrates that include fibre.
- L4 (2026-12-25): full suite, `go vet` and `gofmt` clean on 6f382642. The page was walked in a headless browser at 390 px before those fixes, not after.
