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

-- name: findRequestStatusOutputs
-- The outputs that give these requests their status: the outputs that end
-- them, and the first :open_task_limit tasks of each that have no response.
WITH open_task AS (
    SELECT task.id, ROW_NUMBER() OVER (PARTITION BY task.request_id ORDER BY task.id) AS place
    FROM conversation_request_output task
    WHERE task.request_id IN (:request_ids!)
      AND task.item_type = 'task'
      AND NOT EXISTS (
          SELECT 1 FROM conversation_request_output reply
          WHERE reply.request_id = task.request_id
            AND reply.in_reply_to = task.id
            AND reply.item_type = 'task_response'
      )
)
SELECT * FROM conversation_request_output
WHERE request_id IN (:request_ids!)
  AND (
      item_type IN ('response', 'error', 'cancelled')
      OR id IN (SELECT id FROM open_task WHERE place <= :open_task_limit)
  )
ORDER BY id;
