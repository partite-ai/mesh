-- name: CreateWebhookHandlerArtifact
INSERT INTO webhook_handler_artifact (
    artifact_bytes,
    artifact_sha256,
    created_at
) VALUES (
    :artifact_bytes,
    :artifact_sha256,
    NOW()
) RETURNING id, artifact_bytes, artifact_sha256, octet_length(artifact_bytes) AS artifact_size, created_at;

-- name: GetWebhookHandlerArtifact
SELECT id, artifact_bytes, artifact_sha256, octet_length(artifact_bytes) AS artifact_size, created_at
FROM webhook_handler_artifact
WHERE id = :id;

-- name: GetWebhookHandlerArtifactWithoutBytes
SELECT id, artifact_sha256, octet_length(artifact_bytes) AS artifact_size, created_at
FROM webhook_handler_artifact
WHERE id = :id;

-- name: DeleteWebhookHandlerArtifact
DELETE FROM webhook_handler_artifact WHERE id = :id;
