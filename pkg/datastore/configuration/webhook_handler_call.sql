-- name: CreateWebhookHandlerCall
INSERT INTO webhook_handler_call (
    webhook_destination_id,
    outcome,
    status,
    message,
    error,
    output,
    duration_ms,
    request_method,
    request_headers,
    request_body,
    request_body_size,
    conversation_id,
    created_at
) VALUES (
    :webhook_destination_id,
    :outcome,
    :status,
    :message,
    :error,
    :output,
    :duration_ms,
    :request_method,
    :request_headers,
    :request_body,
    :request_body_size,
    :conversation_id,
    NOW()
);

-- name: FindWebhookHandlerCallsByDestinationID
SELECT * FROM webhook_handler_call WHERE webhook_destination_id = :id ORDER BY id DESC;
