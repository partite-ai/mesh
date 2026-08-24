-- +goose Up
-- +goose StatementBegin
-- A Workspace is a named, scoped persistent store that a particle install
-- can bind to. It owns a KV (rows in conversation.workspace_kv keyed by
-- "ws-g/{id}" or "ws-c/{conv}/{id}") and an fs.FS (a directory under the
-- filestore root keyed by workspace id). The fs.FS is injected at runtime
-- so the row here carries only the metadata needed to derive a namespace.
CREATE TABLE IF NOT EXISTS workspace (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    name       TEXT NOT NULL,
    scope      INTEGER NOT NULL,             -- 1=global, 2=conversation
    created_at TIMESTAMP NOT NULL,
    updated_at TIMESTAMP NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_workspace_name ON workspace (name);

-- KV binding: at most one per particle_agent_association. Operator picks
-- which workspace holds this install's KV at wire-up time. RESTRICT on
-- workspace_id so a workspace in use can't be deleted out from under a
-- particle.
CREATE TABLE IF NOT EXISTS particle_kv_workspace_binding (
    particle_agent_association_id INTEGER PRIMARY KEY,
    workspace_id                  INTEGER NOT NULL,
    created_at                    TIMESTAMP NOT NULL,
    updated_at                    TIMESTAMP NOT NULL,
    FOREIGN KEY (particle_agent_association_id)
        REFERENCES particle_agent_association (id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id)
        REFERENCES workspace (id) ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS idx_particle_kv_workspace_binding_workspace
    ON particle_kv_workspace_binding (workspace_id);

-- Mount binding: N per particle_agent_association. mount_name matches a
-- key in the active artifact's manifest Capabilities.Filesystem.Mounts.
-- The same workspace may appear under several mount_names on a single
-- association.
CREATE TABLE IF NOT EXISTS particle_mount_binding (
    id                            INTEGER PRIMARY KEY AUTOINCREMENT,
    particle_agent_association_id INTEGER NOT NULL,
    mount_name                    TEXT NOT NULL,
    workspace_id                  INTEGER NOT NULL,
    created_at                    TIMESTAMP NOT NULL,
    updated_at                    TIMESTAMP NOT NULL,
    FOREIGN KEY (particle_agent_association_id)
        REFERENCES particle_agent_association (id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id)
        REFERENCES workspace (id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_particle_mount_binding_unique
    ON particle_mount_binding (particle_agent_association_id, mount_name);

CREATE INDEX IF NOT EXISTS idx_particle_mount_binding_workspace
    ON particle_mount_binding (workspace_id);

-- Pending-delete queue. A row is inserted in the same tx as the
-- workspace row's deletion (so the row in `workspace` is gone by the time
-- the worker reads). Carries enough info (id + scope) to derive the KV
-- namespace prefix and the fs subpath. The worker deletes matching KV
-- rows and removes the fs subtree, then deletes the row.
CREATE TABLE IF NOT EXISTS workspace_pending_delete (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    workspace_id    INTEGER NOT NULL,
    scope           INTEGER NOT NULL,
    enqueued_at     TIMESTAMP NOT NULL,
    last_attempt_at TIMESTAMP,
    attempts        INTEGER NOT NULL DEFAULT 0,
    last_error      TEXT
);

CREATE INDEX IF NOT EXISTS idx_workspace_pending_delete_due
    ON workspace_pending_delete (last_attempt_at, attempts);
-- +goose StatementEnd

-- +goose StatementBegin
-- Rebuild particle_agent_association without kv_scope. SQLite DROP COLUMN
-- won't work cleanly while the column is referenced in the existing copy
-- trigger; rebuild via the standard new-table-copy-rename dance (see
-- 20250918022625_add_slot_description_constraint.sql for the same pattern
-- against memory_slot). Drop and recreate the dependent trigger after.
DROP TRIGGER IF EXISTS insert_agent_version_copy_particle_associations;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TABLE particle_agent_association_new (
    id                       INTEGER PRIMARY KEY AUTOINCREMENT,
    agent_version_id         INTEGER NOT NULL,
    installed_particle_id    INTEGER NOT NULL,
    tool_filter              TEXT,
    created_at               TIMESTAMP NOT NULL,
    updated_at               TIMESTAMP NOT NULL,
    FOREIGN KEY (agent_version_id) REFERENCES agent_version (id) ON DELETE CASCADE,
    FOREIGN KEY (installed_particle_id) REFERENCES installed_particle (id) ON DELETE RESTRICT
);
-- +goose StatementEnd

-- +goose StatementBegin
INSERT INTO particle_agent_association_new
    (id, agent_version_id, installed_particle_id, tool_filter, created_at, updated_at)
SELECT id, agent_version_id, installed_particle_id, tool_filter, created_at, updated_at
FROM particle_agent_association;
-- +goose StatementEnd

-- +goose StatementBegin
DROP TABLE particle_agent_association;
-- +goose StatementEnd

-- +goose StatementBegin
ALTER TABLE particle_agent_association_new RENAME TO particle_agent_association;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE UNIQUE INDEX IF NOT EXISTS idx_particle_agent_association_unique
    ON particle_agent_association (agent_version_id, installed_particle_id);
-- +goose StatementEnd

-- +goose StatementBegin
-- Recreate the copy-on-new-version trigger without kv_scope, and extend it
-- to copy the new bindings so that an UpdateAgent leaving particles
-- untouched preserves their wired workspaces on the new version. Mirrors
-- the MCP connection copy-trigger pattern at
-- 20251110233130_fix_agent_version_mcp_connection_copy.sql.
CREATE TRIGGER IF NOT EXISTS insert_agent_version_copy_particle_associations
AFTER INSERT ON agent_version WHEN NEW.is_latest = 1
BEGIN
  INSERT INTO particle_agent_association (
    agent_version_id,
    installed_particle_id,
    tool_filter,
    created_at,
    updated_at
  ) SELECT
    NEW.id,
    installed_particle_id,
    tool_filter,
    datetime('now', 'subsec'),
    datetime('now', 'subsec')
  FROM particle_agent_association
  WHERE agent_version_id = (
    SELECT id FROM agent_version
    WHERE agent_id = NEW.agent_id AND is_latest = 0
    ORDER BY ordinal DESC LIMIT 1
  );

  -- Copy KV bindings: join the prior association row by
  -- installed_particle_id to find the new association row id just
  -- inserted above, and copy any binding pointing at that prior row.
  INSERT INTO particle_kv_workspace_binding (
    particle_agent_association_id,
    workspace_id,
    created_at,
    updated_at
  ) SELECT
    new_a.id,
    b.workspace_id,
    datetime('now', 'subsec'),
    datetime('now', 'subsec')
  FROM particle_kv_workspace_binding b
  JOIN particle_agent_association prev_a
    ON prev_a.id = b.particle_agent_association_id
   AND prev_a.agent_version_id = (
       SELECT id FROM agent_version
       WHERE agent_id = NEW.agent_id AND is_latest = 0
       ORDER BY ordinal DESC LIMIT 1
   )
  JOIN particle_agent_association new_a
    ON new_a.agent_version_id = NEW.id
   AND new_a.installed_particle_id = prev_a.installed_particle_id;

  -- Copy mount bindings the same way.
  INSERT INTO particle_mount_binding (
    particle_agent_association_id,
    mount_name,
    workspace_id,
    created_at,
    updated_at
  ) SELECT
    new_a.id,
    b.mount_name,
    b.workspace_id,
    datetime('now', 'subsec'),
    datetime('now', 'subsec')
  FROM particle_mount_binding b
  JOIN particle_agent_association prev_a
    ON prev_a.id = b.particle_agent_association_id
   AND prev_a.agent_version_id = (
       SELECT id FROM agent_version
       WHERE agent_id = NEW.agent_id AND is_latest = 0
       ORDER BY ordinal DESC LIMIT 1
   )
  JOIN particle_agent_association new_a
    ON new_a.agent_version_id = NEW.id
   AND new_a.installed_particle_id = prev_a.installed_particle_id;
END;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TRIGGER IF EXISTS insert_agent_version_copy_particle_associations;
-- +goose StatementEnd

-- +goose StatementBegin
-- Restore the kv_scope column on particle_agent_association. Existing rows
-- get a default of 1 (global) — this is a one-way migration in practice;
-- the downgrade path is only meaningful for a fresh schema.
CREATE TABLE particle_agent_association_old (
    id                       INTEGER PRIMARY KEY AUTOINCREMENT,
    agent_version_id         INTEGER NOT NULL,
    installed_particle_id    INTEGER NOT NULL,
    tool_filter              TEXT,
    kv_scope                 INTEGER NOT NULL DEFAULT 1,
    created_at               TIMESTAMP NOT NULL,
    updated_at               TIMESTAMP NOT NULL,
    FOREIGN KEY (agent_version_id) REFERENCES agent_version (id) ON DELETE CASCADE,
    FOREIGN KEY (installed_particle_id) REFERENCES installed_particle (id) ON DELETE RESTRICT
);
-- +goose StatementEnd

-- +goose StatementBegin
INSERT INTO particle_agent_association_old
    (id, agent_version_id, installed_particle_id, tool_filter, created_at, updated_at)
SELECT id, agent_version_id, installed_particle_id, tool_filter, created_at, updated_at
FROM particle_agent_association;
-- +goose StatementEnd

-- +goose StatementBegin
DROP TABLE particle_agent_association;
-- +goose StatementEnd

-- +goose StatementBegin
ALTER TABLE particle_agent_association_old RENAME TO particle_agent_association;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE UNIQUE INDEX IF NOT EXISTS idx_particle_agent_association_unique
    ON particle_agent_association (agent_version_id, installed_particle_id);
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS insert_agent_version_copy_particle_associations
AFTER INSERT ON agent_version WHEN NEW.is_latest = 1
BEGIN
  INSERT INTO particle_agent_association (
    agent_version_id,
    installed_particle_id,
    tool_filter,
    kv_scope,
    created_at,
    updated_at
  ) SELECT
    NEW.id,
    installed_particle_id,
    tool_filter,
    kv_scope,
    datetime('now', 'subsec'),
    datetime('now', 'subsec')
  FROM particle_agent_association
  WHERE agent_version_id = (
    SELECT id FROM agent_version
    WHERE agent_id = NEW.agent_id AND is_latest = 0
    ORDER BY ordinal DESC LIMIT 1
  );
END;
-- +goose StatementEnd

-- +goose StatementBegin
DROP INDEX IF EXISTS idx_workspace_pending_delete_due;
DROP TABLE IF EXISTS workspace_pending_delete;
DROP INDEX IF EXISTS idx_particle_mount_binding_workspace;
DROP INDEX IF EXISTS idx_particle_mount_binding_unique;
DROP TABLE IF EXISTS particle_mount_binding;
DROP INDEX IF EXISTS idx_particle_kv_workspace_binding_workspace;
DROP TABLE IF EXISTS particle_kv_workspace_binding;
DROP INDEX IF EXISTS idx_workspace_name;
DROP TABLE IF EXISTS workspace;
-- +goose StatementEnd
