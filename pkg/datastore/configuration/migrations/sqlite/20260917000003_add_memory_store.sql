-- +goose Up

CREATE TABLE IF NOT EXISTS memory_store (
    id                          INTEGER PRIMARY KEY AUTOINCREMENT,
    name                        TEXT NOT NULL,
    description                 TEXT,
    ingest_conversations        INTEGER NOT NULL DEFAULT 0,
    index_conversation_messages INTEGER NOT NULL DEFAULT 0,
    embedding_profile_id        INTEGER,
    created_at                  TIMESTAMP NOT NULL,
    updated_at                  TIMESTAMP NOT NULL,
    FOREIGN KEY (embedding_profile_id) REFERENCES embedding_profile(id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_memory_store_name ON memory_store (name);

CREATE VIRTUAL TABLE memory_store_search USING fts5(name, description, content='', contentless_delete=1);

-- +goose StatementBegin
CREATE TRIGGER sync_memory_store_search_insert AFTER INSERT ON memory_store
BEGIN
    INSERT INTO memory_store_search (rowid, name, description) VALUES (NEW.id, NEW.name, NEW.description);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER sync_memory_store_search_update AFTER UPDATE ON memory_store
BEGIN
    INSERT OR REPLACE INTO memory_store_search (rowid, name, description) VALUES (NEW.id, NEW.name, NEW.description);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER sync_memory_store_search_delete AFTER DELETE ON memory_store
BEGIN
    DELETE FROM memory_store_search WHERE rowid = OLD.id;
END;
-- +goose StatementEnd

CREATE TABLE IF NOT EXISTS memory_store_scope (
    id                             INTEGER PRIMARY KEY AUTOINCREMENT,
    memory_store_id                INTEGER NOT NULL,
    description                    TEXT,
    kind                           INTEGER NOT NULL,
    key                            TEXT NOT NULL,
    value                          TEXT NOT NULL DEFAULT '',
    match                          TEXT NOT NULL DEFAULT '',
    extraction_enabled             INTEGER NOT NULL DEFAULT 0,
    extraction_prompt              TEXT,
    extraction_model_profile_id    INTEGER,
    consolidation_enabled          INTEGER NOT NULL DEFAULT 0,
    consolidation_prompt           TEXT,
    consolidation_model_profile_id INTEGER,
    created_at                     TIMESTAMP NOT NULL,
    updated_at                     TIMESTAMP NOT NULL,
    FOREIGN KEY (memory_store_id) REFERENCES memory_store(id) ON DELETE CASCADE,
    FOREIGN KEY (extraction_model_profile_id) REFERENCES model_profile(id) ON DELETE RESTRICT,
    FOREIGN KEY (consolidation_model_profile_id) REFERENCES model_profile(id) ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS idx_memory_store_scope_store ON memory_store_scope (memory_store_id);

-- +goose Down

DROP TABLE IF EXISTS memory_store_scope;
DROP TRIGGER IF EXISTS sync_memory_store_search_delete;
DROP TRIGGER IF EXISTS sync_memory_store_search_update;
DROP TRIGGER IF EXISTS sync_memory_store_search_insert;
DROP TABLE IF EXISTS memory_store_search;
DROP TABLE IF EXISTS memory_store;
