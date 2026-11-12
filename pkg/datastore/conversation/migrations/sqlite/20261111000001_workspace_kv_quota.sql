-- +goose Up
-- A workspace value is at most 64 KiB.
-- +goose StatementBegin
CREATE TRIGGER workspace_kv_value_size_insert
BEFORE INSERT ON workspace_kv
BEGIN
    SELECT RAISE(ABORT, 'workspace_kv_value_too_large')
    WHERE length(CAST(NEW.value AS BLOB)) > 65536;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER workspace_kv_value_size_update
BEFORE UPDATE OF value ON workspace_kv
BEGIN
    SELECT RAISE(ABORT, 'workspace_kv_value_too_large')
    WHERE length(CAST(NEW.value AS BLOB)) > 65536;
END;
-- +goose StatementEnd

-- +goose Down
DROP TRIGGER IF EXISTS workspace_kv_value_size_update;
DROP TRIGGER IF EXISTS workspace_kv_value_size_insert;
