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
