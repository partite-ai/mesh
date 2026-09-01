-- name: CreateNotificationChannelQueueEntry
INSERT INTO notification_channel_queue (
    notification_channel_id,
    notification_channel_offset,
    request_output_id
) VALUES (
    :notification_channel_id,
    :notification_channel_offset,
    :request_output_id
);

-- name: FindNotificationChannelOutputs
SELECT
    q.notification_channel_offset AS notification_channel_offset,
    o.id AS output_id,
    o.item_type AS item_type,
    o.data AS data,
    o.in_reply_to AS in_reply_to,
    r.conversation_id AS conversation_id,
    c.external_id AS conversation_external_id,
    o.request_id AS request_id
FROM notification_channel_queue q
JOIN conversation_request_output o ON o.id = q.request_output_id
JOIN conversation_request r ON r.id = o.request_id
JOIN conversation c ON c.id = r.conversation_id
WHERE q.notification_channel_id = :notification_channel_id
  AND q.notification_channel_offset > :after_offset
ORDER BY q.notification_channel_offset ASC
LIMIT :limit;
