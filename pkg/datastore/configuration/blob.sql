-- name: createBlob
INSERT INTO configuration_blob (size, data, blob_key, created_at)
VALUES (:size, :data, :blob_key, NOW())
RETURNING id;

-- name: getBlob
SELECT id, size, data, blob_key, created_at FROM configuration_blob WHERE id = :id;

-- name: findBlobsPendingDelete
-- Up to :limit keys whose content is to be deleted that were never tried, or
-- were last tried before :retry_after, oldest first.
SELECT id, blob_key, attempts
FROM configuration_blob_pending_delete
WHERE last_attempt_at IS NULL OR last_attempt_at < :retry_after
ORDER BY id
LIMIT :limit;

-- name: deleteBlobPendingDeletes
DELETE FROM configuration_blob_pending_delete WHERE id IN (:ids!);

-- name: markBlobPendingDeletesFailed
UPDATE configuration_blob_pending_delete
SET attempts = attempts + 1,
    last_attempt_at = NOW(),
    last_error = :last_error
WHERE id IN (:ids!);
