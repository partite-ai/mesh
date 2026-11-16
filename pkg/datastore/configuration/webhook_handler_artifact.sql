-- name: CreateWebhookHandlerArtifact
INSERT INTO webhook_handler_artifact (
    blob_id,
    artifact_sha256,
    created_at
) VALUES (
    :blob_id,
    :artifact_sha256,
    NOW()
) RETURNING id, blob_id, artifact_sha256, created_at;

-- name: GetWebhookHandlerArtifact
SELECT
    webhook_handler_artifact.id,
    webhook_handler_artifact.blob_id,
    webhook_handler_artifact.artifact_sha256,
    configuration_blob.size AS artifact_size,
    webhook_handler_artifact.created_at
FROM webhook_handler_artifact
JOIN configuration_blob ON configuration_blob.id = webhook_handler_artifact.blob_id
WHERE webhook_handler_artifact.id = :id;

-- name: DeleteWebhookHandlerArtifact
DELETE FROM webhook_handler_artifact WHERE id = :id;
