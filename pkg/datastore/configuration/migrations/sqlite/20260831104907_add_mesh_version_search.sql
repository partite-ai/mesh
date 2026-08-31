-- +goose NO TRANSACTION
-- +goose Up
CREATE VIRTUAL TABLE mesh_version_search USING fts5(ordinal, label, content='', contentless_delete=1);

-- +goose StatementBegin
CREATE TRIGGER sync_mesh_version_search_insert AFTER INSERT ON agent_version
BEGIN
    INSERT INTO mesh_version_search (rowid, ordinal, label)
    SELECT id, CAST(ordinal AS TEXT), label FROM mesh_version WHERE id = NEW.id;
END;
-- +goose StatementEnd 

-- +goose StatementBegin
CREATE TRIGGER sync_mesh_version_search_update AFTER UPDATE ON mesh_version
BEGIN
    INSERT OR REPLACE INTO mesh_version_search(rowid, ordinal, label)
    SELECT id, CAST(ordinal AS TEXT), label FROM mesh_version WHERE id = NEW.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER sync_mesh_version_search_delete AFTER DELETE ON mesh_version
BEGIN
    DELETE FROM mesh_version_search WHERE rowid = OLD.id;
END;
-- +goose StatementEnd

-- +goose Down
DROP TABLE IF EXISTS mesh_version_search;