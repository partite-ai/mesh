-- +goose Up

-- A boundary is stored as what it is made of, rather than as the document it
-- was written as. Rules and modifications keep their order: position.
ALTER TABLE boundary DROP COLUMN document;
ALTER TABLE boundary ADD COLUMN description TEXT;
ALTER TABLE boundary ADD COLUMN report_only BOOLEAN NOT NULL DEFAULT FALSE;

CREATE TABLE IF NOT EXISTS boundary_rule (
    id                INTEGER PRIMARY KEY AUTOINCREMENT,
    boundary_id       INTEGER NOT NULL REFERENCES boundary (id) ON DELETE CASCADE,
    position          INTEGER NOT NULL,
    name              TEXT NOT NULL,
    action            TEXT NOT NULL,
    match_expression  TEXT,
    when_expression   TEXT,
    effect            TEXT NOT NULL,
    message           TEXT,
    report_only       BOOLEAN NOT NULL,
    UNIQUE (boundary_id, position)
);

CREATE TABLE IF NOT EXISTS boundary_modification (
    id                      INTEGER PRIMARY KEY AUTOINCREMENT,
    boundary_id             INTEGER NOT NULL REFERENCES boundary (id) ON DELETE CASCADE,
    position                INTEGER NOT NULL,
    name                    TEXT NOT NULL,
    action                  TEXT NOT NULL,
    match_expression        TEXT,
    when_expression         TEXT,
    set_tracing_expression  TEXT,
    UNIQUE (boundary_id, position)
);

-- A tag a modification sets, with the expression that gives its values.
CREATE TABLE IF NOT EXISTS boundary_modification_set_tag (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    modification_id  INTEGER NOT NULL REFERENCES boundary_modification (id) ON DELETE CASCADE,
    name             TEXT NOT NULL,
    expression       TEXT NOT NULL,
    UNIQUE (modification_id, name)
);

-- A tool call argument a modification sets, with the expression that gives
-- its value.
CREATE TABLE IF NOT EXISTS boundary_modification_set_argument (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    modification_id  INTEGER NOT NULL REFERENCES boundary_modification (id) ON DELETE CASCADE,
    name             TEXT NOT NULL,
    expression       TEXT NOT NULL,
    UNIQUE (modification_id, name)
);

-- +goose Down
DROP TABLE IF EXISTS boundary_modification_set_argument;
DROP TABLE IF EXISTS boundary_modification_set_tag;
DROP TABLE IF EXISTS boundary_modification;
DROP TABLE IF EXISTS boundary_rule;
ALTER TABLE boundary DROP COLUMN report_only;
ALTER TABLE boundary DROP COLUMN description;
ALTER TABLE boundary ADD COLUMN document TEXT NOT NULL DEFAULT '';
