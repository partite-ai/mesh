-- +goose Up

-- The newest few calls of each webhook destination's handler, for the
-- destination's owner to see what happened.
CREATE TABLE webhook_handler_call (
    id                     INTEGER PRIMARY KEY AUTOINCREMENT,
    webhook_destination_id INTEGER NOT NULL,
    outcome                TEXT NOT NULL,
    status                 INTEGER NOT NULL,
    message                TEXT NOT NULL,
    error                  TEXT NOT NULL,
    output                 TEXT NOT NULL,
    duration_ms            INTEGER NOT NULL,
    request_method         TEXT NOT NULL,
    request_headers        TEXT NOT NULL,
    request_body           BLOB NOT NULL,
    request_body_size      INTEGER NOT NULL,
    conversation_id        TEXT,
    created_at             TIMESTAMP NOT NULL,

    FOREIGN KEY (webhook_destination_id) REFERENCES webhook_destination (id) ON DELETE CASCADE
);

CREATE INDEX idx_webhook_handler_call_webhook_destination_id ON webhook_handler_call (webhook_destination_id, id);

-- Each destination keeps its five newest calls.
-- +goose StatementBegin
CREATE TRIGGER webhook_handler_call_keeps_the_newest AFTER INSERT ON webhook_handler_call
BEGIN
    DELETE FROM webhook_handler_call
    WHERE webhook_destination_id = NEW.webhook_destination_id
      AND id NOT IN (
        SELECT id FROM webhook_handler_call
        WHERE webhook_destination_id = NEW.webhook_destination_id
        ORDER BY id DESC
        LIMIT 5
      );
END;
-- +goose StatementEnd

-- +goose Down

DROP TABLE webhook_handler_call;
