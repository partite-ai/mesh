-- +goose Up
-- +goose StatementBegin
-- Replace particle_kv with workspace_kv, keyed by workspace-id-derived
-- namespaces instead of installed-particle-id. Clean break — the table
-- backed an unreleased feature and no rows worth keeping exist.
-- Namespaces are "ws-g/{workspace_id}" for global-scoped workspaces and
-- "ws-c/{conversation_id}/{workspace_id}" for conversation-scoped.
DROP INDEX IF EXISTS idx_particle_kv_namespace_prefix;
DROP TABLE IF EXISTS particle_kv;

CREATE TABLE IF NOT EXISTS workspace_kv (
    namespace   TEXT NOT NULL,
    key         TEXT NOT NULL,
    value       TEXT NOT NULL,
    updated_at  TIMESTAMP NOT NULL,
    PRIMARY KEY (namespace, key)
);

CREATE INDEX IF NOT EXISTS idx_workspace_kv_namespace_prefix
    ON workspace_kv (namespace, key);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS idx_workspace_kv_namespace_prefix;
DROP TABLE IF EXISTS workspace_kv;

CREATE TABLE IF NOT EXISTS particle_kv (
    namespace   TEXT NOT NULL,
    key         TEXT NOT NULL,
    value       TEXT NOT NULL,
    updated_at  TIMESTAMP NOT NULL,
    PRIMARY KEY (namespace, key)
);

CREATE INDEX IF NOT EXISTS idx_particle_kv_namespace_prefix
    ON particle_kv (namespace, key);
-- +goose StatementEnd
