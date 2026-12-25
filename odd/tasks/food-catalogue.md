# Food catalogue, first slice

Objective: the coach can look a food up by its Spanish name and get traceable values, or save one from its label, without inventing calories or macros.
Branch: `feat/food-catalogue`, stacked on `feat/body-measurements`. Delivery: one PR after #150. Test runner: `go test ./internal/... ./cmd/...`. Refs #119 (slice 1), #118.

## Specs

- S1 (issue #119, verbatim): "`search_food(query, locale?, limit?, filters?)`: food candidates, source, unit and concise nutrition summary. Support Spanish names/synonyms, brands only when provided by a licensed and reliable source, and avoid conflating raw/cooked foods."
- S2 (issue #119, verbatim): "`get_food(food_id)`: canonical item with calories, protein, carbohydrate, fat, fiber when available, raw reference units (e.g. per 100 g / serving), optional density/portion metadata, origin and last update; indicate missing values."
- S3 (issue #119, verbatim): "Handle portions and units dimensionally: weight vs volume vs serving sizes, cooking changes, nutrient rounding, unavailable nutrients; never infer exact grams from an image alone."
- S4 (issue #119, verbatim): "Deterministic import/versioned schema with audit trail and license/provenance documented."
- S5 (issue #119, verbatim): "Both read-only tools return bounded and useful results (top candidates) with stable IDs; tests for no hits, ambiguous products, same food prepared differently, Spanish synonym matching and per-100-g vs per-serving conversion."
- S6 (issue #119, verbatim): "No embedded OpenAI-dependent vector service, and no requirement to make a nutrition query over the network when local data is sufficient."
- S7 (issue #119, verbatim): "Add Spanish names as a *separate mapping layer*, not as unverifiable modifications to source composition."
- S8 (issue #119, verbatim): "**Copy on write.** Correcting a public entry copies it into the curated own catalogue, keeping the public source as its origin, and the own entry wins from then on."
- S9 (issue #119, verbatim): "**Personal foods stay personal**, as this issue already says: a person's own foods and aliases are never promoted silently to the shared catalogue."
- S10 (issue #119, verbatim): "A small benchmark of food-name precision and unit conversion correctness".

Out of this slice: Open Food Facts and brands (ODbL, separate delivery), the meal journal (#120), and FTS5, which the size of this data does not need.

## Tasks

- [x] T1 (S4, S6, S7) inline: USDA SR Legacy importer, vendored data, Spanish names. Commit 50fbf194.
- [x] T2 (S1-S3, S5, S8-S10) inline: domain (search, portions, own foods, aliases) and benchmark. Commit 50fbf194.
- [x] T3 (S8, S9) inline: migration 036, store, undo. Commit 1765ccad.
- [x] T4 (S1, S2, S8, S9) inline: MCP tools, review labels, isolation cases, docs. Commit 30416726.

## Log

- L1 (2026-12-25, owner, verbatim, accepting "sigo con el catálogo mínimo"): "vamos a ello! hazlo"
- L2 (2026-12-25): measured in the official USDA files. SR Legacy (2018-04): 7,793 foods, all with kcal, protein, carbohydrate and fat; fiber in 7,231. Foundation Foods (2026-10-29): 424 foods, kcal (nutrient 1008) in 95. Only SR Legacy is imported.
- L3 (2026-12-25): decisions. One entry per USDA record, with the Spanish name and synonyms as a mapping beside it. USDA carbohydrate includes fiber and a European label's does not, so every food says which it is. Grams and millilitres are never converted into each other.
- L4 (2026-12-25): evidence. `go vet` clean on each of the three commits on its own; the whole suite passed on the last one. The benchmark (S10) is `TestFoodNameBenchmark`. Exploring real queries showed boiled eggs matching boiled artichokes, so a shared state is no longer a match.
- L5 (2026-12-25): Risk: item 1 (migration 036, a new persisted format). Independent verification requested.
- L6 (2026-12-25): the independent verifier found migration 036 sound (upgrade from 035 keeps its rows) and proved nine defects, all fixed in 1b14d923: stale approvals of save_food and set_food_alias overwrote newer data; "tomate triturado" meant the puree; "seca" was not a state; bare names meant the raw food although USDA has it cooked; undo removed a food a later alias meant; an extreme per_amount broke later reads; impossible fiber was accepted; the docs said there are no brands; the approval summary left out portions, fiber and the food corrected. Stale approvals, the undo, the names and the limits have regression tests; the whole suite passed.
- L7 (2026-12-25): S4 checked: importing the official file again gives the vendored one byte for byte. S1's optional locale and filters are not built: both languages are always searched and own_only is the only filter.
- Known limit: a correction of a public food can be changed, but only undo removes it.
- L8 (2026-12-25): the automatic review of PR #152 found that a whole name two USDA foods share resolved to the first. Reproduced and fixed: it stays unresolved, with a regression test.
