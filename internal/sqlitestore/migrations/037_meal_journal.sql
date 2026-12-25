-- The meal journal (#120). A meal belongs to a local calendar date; utc_offset
-- is the local clock's at its time, or at noon without one. An item keeps a
-- copy of the name, values and source it was logged with, so a later change to
-- the food catalogue never reaches it: food_id only says where they came from.
-- NULL is unknown, not zero; a NULL amount is an unknown portion. Items are in
-- id order. Targets are dated: a day's are the latest set at or before it.
-- AUTOINCREMENT: an undo or a message may name a row long after it is gone, so
-- its id is never given to another. Nothing existing changes.
CREATE TABLE meals (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 user_id INTEGER NOT NULL REFERENCES users(id),
 date TEXT NOT NULL CHECK (date GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]'),
 time TEXT NOT NULL DEFAULT '' CHECK (time = '' OR time GLOB '[0-2][0-9]:[0-5][0-9]'),
 utc_offset TEXT NOT NULL CHECK (utc_offset GLOB '[+-][0-9][0-9]:[0-9][0-9]'),
 type TEXT NOT NULL DEFAULT '' CHECK (type IN ('','breakfast','lunch','dinner','snack')),
 note TEXT NOT NULL DEFAULT '',
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL
);
CREATE INDEX meals_user_date ON meals(user_id, date);
CREATE TABLE meal_items (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 user_id INTEGER NOT NULL REFERENCES users(id),
 meal_id INTEGER NOT NULL REFERENCES meals(id),
 food_id TEXT NOT NULL DEFAULT '',
 name TEXT NOT NULL CHECK (name <> ''),
 amount REAL CHECK (amount > 0),
 unit TEXT NOT NULL DEFAULT '',
 quantity REAL CHECK (quantity >= 0),
 basis TEXT NOT NULL DEFAULT '' CHECK (basis IN ('','g','ml')),
 kcal REAL CHECK (kcal >= 0),
 protein_g REAL CHECK (protein_g >= 0),
 carbs_g REAL CHECK (carbs_g >= 0),
 fat_g REAL CHECK (fat_g >= 0),
 fiber_g REAL CHECK (fiber_g >= 0),
 carbs_include_fiber INTEGER NOT NULL CHECK (carbs_include_fiber IN (0,1)),
 approximate INTEGER NOT NULL CHECK (approximate IN (0,1)),
 source TEXT NOT NULL DEFAULT '',
 source_version TEXT NOT NULL DEFAULT '',
 CHECK ((amount IS NULL) = (unit = ''))
);
CREATE INDEX meal_items_meal ON meal_items(meal_id);
CREATE TABLE nutrition_goals (
 user_id INTEGER NOT NULL REFERENCES users(id),
 date TEXT NOT NULL CHECK (date GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]'),
 kcal REAL CHECK (kcal > 0),
 protein_g REAL CHECK (protein_g > 0),
 carbs_g REAL CHECK (carbs_g > 0),
 fat_g REAL CHECK (fat_g > 0),
 fiber_g REAL CHECK (fiber_g > 0),
 updated_at TEXT NOT NULL,
 PRIMARY KEY (user_id, date)
);
