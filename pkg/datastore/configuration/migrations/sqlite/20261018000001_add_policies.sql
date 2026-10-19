-- +goose Up
CREATE TABLE IF NOT EXISTS policy (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    name        TEXT NOT NULL,
    document    TEXT NOT NULL,
    created_at  TIMESTAMP NOT NULL,
    updated_at  TIMESTAMP NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_policy_name ON policy (name);
CREATE INDEX IF NOT EXISTS idx_policy_created_at ON policy (created_at);

CREATE VIRTUAL TABLE policy_search USING fts5(name, content='', contentless_delete=1);

-- +goose StatementBegin
CREATE TRIGGER sync_policy_search_insert AFTER INSERT ON policy
BEGIN
    INSERT INTO policy_search (rowid, name)
    SELECT id, name FROM policy WHERE id = NEW.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER sync_policy_search_update AFTER UPDATE ON policy
BEGIN
    INSERT OR REPLACE INTO policy_search (rowid, name)
    SELECT id, name FROM policy WHERE id = NEW.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER sync_policy_search_delete AFTER DELETE ON policy
BEGIN
    DELETE FROM policy_search WHERE rowid = OLD.id;
END;
-- +goose StatementEnd

CREATE TABLE IF NOT EXISTS mesh_policy (
    mesh_id    INTEGER NOT NULL REFERENCES mesh (id) ON DELETE CASCADE,
    policy_id  INTEGER NOT NULL REFERENCES policy (id) ON DELETE CASCADE,
    PRIMARY KEY (mesh_id, policy_id)
);

CREATE INDEX IF NOT EXISTS idx_mesh_policy_policy_id ON mesh_policy (policy_id);

CREATE TABLE IF NOT EXISTS access_point_policy (
    access_point_id  INTEGER NOT NULL REFERENCES access_point (id) ON DELETE CASCADE,
    policy_id        INTEGER NOT NULL REFERENCES policy (id) ON DELETE CASCADE,
    PRIMARY KEY (access_point_id, policy_id)
);

CREATE INDEX IF NOT EXISTS idx_access_point_policy_policy_id ON access_point_policy (policy_id);

-- +goose Down
DROP TABLE IF EXISTS access_point_policy;
DROP TABLE IF EXISTS mesh_policy;
DROP TABLE IF EXISTS policy_search;
DROP TABLE IF EXISTS policy;
