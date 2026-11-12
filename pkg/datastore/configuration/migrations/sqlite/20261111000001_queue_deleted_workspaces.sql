-- +goose Up
-- A deleted workspace is queued by a trigger, so every way of deleting one
-- queues the removal of its data.
-- +goose StatementBegin
CREATE TRIGGER workspace_queue_data
AFTER DELETE ON workspace
BEGIN
    INSERT INTO workspace_pending_delete (workspace_id, scope, enqueued_at)
    VALUES (OLD.id, OLD.scope, datetime('now', 'subsec'));
END;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TRIGGER IF EXISTS workspace_queue_data;
-- +goose StatementEnd
