-- name: CreateOrUpdateConversationRequestAttachment
INSERT INTO conversation_request_attachment (
  request_id,
  attachment_id,
  data,
  created_at,
  updated_at
)
VALUES (
  :request_id,
  :attachment_id,
  :data,
  NOW(),
  NOW()
)
ON CONFLICT (request_id, attachment_id) DO UPDATE SET
    data = :data,
    updated_at = NOW();

-- name: getConversationRequestAttachmentForUpdate
SELECT * FROM conversation_request_attachment
WHERE 
  request_id = :request_id
  AND attachment_id = :attachment_id
:for_update!;
