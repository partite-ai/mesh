-- +goose Up
CREATE TABLE IF NOT EXISTS access_point (
    id                             INTEGER PRIMARY KEY AUTOINCREMENT,
    name                           TEXT NOT NULL,
    description                    TEXT,
    tags                           TEXT NOT NULL,
    authorization_server_url       TEXT,
    client_token_lifetime_seconds  INTEGER NOT NULL,
    created_at                     TIMESTAMP NOT NULL,
    updated_at                     TIMESTAMP NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_access_point_name ON access_point (name);
CREATE INDEX IF NOT EXISTS idx_access_point_created_at ON access_point (created_at);

CREATE VIRTUAL TABLE access_point_search USING fts5(name, description, content='', contentless_delete=1);

-- +goose StatementBegin
CREATE TRIGGER sync_access_point_search_insert AFTER INSERT ON access_point
BEGIN
    INSERT INTO access_point_search (rowid, name, description)
    SELECT id, name, description FROM access_point WHERE id = NEW.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER sync_access_point_search_update AFTER UPDATE ON access_point
BEGIN
    INSERT OR REPLACE INTO access_point_search (rowid, name, description)
    SELECT id, name, description FROM access_point WHERE id = NEW.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER sync_access_point_search_delete AFTER DELETE ON access_point
BEGIN
    DELETE FROM access_point_search WHERE rowid = OLD.id;
END;
-- +goose StatementEnd

CREATE TABLE IF NOT EXISTS access_point_issuer (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    access_point_id  INTEGER NOT NULL REFERENCES access_point (id) ON DELETE CASCADE,
    issuer           TEXT NOT NULL,
    audience         TEXT,
    jwks_url         TEXT,
    jwks             TEXT,
    created_at       TIMESTAMP NOT NULL,

    CHECK ((jwks_url IS NULL) <> (jwks IS NULL))
);

CREATE INDEX IF NOT EXISTS idx_access_point_issuer_access_point_id ON access_point_issuer (access_point_id);

CREATE TABLE IF NOT EXISTS access_point_client (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    access_point_id  INTEGER NOT NULL REFERENCES access_point (id) ON DELETE CASCADE,
    client_id        TEXT NOT NULL,
    name             TEXT NOT NULL,
    claims           TEXT NOT NULL,
    created_at       TIMESTAMP NOT NULL,
    updated_at       TIMESTAMP NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_access_point_client_client_id ON access_point_client (access_point_id, client_id);

CREATE TABLE IF NOT EXISTS access_point_client_secret (
    id                      INTEGER PRIMARY KEY AUTOINCREMENT,
    access_point_client_id  INTEGER NOT NULL REFERENCES access_point_client (id) ON DELETE CASCADE,
    secret_hash             BLOB NOT NULL,
    expires_at              TIMESTAMP,
    last_used_at            TIMESTAMP,
    created_at              TIMESTAMP NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_access_point_client_secret_client_id ON access_point_client_secret (access_point_client_id);

-- +goose Down
DROP TABLE IF EXISTS access_point_client_secret;
DROP TABLE IF EXISTS access_point_client;
DROP TABLE IF EXISTS access_point_issuer;
DROP TABLE IF EXISTS access_point_search;
DROP TABLE IF EXISTS access_point;
