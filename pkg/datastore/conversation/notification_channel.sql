-- name: CreateNotificationChannelIfAbsent
INSERT INTO notification_channel (external_id, last_offset)
VALUES (:external_id, 0)
ON CONFLICT DO NOTHING;

-- name: GetNotificationChannelByExternalID
SELECT * FROM notification_channel WHERE external_id = :external_id;

-- name: GetNotificationChannel
SELECT * FROM notification_channel WHERE id = :id;

-- name: IncrementNotificationChannelLastOffset
UPDATE notification_channel
SET last_offset = last_offset + 1
WHERE id = :id
RETURNING last_offset;
