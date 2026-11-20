-- +goose Up
-- The trace rows a mesh with cloud config is to send to the cloud, and has
-- sent. seq follows the order the rows were committed in, so a row's entry
-- comes after the entries of the rows it refers to.
CREATE TABLE trace_upload_entry (
    seq        INTEGER PRIMARY KEY AUTOINCREMENT,
    trace_id   INTEGER NOT NULL REFERENCES trace (id) ON DELETE CASCADE,
    kind       TEXT NOT NULL CHECK (kind IN ('trace', 'request', 'request_status', 'hop', 'message', 'model')),
    row_id     INTEGER NOT NULL,
    upload_key TEXT,
    sent_at    TIMESTAMP,
    cloud_id   TEXT,
    UNIQUE (kind, row_id)
);

CREATE INDEX trace_upload_entry_unsent ON trace_upload_entry (trace_id, seq) WHERE sent_at IS NULL;
-- Deleting a trace deletes its entries, sent or not.
CREATE INDEX trace_upload_entry_trace ON trace_upload_entry (trace_id);

-- +goose Down
DROP TABLE trace_upload_entry;
