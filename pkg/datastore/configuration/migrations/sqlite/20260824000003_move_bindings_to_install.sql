-- +goose Up
-- +goose StatementBegin
-- Bindings move from particle_agent_association → installed_particle.
-- Wiring a particle's KV + mounts once per install (instead of once per
-- agent association) means changes propagate to every agent that uses
-- the install without needing a version bump, and removes the
-- per-association binding-copy logic from the version trigger.
DROP TABLE IF EXISTS particle_kv_workspace_binding;

CREATE TABLE IF NOT EXISTS particle_kv_workspace_binding (
    installed_particle_id INTEGER PRIMARY KEY,
    workspace_id          INTEGER NOT NULL,
    created_at            TIMESTAMP NOT NULL,
    updated_at            TIMESTAMP NOT NULL,
    FOREIGN KEY (installed_particle_id)
        REFERENCES installed_particle (id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id)
        REFERENCES workspace (id) ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS idx_particle_kv_workspace_binding_workspace
    ON particle_kv_workspace_binding (workspace_id);
-- +goose StatementEnd

-- +goose StatementBegin
DROP TABLE IF EXISTS particle_mount_binding;

CREATE TABLE IF NOT EXISTS particle_mount_binding (
    id                    INTEGER PRIMARY KEY AUTOINCREMENT,
    installed_particle_id INTEGER NOT NULL,
    mount_name            TEXT NOT NULL,
    workspace_id          INTEGER NOT NULL,
    created_at            TIMESTAMP NOT NULL,
    updated_at            TIMESTAMP NOT NULL,
    FOREIGN KEY (installed_particle_id)
        REFERENCES installed_particle (id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id)
        REFERENCES workspace (id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_particle_mount_binding_unique
    ON particle_mount_binding (installed_particle_id, mount_name);

CREATE INDEX IF NOT EXISTS idx_particle_mount_binding_workspace
    ON particle_mount_binding (workspace_id);
-- +goose StatementEnd

-- +goose StatementBegin
-- Recreate the version-copy trigger without the binding-copy logic
-- — bindings now live on installed_particle, which doesn't version,
-- so copying them across agent versions is no longer meaningful.
DROP TRIGGER IF EXISTS insert_agent_version_copy_particle_associations;
-- +goose StatementEnd

-- +goose StatementBegin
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
END;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TRIGGER IF EXISTS insert_agent_version_copy_particle_associations;
-- +goose StatementEnd

-- +goose StatementBegin
DROP INDEX IF EXISTS idx_particle_mount_binding_workspace;
DROP INDEX IF EXISTS idx_particle_mount_binding_unique;
DROP TABLE IF EXISTS particle_mount_binding;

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
-- +goose StatementEnd

-- +goose StatementBegin
DROP INDEX IF EXISTS idx_particle_kv_workspace_binding_workspace;
DROP TABLE IF EXISTS particle_kv_workspace_binding;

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
-- +goose StatementEnd

-- +goose StatementBegin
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
