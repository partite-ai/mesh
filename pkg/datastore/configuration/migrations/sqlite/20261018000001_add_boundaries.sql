-- +goose Up
CREATE TABLE IF NOT EXISTS boundary (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    name        TEXT NOT NULL,
    document    TEXT NOT NULL,
    created_at  TIMESTAMP NOT NULL,
    updated_at  TIMESTAMP NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_boundary_name ON boundary (name);
CREATE INDEX IF NOT EXISTS idx_boundary_created_at ON boundary (created_at);

CREATE VIRTUAL TABLE boundary_search USING fts5(name, content='', contentless_delete=1);

-- +goose StatementBegin
CREATE TRIGGER sync_boundary_search_insert AFTER INSERT ON boundary
BEGIN
    INSERT INTO boundary_search (rowid, name)
    SELECT id, name FROM boundary WHERE id = NEW.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER sync_boundary_search_update AFTER UPDATE ON boundary
BEGIN
    INSERT OR REPLACE INTO boundary_search (rowid, name)
    SELECT id, name FROM boundary WHERE id = NEW.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER sync_boundary_search_delete AFTER DELETE ON boundary
BEGIN
    DELETE FROM boundary_search WHERE rowid = OLD.id;
END;
-- +goose StatementEnd

CREATE TABLE IF NOT EXISTS mesh_boundary (
    mesh_id    INTEGER NOT NULL REFERENCES mesh (id) ON DELETE CASCADE,
    boundary_id  INTEGER NOT NULL REFERENCES boundary (id) ON DELETE CASCADE,
    PRIMARY KEY (mesh_id, boundary_id)
);

CREATE INDEX IF NOT EXISTS idx_mesh_boundary_boundary_id ON mesh_boundary (boundary_id);

CREATE TABLE IF NOT EXISTS access_point_boundary (
    access_point_id  INTEGER NOT NULL REFERENCES access_point (id) ON DELETE CASCADE,
    boundary_id        INTEGER NOT NULL REFERENCES boundary (id) ON DELETE CASCADE,
    PRIMARY KEY (access_point_id, boundary_id)
);

CREATE INDEX IF NOT EXISTS idx_access_point_boundary_boundary_id ON access_point_boundary (boundary_id);

-- +goose Down
DROP TABLE IF EXISTS access_point_boundary;
DROP TABLE IF EXISTS mesh_boundary;
DROP TABLE IF EXISTS boundary_search;
DROP TABLE IF EXISTS boundary;
