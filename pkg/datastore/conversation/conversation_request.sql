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

-- name: ListDailyMeshVersionRequestCounts
SELECT
    conversation.mesh_version_id AS mesh_version_id,
    date_trunc('day', conversation_request.created_at AT TIME ZONE 'UTC') AS day,
    COUNT(DISTINCT conversation_request.id) AS request_count
FROM 
    conversation
JOIN 
    conversation_request ON conversation_request.conversation_id = conversation.id
WHERE 
    conversation.mesh_id = :mesh_id
AND 
    conversation_request.created_at >= :start
AND 
    conversation_request.created_at < :end
GROUP BY 
    conversation.mesh_version_id, date_trunc('day', conversation_request.created_at AT TIME ZONE 'UTC');