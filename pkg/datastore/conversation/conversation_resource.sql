-- name: CreateConversationResource
-- A resource already in the conversation keeps its row: the update changes
-- nothing, and the row returned is the one written first, with its handle.
INSERT INTO
    conversation_resource(
        conversation_id,
        handle,
        source,
        uri,
        name,
        description,
        mime_type,
        meta,
        created_at
    )
VALUES
    (
        :conversation_id,
        :handle,
        :source,
        :uri,
        :name,
        :description,
        :mime_type,
        :meta,
        NOW()
    )
ON CONFLICT(conversation_id, source, uri) DO UPDATE SET
    conversation_id = conversation_resource.conversation_id
RETURNING *;

-- name: FindConversationResourcesByConversationID
SELECT
    *
FROM conversation_resource
WHERE
    conversation_id = :conversation_id
ORDER BY id;

-- name: FindConversationResourceBySourceAndURI
SELECT
    *
FROM conversation_resource
WHERE
    conversation_id = :conversation_id
    AND source = :source
    AND uri = :uri;
