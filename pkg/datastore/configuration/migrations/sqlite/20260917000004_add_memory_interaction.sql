-- +goose Up

-- A memory store is attached to a mesh and not to one version of it: the
-- records of a memory outlive the configuration that produced them, so
-- promoting a mesh version never changes which memory is in play.
CREATE TABLE IF NOT EXISTS mesh_memory_store (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    mesh_id         INTEGER NOT NULL,
    memory_store_id INTEGER NOT NULL,
    created_at      TIMESTAMP NOT NULL,

    FOREIGN KEY (mesh_id) REFERENCES mesh (id) ON DELETE CASCADE,
    FOREIGN KEY (memory_store_id) REFERENCES memory_store (id) ON DELETE CASCADE
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_mesh_memory_store_unique ON mesh_memory_store (mesh_id, memory_store_id);
CREATE INDEX IF NOT EXISTS idx_mesh_memory_store_memory_store ON mesh_memory_store (memory_store_id);

CREATE TABLE IF NOT EXISTS memory_interaction_profile (
    id                   INTEGER PRIMARY KEY AUTOINCREMENT,
    name                 TEXT NOT NULL,
    description          TEXT,
    conversation_history TEXT,
    context_injections   TEXT,
    query_tools          TEXT,
    write_tools          TEXT,
    allow_expansion      INTEGER NOT NULL DEFAULT 0,
    created_at           TIMESTAMP NOT NULL,
    updated_at           TIMESTAMP NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_memory_interaction_profile_name ON memory_interaction_profile (name);

CREATE VIRTUAL TABLE memory_interaction_profile_search USING fts5(name, description, content='', contentless_delete=1);

-- +goose StatementBegin
CREATE TRIGGER sync_memory_interaction_profile_search_insert AFTER INSERT ON memory_interaction_profile
BEGIN
    INSERT INTO memory_interaction_profile_search (rowid, name, description) VALUES (NEW.id, NEW.name, NEW.description);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER sync_memory_interaction_profile_search_update AFTER UPDATE ON memory_interaction_profile
BEGIN
    INSERT OR REPLACE INTO memory_interaction_profile_search (rowid, name, description) VALUES (NEW.id, NEW.name, NEW.description);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER sync_memory_interaction_profile_search_delete AFTER DELETE ON memory_interaction_profile
BEGIN
    DELETE FROM memory_interaction_profile_search WHERE rowid = OLD.id;
END;
-- +goose StatementEnd

CREATE TABLE IF NOT EXISTS memory_interaction_profile_agent_association (
    id                            INTEGER PRIMARY KEY AUTOINCREMENT,
    agent_version_id              INTEGER NOT NULL,
    memory_interaction_profile_id INTEGER NOT NULL,
    created_at                    TIMESTAMP NOT NULL,
    updated_at                    TIMESTAMP NOT NULL,

    FOREIGN KEY (agent_version_id) REFERENCES agent_version (id) ON DELETE CASCADE,
    FOREIGN KEY (memory_interaction_profile_id) REFERENCES memory_interaction_profile (id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_memory_interaction_profile_agent_association_unique
    ON memory_interaction_profile_agent_association (agent_version_id, memory_interaction_profile_id);

CREATE INDEX IF NOT EXISTS idx_memory_interaction_profile_agent_association_profile
    ON memory_interaction_profile_agent_association (memory_interaction_profile_id);

-- A new version of an agent keeps the profiles the version before it held, in
-- the way it keeps its MCP connections, its particles and its tasks.
-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS insert_agent_version_copy_memory_interaction_profiles
AFTER INSERT ON agent_version WHEN NEW.is_latest = 1
BEGIN
  INSERT INTO memory_interaction_profile_agent_association (
    agent_version_id,
    memory_interaction_profile_id,
    created_at,
    updated_at
  ) SELECT
    NEW.id,
    memory_interaction_profile_id,
    datetime('now', 'subsec'),
    datetime('now', 'subsec')
  FROM memory_interaction_profile_agent_association
  WHERE agent_version_id = (
    SELECT id FROM agent_version
    WHERE agent_id = NEW.agent_id AND is_latest = 0
    ORDER BY ordinal DESC LIMIT 1
  );
END;
-- +goose StatementEnd

-- +goose Down

DROP TRIGGER IF EXISTS insert_agent_version_copy_memory_interaction_profiles;
DROP TABLE IF EXISTS memory_interaction_profile_agent_association;
DROP TRIGGER IF EXISTS sync_memory_interaction_profile_search_delete;
DROP TRIGGER IF EXISTS sync_memory_interaction_profile_search_update;
DROP TRIGGER IF EXISTS sync_memory_interaction_profile_search_insert;
DROP TABLE IF EXISTS memory_interaction_profile_search;
DROP TABLE IF EXISTS memory_interaction_profile;
DROP TABLE IF EXISTS mesh_memory_store;
