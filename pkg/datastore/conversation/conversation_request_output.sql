-- name: CreateConversationRequestOutput
INSERT INTO conversation_request_output (
    request_id,
    item_type,
    data,
    resume_token,
    in_reply_to,
    created_at
) VALUES (
    :request_id,
    :item_type,
    :data,
    :resume_token,
    :in_reply_to,
    NOW()
) RETURNING *;

-- name: FindConversationRequestOutputsForRequestID
SELECT *
FROM conversation_request_output
WHERE request_id = :request_id
AND id > :after_id
ORDER BY id ASC;

-- name: FindConversationRequestOutput
SELECT * 
FROM conversation_request_output
WHERE request_id = :request_id AND id = :output_id;

-- name: FindLatestConversationRequestOutput
SELECT *
FROM conversation_request_output
WHERE request_id = :request_id
ORDER BY id DESC
LIMIT 1;