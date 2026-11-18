-- +goose Up

-- Webhook handlers are javascript only. A wasm-component handler is deleted,
-- with its artifact.
CREATE TEMP TABLE dropped_webhook_handler_artifact AS
SELECT artifact_id FROM webhook_handler WHERE type = 'wasm-component';
DELETE FROM webhook_handler WHERE type = 'wasm-component';
DELETE FROM webhook_handler_artifact WHERE id IN (SELECT artifact_id FROM dropped_webhook_handler_artifact);
DROP TABLE dropped_webhook_handler_artifact;

-- +goose Down

-- The deleted handlers don't come back.
