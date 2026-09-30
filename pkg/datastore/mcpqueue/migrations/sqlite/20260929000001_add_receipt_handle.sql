-- +goose Up

-- A receipt handle is minted when a request is delivered and written to its row.
-- Completing, extending or releasing the request presents the handle, which does
-- two things: it fences a relay whose lease expired out of a request another relay
-- now holds, and it authorizes the submission by itself, so a credential that
-- expires between delivery and completion cannot strand the work.
ALTER TABLE mcp_queue_request ADD COLUMN receipt_handle TEXT;

CREATE UNIQUE INDEX IF NOT EXISTS idx_mcp_queue_request_receipt_handle ON mcp_queue_request (receipt_handle);

-- +goose Down
DROP INDEX IF EXISTS idx_mcp_queue_request_receipt_handle;
ALTER TABLE mcp_queue_request DROP COLUMN receipt_handle;
