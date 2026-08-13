-- name: CreateWebhookHandler
INSERT INTO webhook_handler (
    webhook_destination_id,
    type,
    config,
    code,
    created_at,
    updated_at
) VALUES (
    :webhook_destination_id,
    :type,
    :config,
    :code,
    NOW(),
    NOW()
);

-- name: DeleteWebhookHandlerByDestinationID
DELETE FROM
    webhook_handler
WHERE
    webhook_destination_id = :id;

-- name: UpdateWebhookHandlerByDestinationID
UPDATE webhook_handler SET
    updated_at = NOW()

    --when :type.IsSet
    , type = :type
    --endwhen

    --when :config.IsSet
    , config = :config
    --endwhen

    --when :code.IsSet
    , code = :code
    --endwhen
WHERE
    webhook_destination_id = :id
;

-- name: FindWebhookHandlerByDestinationID
SELECT * FROM webhook_handler WHERE webhook_destination_id = :id;