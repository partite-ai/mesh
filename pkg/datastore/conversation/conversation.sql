-- name: CreateConversation
INSERT INTO
    conversation(mesh_id, mesh_version_id, external_id, tags, notification_channel_id, tracing_enabled, owner_access_point_id, owner_issuer, owner_subject, route_id, created_at, updated_at)
VALUES
    (:mesh_id, :mesh_version_id, :external_id, :tags, :notification_channel_id, :tracing_enabled, :owner_access_point_id, :owner_issuer, :owner_subject, :route_id, NOW(), NOW()) RETURNING *;

-- name: GetConversation
SELECT * FROM conversation WHERE id = :id;

-- name: GetConversationByExternalID
SELECT * FROM conversation WHERE external_id = :external_id;

-- name: IncrementConversationLastTurnSequence
UPDATE conversation
SET last_turn_sequence = last_turn_sequence + 1
WHERE id = :id
RETURNING last_turn_sequence;

-- name: IncrementConversationLastResourceNumber
UPDATE conversation
SET last_resource_number = last_resource_number + 1
WHERE id = :id
RETURNING last_resource_number;

-- name: FindIdleConversations
-- A conversation is idle when it was started before :idle_since and nothing
-- was added to it since: no request, and no output of a request.
SELECT * FROM conversation
WHERE created_at < :idle_since
AND NOT EXISTS (
    SELECT 1 FROM conversation_request
    WHERE conversation_request.conversation_id = conversation.id
    AND conversation_request.created_at >= :idle_since
)
AND NOT EXISTS (
    SELECT 1 FROM conversation_request
    JOIN conversation_request_output ON conversation_request_output.request_id = conversation_request.id
    WHERE conversation_request.conversation_id = conversation.id
    AND conversation_request_output.created_at >= :idle_since
)
ORDER BY id
LIMIT :limit;

-- name: DeleteConversation
DELETE FROM conversation WHERE id = :id;
