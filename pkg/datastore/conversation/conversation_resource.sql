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

-- name: FindConversationResourcesWithAssets
-- The resources of a conversation, with the asset each is held in when that
-- is still stored, but not the asset's data. With handles, only the resources
-- with those handles; with none, all of them.
SELECT
    conversation_resource.*,
    conversation_asset.expose_to_model AS asset_expose_to_model,
    conversation_blob.size AS asset_size,
    conversation_asset.filename AS asset_filename,
    conversation_asset.content_type AS asset_content_type,
    conversation_asset.blob_id AS asset_blob_id
FROM conversation_resource
LEFT JOIN conversation_asset ON conversation_asset.id = conversation_resource.asset_id
LEFT JOIN conversation_blob ON conversation_blob.id = conversation_asset.blob_id
WHERE conversation_resource.conversation_id = :conversation_id
--when :handles.HasValues
    AND conversation_resource.handle IN (:handles!)
--endwhen
ORDER BY conversation_resource.id;

-- name: HasConversationResources
SELECT EXISTS (SELECT 1 FROM conversation_resource WHERE conversation_id = :conversation_id);

-- name: FindConversationResourceArgumentMediaTypes
-- The media types of the resources of a conversation a tool can be handed by
-- URI, which are the kinds with a URI a server resolves, embedded resources
-- and links, and are not only for the user.
SELECT DISTINCT mime_type FROM conversation_resource
WHERE conversation_id = :conversation_id AND kind IN ('embedded', 'link') AND NOT user_only;

-- name: FindConversationLinkBySourceAndURI
SELECT
    *
FROM conversation_resource
WHERE
    conversation_id = :conversation_id
    AND kind = 'link'
    AND source = :source
    AND uri = :uri;
