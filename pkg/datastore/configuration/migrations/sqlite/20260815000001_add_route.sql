-- +goose Up

CREATE TABLE IF NOT EXISTS route (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    name            TEXT NOT NULL,
    description     TEXT,
    enabled         INTEGER NOT NULL DEFAULT 1,
    mesh_id         TEXT NOT NULL,
    segments        TEXT,
    created_at      TIMESTAMP NOT NULL,
    updated_at      TIMESTAMP NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_route_mesh_id    ON route (mesh_id);
CREATE INDEX IF NOT EXISTS idx_route_name       ON route (name);
CREATE INDEX IF NOT EXISTS idx_route_created_at ON route (created_at);

CREATE VIRTUAL TABLE route_search USING fts5(name, description, content='', contentless_delete=1);

-- +goose StatementBegin
CREATE TRIGGER sync_route_search_insert AFTER INSERT ON route
BEGIN
    INSERT INTO route_search (rowid, name, description)
    SELECT id, name, description FROM route WHERE id = NEW.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER sync_route_search_update AFTER UPDATE ON route
BEGIN
    INSERT OR REPLACE INTO route_search (rowid, name, description)
    SELECT id, name, description FROM route WHERE id = NEW.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER sync_route_search_delete AFTER DELETE ON route
BEGIN
    DELETE FROM route_search WHERE rowid = OLD.id;
END;
-- +goose StatementEnd

ALTER TABLE webhook_destination ADD COLUMN route_id INTEGER REFERENCES route(id);

-- +goose Down

DROP TABLE IF EXISTS route_search;
DROP TABLE IF EXISTS route;
ALTER TABLE webhook_destination DROP COLUMN IF EXISTS route_id;
