-- name: CreateConversationArtifact
INSERT INTO 
    conversation_artifact(
        conversation_id,
        url,
        mime_type,
        prompt_instructions,
        metadata,
        operations,
        handle_id,
        created_at, 
        updated_at
    )
VALUES 
    (
        :conversation_id,
        :url,
        :mime_type,
        :prompt_instructions,
        :metadata,
        :operations,
        partite_gen_random_id(),
        NOW(),
        NOW()
    )
ON CONFLICT(conversation_id, url) DO UPDATE SET
    mime_type = :mime_type,
    prompt_instructions = :prompt_instructions,
    metadata = :metadata,
    operations = :operations,
    updated_at = NOW()
RETURNING *;

-- name: FindConversationArtifactsByConversationID
SELECT 
    *
FROM conversation_artifact
WHERE
    conversation_id = :conversation_id;

-- name: DeleteConversationArtifactByHandleID
DELETE FROM conversation_artifact
WHERE
    conversation_id = :conversation_id
    AND handle_id = :handle_id;