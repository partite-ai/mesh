-- +goose NO TRANSACTION
-- +goose Up
CREATE VIRTUAL TABLE workspace_search USING fts5(name, content='', contentless_delete=1);

INSERT INTO workspace_search (rowid, name)
SELECT id, name FROM workspace;

-- +goose StatementBegin
CREATE TRIGGER sync_workspace_search_insert AFTER INSERT ON workspace
BEGIN
    INSERT INTO workspace_search (rowid, name)
    SELECT id, name FROM workspace WHERE id = NEW.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER sync_workspace_search_update AFTER UPDATE ON workspace
BEGIN
    INSERT OR REPLACE INTO workspace_search(rowid, name)
    SELECT id, name FROM workspace WHERE id = NEW.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER sync_workspace_search_delete AFTER DELETE ON workspace
BEGIN
    DELETE FROM workspace_search WHERE rowid = OLD.id;
END;
-- +goose StatementEnd

-- +goose Down
DROP TRIGGER IF EXISTS sync_workspace_search_delete;
DROP TRIGGER IF EXISTS sync_workspace_search_update;
DROP TRIGGER IF EXISTS sync_workspace_search_insert;
DROP TABLE IF EXISTS workspace_search;
