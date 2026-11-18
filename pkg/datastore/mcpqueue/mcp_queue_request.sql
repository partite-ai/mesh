-- name: CreateMcpQueueRequest
INSERT INTO mcp_queue_request (
    request_type,
    connection_id,
    request_id,
    status,
    message,
    tags,
    required_tool,
    required_tool_hash,
    required_capability,
    response_correlation_key,
    created_at,
    updated_at
) VALUES (
    :request_type,
    :connection_id,
    :request_id,
    :status,
    :message,
    :tags,
    :required_tool,
    :required_tool_hash,
    :required_capability,
    :response_correlation_key,
    NOW(),
    NOW()
) RETURNING *;

-- name: ClaimMcpQueueRequest
-- Takes the oldest request this subscription accepts, and mints its receipt.
--
-- Matching is part of the claim, so there is no scan that filters in memory and
-- therefore no limit on how far back it looks: a backlog of messages the
-- subscription does not accept cannot hide the one behind them.
--
-- Tags are a flat array of "name=value" strings and partite_json_array_contains
-- is set containment over them. An empty criteria array is contained in anything,
-- so a subscription with no criteria needs no special case. It is a registered Go
-- function on SQLite and an inlineable SQL function on Postgres, which is what
-- lets the planner see the containment operator and reach the GIN index.
--
-- The hash condition is capability routing. A tool call carries the hash of the
-- definition it was built from, so a relay only sees calls it declared that exact
-- definition for — a relay running an older schema never takes arguments shaped
-- for a newer one. A message with no hash is not a tool call and anyone may take
-- it.
--
-- The capability condition routes what is not a tool call: a resources/read
-- goes only to a relay whose server declared the resources capability.
--
-- A claim on SQLite runs whole under the database's single write lock, so no
-- other claim takes the row between the select and the update, and no row means
-- nothing is claimable. The availability condition is repeated in the update all
-- the same, so the update never takes a row that is not available.
--
-- "status IN (0, 1)" follows from the availability condition. It is spelled out
-- so the claim reads the connection's index at those two statuses, rather than
-- every request the connection has ever had.
WITH selected AS (
    SELECT id FROM mcp_queue_request
    WHERE connection_id = :connection_id
    AND status IN (0, 1)
    AND (status = 0 OR (status = 1 AND redeliver_at IS NOT NULL AND redeliver_at < NOW()))
    AND partite_json_array_contains(tags, :criteria)
    AND (required_tool_hash IS NULL OR partite_json_array_has(:tool_hashes, required_tool_hash))
    AND (required_capability IS NULL OR partite_json_array_has(:capabilities, required_capability))
    ORDER BY id ASC
    LIMIT 1
)
UPDATE mcp_queue_request
SET status = 1,
    receipt_handle = :receipt_handle,
    redeliver_at = :redeliver_at,
    updated_at = NOW()
WHERE id = (SELECT id FROM selected)
AND (status = 0 OR (status = 1 AND redeliver_at IS NOT NULL AND redeliver_at < NOW()))
RETURNING mcp_queue_request.request_type,
          mcp_queue_request.message;

-- name: LocateMcpQueueRequest
-- Reads the request a receipt was minted for.
--
-- Completing, extending and releasing all match on the receipt and return only an id.
-- This returns the row, for a caller that has to find the delivery before it is in a
-- position to act on it.
SELECT *
FROM mcp_queue_request
WHERE receipt_handle = :receipt_handle;

-- name: CompleteMcpQueueRequest
-- Records a relay's reply against the receipt it was delivered under. A stale
-- receipt matches nothing, so a relay whose lease expired cannot answer a request
-- another relay now holds.
UPDATE mcp_queue_request
SET status = CASE WHEN response_correlation_key IS NOT NULL THEN 3 ELSE 2 END,
    response = :response,
    receipt_handle = NULL,
    updated_at = NOW()
WHERE receipt_handle = :receipt_handle
RETURNING mcp_queue_request.id;

-- name: ExtendMcpQueueRequestLease
-- Renews the lease on a request that is taking a long time to serve.
UPDATE mcp_queue_request
SET redeliver_at = :redeliver_at,
    updated_at = NOW()
WHERE receipt_handle = :receipt_handle
RETURNING mcp_queue_request.id;

-- name: ReleaseMcpQueueRequest
-- Hands a delivered request straight back, so another relay takes it now rather
-- than when the lease would have expired. The handle is cleared, which retires it.
UPDATE mcp_queue_request
SET status = 0,
    receipt_handle = NULL,
    redeliver_at = NULL,
    updated_at = NOW()
WHERE receipt_handle = :receipt_handle
RETURNING mcp_queue_request.id;

-- name: GetIDForConnectionRequest
SELECT id
FROM mcp_queue_request
WHERE connection_id = :connection_id
AND request_id = :request_id;

-- name: TakeQueueRequestResponse
-- Reads and deletes the answer to a synchronous request.
DELETE FROM mcp_queue_request
WHERE connection_id = :connection_id
AND request_id = :request_id
AND status = 2
RETURNING mcp_queue_request.response,
          mcp_queue_request.response_correlation_key;

-- name: TakeDueAsyncResponse
-- Reads and deletes the oldest reply that has a run to resume and is due at
-- now. A reply that fails to resume its run is kept by rolling this back.
WITH selected_request AS (
    SELECT id FROM mcp_queue_request
    WHERE status = 3
    AND response_correlation_key IS NOT NULL
    AND (reply_retry_at IS NULL OR reply_retry_at <= :now)
    ORDER BY id ASC
    LIMIT 1
)
DELETE FROM mcp_queue_request
WHERE id = (SELECT id FROM selected_request)
RETURNING mcp_queue_request.id,
          mcp_queue_request.response,
          mcp_queue_request.response_correlation_key,
          mcp_queue_request.reply_attempts;

-- name: RetryAsyncResponse
-- Puts off a reply that failed to resume its run until retry_at.
UPDATE mcp_queue_request
SET reply_attempts = reply_attempts + 1,
    reply_retry_at = :retry_at
WHERE id = :id
AND status = 3;

-- name: NextAsyncResponseRetry
-- When the earliest put-off reply is due, or null when none is.
SELECT MIN(reply_retry_at)
FROM mcp_queue_request
WHERE status = 3
AND response_correlation_key IS NOT NULL
AND reply_retry_at IS NOT NULL;

-- name: FindStalledMcpQueueRequests
-- Tool calls and resource reads that are waiting to be claimed: never claimed,
-- or claimed by a relay whose lease expired, such as one that died.
--
-- A call is pinned to the definition its arguments were built from, and a read to
-- the capability it needs, so one that no attached relay declares will never be
-- claimed. The sweep decides which
-- of these are genuinely stranded and which are merely waiting for a relay to come
-- back; this only finds the candidates, a page at a time after the id :after.
SELECT id,
       connection_id,
       request_id,
       tags,
       required_tool,
       required_tool_hash,
       required_capability,
       created_at
FROM mcp_queue_request
WHERE status IN (0, 1)
AND (status = 0 OR (redeliver_at IS NOT NULL AND redeliver_at < NOW()))
AND (required_tool_hash IS NOT NULL OR required_capability IS NOT NULL)
AND created_at < :stalled_before
AND id > :after
ORDER BY id ASC
LIMIT 200;

-- name: FailMcpQueueRequest
-- Answers a request no relay holds, so the run waiting on it gets an error
-- instead of waiting forever: one never claimed, or one whose lease expired.
--
-- Keyed by id rather than by a receipt, because no relay holds it. The receipt
-- is cleared, so a relay whose lease expired cannot answer it later. The status
-- condition makes it safe for several nodes to sweep at once: whoever gets there
-- first wins and the rest match nothing.
UPDATE mcp_queue_request
SET status = CASE WHEN response_correlation_key IS NOT NULL THEN 3 ELSE 2 END,
    response = :response,
    receipt_handle = NULL,
    redeliver_at = NULL,
    updated_at = NOW()
WHERE id = :id
AND (status = 0 OR (status = 1 AND redeliver_at IS NOT NULL AND redeliver_at < NOW()))
RETURNING mcp_queue_request.id;

-- name: DeleteUnreadMcpQueueResponses
-- Deletes up to 1,000 answered requests last changed before :answered_before.
-- An answer is deleted when it is read, so these are answers nobody will read,
-- such as one whose caller's process ended while it waited.
DELETE FROM mcp_queue_request
WHERE id IN (
    SELECT id FROM mcp_queue_request
    WHERE status = 2
    AND updated_at < :answered_before
    ORDER BY id ASC
    LIMIT 1000
)
RETURNING mcp_queue_request.id;

-- name: DeleteMcpQueueRequest
-- Deletes the request queued under a request id, whatever its status. A relay
-- holding it finds its receipt matches nothing.
DELETE FROM mcp_queue_request
WHERE connection_id = :connection_id
AND request_id = :request_id;
