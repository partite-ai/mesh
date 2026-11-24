-- name: GetConversationRequest
SELECT * FROM conversation_request WHERE id = :id;

-- name: CreateConversationRequest
INSERT INTO 
    conversation_request(conversation_id, request, status, tags, created_at, updated_at)
VALUES
    (:conversation_id, :request, :status, :tags, NOW(), NOW()) RETURNING *;

-- name: getConversationRequest
SELECT * FROM conversation_request WHERE conversation_id = :conversation_id AND id = :request_id :forUpdate!;

-- name: SetRequestStatus
UPDATE conversation_request SET status = :status WHERE id = :request_id;

-- name: FindConversationRequestsByConversationID
SELECT * FROM conversation_request WHERE conversation_id = :conversation_id ORDER BY id ASC;

-- name: findConversationRequestsByIDs
SELECT * FROM conversation_request WHERE conversation_id = :conversation_id AND id IN (:request_ids!) ORDER BY id ASC;

-- name: findRequestsOfConversationsWithStatus
-- The requests with :status of the conversations with these IDs.
SELECT id, conversation_id FROM conversation_request
WHERE conversation_id IN (:conversation_ids!) AND status = :status
ORDER BY id :forUpdate!;

-- name: FindRequestsByWindow
WITH page AS (
    SELECT r.id AS request_id, r.conversation_id, c.mesh_version_id, r.created_at
    FROM conversation_request r
    JOIN conversation c ON c.id = r.conversation_id
    WHERE c.mesh_id = :mesh_id
      AND r.created_at >= :start_time AND r.created_at < :end_time
      AND --<when :params.HasExcludedTags
          NOT COALESCE(partite_json_array_contains(r.tags, :excluded_tags), false)
      --endwhen
      AND --<when :cursor.IsSet
          r.id > :cursor
      --endwhen
    ORDER BY r.id
    LIMIT (:limit + 1)
)
SELECT request_id, conversation_id, mesh_version_id, created_at,
       request_id AS __cursor,
       LEAD(request_id) OVER (ORDER BY request_id) IS NULL AS __last
FROM page ORDER BY request_id LIMIT :limit;


-- name: FindConversationRequestsAfter
-- Up to :limit requests of a conversation that come after the request
-- :after_id, oldest first. The page is picked by ID alone, so the requests
-- left out are never read.
SELECT * FROM conversation_request
WHERE id IN (
    SELECT id FROM conversation_request
    WHERE conversation_id = :conversation_id AND id > :after_id
    ORDER BY id
    LIMIT :limit
)
ORDER BY id;
