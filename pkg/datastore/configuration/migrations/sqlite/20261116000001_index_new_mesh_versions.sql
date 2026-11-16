-- +goose Up

-- The trigger that indexes a new mesh version was declared on agent_version,
-- so new mesh versions went unindexed, and each new agent version indexed
-- whichever mesh version shared its id. It is declared again on mesh_version,
-- and the index is built again from mesh_version.
DROP TRIGGER IF EXISTS sync_mesh_version_search_insert;

-- +goose StatementBegin
CREATE TRIGGER sync_mesh_version_search_insert AFTER INSERT ON mesh_version
BEGIN
    INSERT INTO mesh_version_search (rowid, ordinal, label)
    VALUES (NEW.id, CAST(NEW.ordinal AS TEXT), NEW.label);
END;
-- +goose StatementEnd

INSERT INTO mesh_version_search (mesh_version_search) VALUES ('delete-all');
INSERT INTO mesh_version_search (rowid, ordinal, label)
SELECT id, CAST(ordinal AS TEXT), label FROM mesh_version;

-- +goose Down
DROP TRIGGER IF EXISTS sync_mesh_version_search_insert;

-- +goose StatementBegin
CREATE TRIGGER sync_mesh_version_search_insert AFTER INSERT ON agent_version
BEGIN
    INSERT INTO mesh_version_search (rowid, ordinal, label)
    SELECT id, CAST(ordinal AS TEXT), label FROM mesh_version WHERE id = NEW.id;
END;
-- +goose StatementEnd
