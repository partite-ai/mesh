-- name: CreateConversationResource
-- A link already in the conversation keeps its row: the update changes
-- nothing, and the row returned is the one written first, with its handle.
INSERT INTO
    conversation_resource(
        conversation_id,
        handle,
        kind,
        source,
        uri,
        name,
        description,
        mime_type,
        meta,
        asset_id,
        size,
        last_modified,
        user_only,
        read_of_handle,
        read_offset,
        read_limit,
        created_at
    )
VALUES
    (
        :conversation_id,
        :handle,
        :kind,
        :source,
        :uri,
        :name,
        :description,
        :mime_type,
        :meta,
        :asset_id,
        :size,
        :last_modified,
        :user_only,
        :read_of_handle,
        :read_offset,
        :read_limit,
        NOW()
    )
ON CONFLICT(conversation_id, source, uri) WHERE kind = 'link' DO UPDATE SET
    conversation_id = conversation_resource.conversation_id
RETURNING *;

-- name: FindConversationResourcesByConversationID
SELECT
    *
FROM conversation_resource
WHERE
    conversation_id = :conversation_id
ORDER BY id;

-- name: FindConversationLinkBySourceAndURI
SELECT
    *
FROM conversation_resource
WHERE
    conversation_id = :conversation_id
    AND kind = 'link'
    AND source = :source
    AND uri = :uri;
