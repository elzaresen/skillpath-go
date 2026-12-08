CREATE TABLE IF NOT EXISTS profiles (
    id               INTEGER PRIMARY KEY,
    name             TEXT    NOT NULL UNIQUE,
    years_experience REAL    NOT NULL DEFAULT 0,
    goal_kind        TEXT    NOT NULL DEFAULT '',
    goal_text        TEXT    NOT NULL DEFAULT '',
    created_at       TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

CREATE TABLE IF NOT EXISTS settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS profile_skills (
    profile_id INTEGER NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
    skill_id   INTEGER NOT NULL,
    level      INTEGER NOT NULL CHECK (level BETWEEN 1 AND 5),
    years      REAL    NOT NULL DEFAULT 0,
    PRIMARY KEY (profile_id, skill_id)
);

-- What the current goal requires, as produced by the last gap analysis.
CREATE TABLE IF NOT EXISTS targets (
    profile_id INTEGER NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
    skill_id   INTEGER NOT NULL,
    level      INTEGER NOT NULL,
    reason     TEXT    NOT NULL DEFAULT '',
    source     TEXT    NOT NULL,
    PRIMARY KEY (profile_id, skill_id)
);

-- Manual adjustments to the gap analysis.
CREATE TABLE IF NOT EXISTS overrides (
    profile_id INTEGER NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
    skill_id   INTEGER NOT NULL,
    action     TEXT    NOT NULL CHECK (action IN ('add', 'remove')),
    level      INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (profile_id, skill_id)
);

CREATE TABLE IF NOT EXISTS steps (
    id           INTEGER PRIMARY KEY,
    profile_id   INTEGER NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
    position     INTEGER NOT NULL,
    skill_id     INTEGER NOT NULL,
    from_level   INTEGER NOT NULL,
    target_level INTEGER NOT NULL,
    title        TEXT    NOT NULL,
    detail       TEXT    NOT NULL DEFAULT '',
    hours        INTEGER NOT NULL DEFAULT 0,
    status       TEXT    NOT NULL CHECK (status IN ('todo', 'done')),
    source       TEXT    NOT NULL,
    done_at      TEXT
);

CREATE INDEX IF NOT EXISTS steps_profile ON steps(profile_id, position);
