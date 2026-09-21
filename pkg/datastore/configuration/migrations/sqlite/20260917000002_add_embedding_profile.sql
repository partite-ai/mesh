-- +goose Up

CREATE TABLE IF NOT EXISTS embedding_profile (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    name                TEXT NOT NULL,
    description         TEXT,
    provider_id         INTEGER NOT NULL,
    profile_config      TEXT NOT NULL,
    dimensions          INTEGER NOT NULL,
    created_at          TIMESTAMP NOT NULL,
    updated_at          TIMESTAMP NOT NULL,
    FOREIGN KEY (provider_id) REFERENCES model_provider(id) ON DELETE CASCADE
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_embedding_profile_name ON embedding_profile (provider_id, name);
CREATE INDEX IF NOT EXISTS idx_embedding_profile_provider_id ON embedding_profile (provider_id);

CREATE VIEW IF NOT EXISTS embedding_profile_search_view AS
    SELECT
        ep.id AS id,
        ep.name AS name,
        ep.description AS description,
        m.name AS provider_name,
        m.id AS provider_id
    FROM embedding_profile ep
    INNER JOIN model_provider m ON ep.provider_id = m.id
;

CREATE VIRTUAL TABLE embedding_profile_search USING fts5(name, description, provider_name, content='', contentless_delete=1);

-- +goose StatementBegin
CREATE TRIGGER sync_embedding_profile_search_insert AFTER INSERT ON embedding_profile
BEGIN
    INSERT INTO embedding_profile_search (rowid, name, description, provider_name)
    SELECT id, name, description, provider_name FROM embedding_profile_search_view WHERE id = NEW.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER sync_embedding_profile_search_update AFTER UPDATE ON embedding_profile
BEGIN
    INSERT OR REPLACE INTO embedding_profile_search(rowid, name, description, provider_name)
    SELECT id, name, description, provider_name FROM embedding_profile_search_view WHERE id = NEW.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER sync_embedding_profile_search_update_2 AFTER UPDATE ON model_provider
BEGIN
    INSERT OR REPLACE INTO embedding_profile_search(rowid, name, description, provider_name)
    SELECT id, name, description, provider_name FROM embedding_profile_search_view WHERE provider_id = NEW.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER sync_embedding_profile_search_delete AFTER DELETE ON embedding_profile
BEGIN
    DELETE FROM embedding_profile_search WHERE rowid = OLD.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER sync_embedding_profile_search_delete_2 BEFORE DELETE ON model_provider
BEGIN
    DELETE FROM embedding_profile_search WHERE rowid IN (
        SELECT id FROM embedding_profile WHERE provider_id = OLD.id
    );
END;
-- +goose StatementEnd

-- +goose Down

DROP TRIGGER IF EXISTS sync_embedding_profile_search_delete_2;
DROP TRIGGER IF EXISTS sync_embedding_profile_search_delete;
DROP TRIGGER IF EXISTS sync_embedding_profile_search_update_2;
DROP TRIGGER IF EXISTS sync_embedding_profile_search_update;
DROP TRIGGER IF EXISTS sync_embedding_profile_search_insert;
DROP TABLE IF EXISTS embedding_profile_search;
DROP VIEW IF EXISTS embedding_profile_search_view;
DROP TABLE IF EXISTS embedding_profile;
