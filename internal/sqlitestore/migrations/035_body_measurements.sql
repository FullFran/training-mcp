-- Body measurements (#150). Purely additive: three new per-user tables that
-- start empty. Weight stays in bodyweight, one entry a day, and is joined by
-- date when read.

-- body_assessments: one sitting of measurements on a local date. A date may
-- hold several. Context columns are NULL when the person did not say.
-- AUTOINCREMENT: a message may name an assessment long after it was deleted,
-- so its id is never given to another.
CREATE TABLE body_assessments (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	user_id INTEGER NOT NULL REFERENCES users(id),
	date TEXT NOT NULL CHECK (length(date) = 10),
	time TEXT CHECK (time IS NULL OR length(time) = 5),
	fasted INTEGER CHECK (fasted IN (0,1)),
	device TEXT CHECK (device <> ''),
	protocol TEXT CHECK (protocol <> ''),
	measured_by TEXT CHECK (measured_by IN ('self','assisted')),
	note TEXT CHECK (note <> ''),
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX body_assessments_user_date ON body_assessments(user_id, date);

-- body_readings: every reading as taken, repeats included. Skinfolds are in
-- mm and circumferences in cm. side '' means the person did not say.
-- AUTOINCREMENT: undo tells a reading from a later equal one by its id.
CREATE TABLE body_readings (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	user_id INTEGER NOT NULL REFERENCES users(id),
	assessment_id INTEGER NOT NULL REFERENCES body_assessments(id),
	kind TEXT NOT NULL CHECK (kind IN ('skinfold','circumference')),
	site TEXT NOT NULL CHECK (site <> ''),
	side TEXT NOT NULL DEFAULT '' CHECK (side IN ('','left','right')),
	value REAL NOT NULL CHECK (value > 0)
);
CREATE INDEX body_readings_assessment ON body_readings(assessment_id);
CREATE INDEX body_readings_user ON body_readings(user_id);

-- body_estimates: values derived from an assessment, never observations.
-- inputs is the JSON snapshot of what the value was computed from; an estimate
-- is stale when a snapshot no longer matches the current observation.
CREATE TABLE body_estimates (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	user_id INTEGER NOT NULL REFERENCES users(id),
	assessment_id INTEGER NOT NULL REFERENCES body_assessments(id),
	metric TEXT NOT NULL,
	value REAL NOT NULL,
	method TEXT NOT NULL,
	formula_version TEXT NOT NULL CHECK (formula_version <> ''),
	provenance TEXT NOT NULL DEFAULT '',
	inputs TEXT NOT NULL DEFAULT '[]',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	UNIQUE (assessment_id, metric, method, formula_version)
);
CREATE INDEX body_estimates_user ON body_estimates(user_id);
