-- name: CreateOrUpdateConversationAttachment
INSERT INTO conversation_attachment (
  conversation_id,
  attachment_id,
  data,
  created_at,
  updated_at
)
VALUES (
  :conversation_id,
  :attachment_id,
  :data,
  NOW(),
  NOW()
)
ON CONFLICT (conversation_id, attachment_id) DO UPDATE SET
    data = :data,
    updated_at = NOW();

-- name: getConversationAttachmentForUpdate
SELECT * FROM conversation_attachment
WHERE 
  conversation_id = :conversation_id
  AND attachment_id = :attachment_id
:for_update!;
