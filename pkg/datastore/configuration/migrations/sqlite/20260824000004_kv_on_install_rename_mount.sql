-- +goose Up
-- +goose StatementBegin
-- installed_particle owns kv_workspace_id directly (nullable, since
-- the manifest's KV capability gates whether a binding exists).
-- Mount bindings stay in their own table — N per install, keyed by
-- mount_name — under the installed_particle_mount name.
ALTER TABLE installed_particle
    ADD COLUMN kv_workspace_id INTEGER REFERENCES workspace (id) ON DELETE RESTRICT;
-- +goose StatementEnd

-- +goose StatementBegin
DROP INDEX IF EXISTS idx_particle_kv_workspace_binding_workspace;
DROP TABLE IF EXISTS particle_kv_workspace_binding;
-- +goose StatementEnd

-- +goose StatementBegin
ALTER TABLE particle_mount_binding RENAME TO installed_particle_mount;
-- +goose StatementEnd

-- +goose StatementBegin
DROP INDEX IF EXISTS idx_particle_mount_binding_unique;
DROP INDEX IF EXISTS idx_particle_mount_binding_workspace;

CREATE UNIQUE INDEX IF NOT EXISTS idx_installed_particle_mount_unique
    ON installed_particle_mount (installed_particle_id, mount_name);
CREATE INDEX IF NOT EXISTS idx_installed_particle_mount_workspace
    ON installed_particle_mount (workspace_id);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS idx_installed_particle_mount_workspace;
DROP INDEX IF EXISTS idx_installed_particle_mount_unique;
ALTER TABLE installed_particle_mount RENAME TO particle_mount_binding;

CREATE UNIQUE INDEX IF NOT EXISTS idx_particle_mount_binding_unique
    ON particle_mount_binding (installed_particle_id, mount_name);
CREATE INDEX IF NOT EXISTS idx_particle_mount_binding_workspace
    ON particle_mount_binding (workspace_id);
-- +goose StatementEnd

-- +goose StatementBegin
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
-- Repopulate from the install column before dropping it. The Up
-- migration leaves the column NULL for installs whose manifest didn't
-- grant KV; those rows are skipped here too.
INSERT INTO particle_kv_workspace_binding (installed_particle_id, workspace_id, created_at, updated_at)
SELECT id, kv_workspace_id, datetime('now', 'subsec'), datetime('now', 'subsec')
FROM installed_particle
WHERE kv_workspace_id IS NOT NULL;
-- +goose StatementEnd

-- +goose StatementBegin
-- SQLite can DROP COLUMN since 3.35 only when no triggers/indexes
-- reference it; nothing does here.
ALTER TABLE installed_particle DROP COLUMN kv_workspace_id;
-- +goose StatementEnd
