-- +goose Up
CREATE TABLE notification_channel (
    id           INTEGER PRIMARY KEY,
    external_id  TEXT NOT NULL UNIQUE,
    last_offset  INTEGER NOT NULL DEFAULT 0
);

ALTER TABLE conversation ADD COLUMN notification_channel_id INTEGER
    REFERENCES notification_channel (id);

CREATE TABLE notification_channel_queue (
    notification_channel_id     INTEGER NOT NULL
        REFERENCES notification_channel (id),
    notification_channel_offset INTEGER NOT NULL,
    request_output_id           INTEGER NOT NULL
        REFERENCES conversation_request_output (id) ON DELETE CASCADE,
    PRIMARY KEY (notification_channel_id, notification_channel_offset)
);

-- +goose Down
DROP TABLE IF EXISTS notification_channel_queue;
ALTER TABLE conversation DROP COLUMN notification_channel_id;
DROP TABLE IF EXISTS notification_channel;
