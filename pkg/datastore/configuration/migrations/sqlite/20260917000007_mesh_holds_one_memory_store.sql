-- +goose Up

-- A mesh holds one memory store or none, rather than any number of them. The
-- conversations of a mesh and everything distilled from them are one body of
-- memory, and a second store beside it would only raise the question of which
-- one an agent means.
--
-- The column is cleared when the store it names is deleted, so removing a store
-- leaves the mesh standing with no memory.
ALTER TABLE mesh ADD COLUMN memory_store_id INTEGER
    REFERENCES memory_store (id) ON DELETE SET NULL;

-- A mesh that held several stores keeps the one attached first.
UPDATE mesh SET memory_store_id = (
    SELECT mms.memory_store_id
    FROM mesh_memory_store mms
    WHERE mms.mesh_id = mesh.id
    ORDER BY mms.created_at ASC, mms.id ASC
    LIMIT 1
);

DROP INDEX IF EXISTS idx_mesh_memory_store_unique;
DROP INDEX IF EXISTS idx_mesh_memory_store_memory_store;
DROP TABLE IF EXISTS mesh_memory_store;

CREATE INDEX IF NOT EXISTS idx_mesh_memory_store ON mesh (memory_store_id);

-- +goose Down

CREATE TABLE IF NOT EXISTS mesh_memory_store (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    mesh_id         INTEGER NOT NULL,
    memory_store_id INTEGER NOT NULL,
    created_at      TIMESTAMP NOT NULL,

    FOREIGN KEY (mesh_id) REFERENCES mesh (id) ON DELETE CASCADE,
    FOREIGN KEY (memory_store_id) REFERENCES memory_store (id) ON DELETE CASCADE
);

INSERT INTO mesh_memory_store (mesh_id, memory_store_id, created_at)
SELECT id, memory_store_id, CURRENT_TIMESTAMP FROM mesh WHERE memory_store_id IS NOT NULL;

CREATE UNIQUE INDEX IF NOT EXISTS idx_mesh_memory_store_unique ON mesh_memory_store (mesh_id, memory_store_id);
CREATE INDEX IF NOT EXISTS idx_mesh_memory_store_memory_store ON mesh_memory_store (memory_store_id);

DROP INDEX IF EXISTS idx_mesh_memory_store;
ALTER TABLE mesh DROP COLUMN memory_store_id;
