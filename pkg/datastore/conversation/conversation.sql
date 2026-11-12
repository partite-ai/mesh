-- name: CreateConversation
INSERT INTO
    conversation(mesh_id, mesh_version_id, external_id, tags, notification_channel_id, tracing_enabled, owner_access_point_id, owner_issuer, owner_subject, route_id, created_at, updated_at, last_activity_at)
VALUES
    (:mesh_id, :mesh_version_id, :external_id, :tags, :notification_channel_id, :tracing_enabled, :owner_access_point_id, :owner_issuer, :owner_subject, :route_id, NOW(), NOW(), NOW()) RETURNING *;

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

-- name: DeleteIdleConversations
-- Deletes up to :limit idle conversations, the longest idle first. A
-- conversation is idle when nothing was added to it since :idle_since: it was
-- started before then, and no request or output of a request came after.
DELETE FROM conversation
WHERE id IN (
    SELECT id FROM conversation
    WHERE last_activity_at < :idle_since
    ORDER BY last_activity_at
    LIMIT :limit
);

-- name: DeleteConversation
DELETE FROM conversation WHERE id = :id;
