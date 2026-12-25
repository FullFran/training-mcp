-- A person's own layer of the food catalogue (#119): the foods they saved and
-- the names they use. The public layer (USDA) is embedded in the binary. Both
-- are keyed by the folded name (training.FoldExerciseName). Values are as
-- given, for per_amount of basis; NULL is unknown, not zero. portions is a
-- JSON array of {name, amount in basis}. corrects is the public food
-- ("usda:<id>") an own one replaces, empty for a new food; one food corrects
-- it at most. AUTOINCREMENT: an alias or a message may name a food long after
-- it is gone, so its id is never given to another. An alias's food_id is
-- resolved on every read. Nothing existing changes.
CREATE TABLE foods (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 user_id INTEGER NOT NULL REFERENCES users(id),
 match_key TEXT NOT NULL CHECK (match_key <> ''),
 name TEXT NOT NULL CHECK (name <> ''),
 basis TEXT NOT NULL CHECK (basis IN ('g','ml')),
 per_amount REAL NOT NULL CHECK (per_amount > 0),
 kcal REAL CHECK (kcal >= 0),
 protein_g REAL CHECK (protein_g >= 0),
 carbs_g REAL CHECK (carbs_g >= 0),
 fat_g REAL CHECK (fat_g >= 0),
 fiber_g REAL CHECK (fiber_g >= 0),
 carbs_include_fiber INTEGER NOT NULL CHECK (carbs_include_fiber IN (0,1)),
 portions TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(portions) AND json_type(portions) = 'array'),
 source TEXT NOT NULL CHECK (source <> ''),
 corrects TEXT NOT NULL DEFAULT '',
 updated_at TEXT NOT NULL,
 UNIQUE (user_id, match_key)
);
CREATE UNIQUE INDEX foods_corrects ON foods(user_id, corrects) WHERE corrects <> '';
CREATE TABLE food_aliases (
 user_id INTEGER NOT NULL REFERENCES users(id),
 match_key TEXT NOT NULL CHECK (match_key <> ''),
 alias TEXT NOT NULL CHECK (alias <> ''),
 food_id TEXT NOT NULL CHECK (food_id <> ''),
 updated_at TEXT NOT NULL,
 PRIMARY KEY (user_id, match_key)
);
