-- name: CreateCheckpoint
INSERT INTO 
    checkpoint(conversation_id, node_id, node_state, response_links, created_at)
VALUES 
    (:conversation_id, :node_id, :node_state, :response_links, NOW())
RETURNING *;
  
-- name: FindCheckpoint
SELECT 
    *
FROM
    checkpoint
WHERE
    id = :checkpoint_id
    AND conversation_id = :conversation_id;
