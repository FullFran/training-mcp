# Food catalogue data

The public layer of the food catalogue (#119), embedded in the binary by
`internal/training/foodcatalog_data.go`. It holds nobody's data; a person's own
foods and aliases live in the database (migration 036).

| File | What it is | Edited by |
|---|---|---|
| `usda-sr-legacy.json` | USDA FoodData Central, SR Legacy, trimmed to energy, protein, carbohydrate, fat, fiber and portions, per 100 g | `cmd/foodcatalog-import` only |
| `names-es.json` | Spanish names and synonyms for some of those foods. A mapping beside the data: it changes no value | pull request |

## Pinned version

- Source: <https://fdc.nal.usda.gov/>, SR Legacy, release 2018-04 (the last one; USDA no longer updates it). U.S. government data published under CC0 1.0. USDA asks to be cited: U.S. Department of Agriculture, Agricultural Research Service. FoodData Central. fdc.nal.usda.gov.
- Download: `https://fdc.nal.usda.gov/fdc-datasets/FoodData_Central_sr_legacy_food_json_2018-04.zip`, SHA-256 `0fe8ae486a2c8eb42cb96413f058deb51863a46c8fb8eeb4b1fb45006dd338ef`
- JSON inside, SHA-256 `70d4235ae3a2bdf48a7b9eaa1286a83fa67b6f3270436c9ce8b008213f500129` (also recorded in the vendored file)
- Left out: baby foods, fast foods, restaurant foods and American Indian/Alaska Native foods

## Re-importing

The download is untrusted input: it is parsed as JSON and checked, never run.
Unzip it into a new, empty directory outside the repository, then from the root:

```sh
go run ./cmd/foodcatalog-import -in /path/to/FoodData_Central_sr_legacy_food_json_2018-04.json \
  -release 2018-04 -out internal/training/foodcatalogdata/usda-sr-legacy.json
```

## Spanish names

Each entry has the USDA id and its exact description, and the catalogue refuses
to load when they do not match. The tests also check that:

- no name or alias is used twice;
- a name without its state (raw, cooked) is not an alias when the catalogue has
  the food in another state too, and a raw food's name says so when USDA has it
  cooked or roasted, mapped or not. "arroz" and "cebolla" stay ambiguous on
  purpose.

Map a name only to a food that is the same one. Where USDA has no equivalent
(hake, serrano ham) there is no name, and the person saves it from its label.
