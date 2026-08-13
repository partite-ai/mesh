-- name: CreateAgentVersion
WITH old_version AS MATERIALIZED (
    SELECT
        *
    FROM
        agent_version
    WHERE
        agent_id = :agent_id AND is_latest = true
)
INSERT INTO agent_version (
    agent_id,
    is_latest,
    ordinal,
    label, 
    identity, 
    task_instructions, 
    model_complexity,
    input_message_type, 
    send_thinking_to_user,
    send_messages_to_user,
    ask_questions_to_user,
    preserve_conversation_history,
    created_at
) VALUES (
    :agent_id,
    true,
    (SELECT COALESCE(MAX(ordinal)+1, 1) FROM agent_version WHERE agent_id = :agent_id), 
    :label,
    CASE WHEN :identity.IsSet OR (SELECT COUNT(*) AS cnt FROM old_version) = 0 THEN :identity ELSE (SELECT identity FROM old_version) END,
    CASE WHEN :task_instructions.IsSet OR (SELECT COUNT(*) AS cnt FROM old_version) = 0 THEN :task_instructions ELSE (SELECT task_instructions FROM old_version) END,
    CASE WHEN :model_complexity.IsSet OR (SELECT COUNT(*) AS cnt FROM old_version) = 0 THEN COALESCE(:model_complexity, 0) ELSE (SELECT model_complexity FROM old_version) END,
    CASE WHEN :input_message_type.IsSet OR (SELECT COUNT(*) AS cnt FROM old_version) = 0 THEN :input_message_type ELSE (SELECT input_message_type FROM old_version) END,
    CASE WHEN :send_thinking_to_user.IsSet OR (SELECT COUNT(*) AS cnt FROM old_version) = 0 THEN :send_thinking_to_user ELSE (SELECT send_thinking_to_user FROM old_version) END,
    CASE WHEN :send_messages_to_user.IsSet OR (SELECT COUNT(*) AS cnt FROM old_version) = 0 THEN :send_messages_to_user ELSE (SELECT send_messages_to_user FROM old_version) END,
    CASE WHEN :ask_questions_to_user.IsSet OR (SELECT COUNT(*) AS cnt FROM old_version) = 0 THEN :ask_questions_to_user ELSE (SELECT ask_questions_to_user FROM old_version) END,
    CASE WHEN :preserve_conversation_history.IsSet OR (SELECT COUNT(*) AS cnt FROM old_version) = 0 THEN :preserve_conversation_history ELSE (SELECT preserve_conversation_history FROM old_version) END,
    NOW()
) RETURNING *;

-- name: GetAgentVersion
SELECT 
    av.*,
    a.tags AS tags
FROM
    agent_version av
INNER JOIN
    agent a ON av.agent_id = a.id
WHERE
    av.id = :id;

-- name: GetLatestAgentVersion
SELECT 
    av.*,
    a.tags AS tags
FROM
    agent_version av
INNER JOIN
    agent a ON av.agent_id = a.id
WHERE
    agent_id = :agent_id AND is_latest = true;

-- name: FindAllAgentVersions
SELECT *, lead(id) OVER (ORDER BY __cursor :order!)  IS NULL AS __last FROM (
    SELECT
        av.*,
        a.tags AS tags,
        ordinal as __cursor
    FROM
        agent_version av
    INNER JOIN
        agent a ON av.agent_id = a.id
    WHERE
        agent_id = :agent_id
) av
WHERE --<when :cursor.IsSet
    __cursor :order!compare :cursor
AND --+when :query.IsSet
  id IN (
    SELECT rowid FROM agent_version_search(partite_search_query(:query))
  )    
--endwhen
ORDER BY
    __cursor :order!
LIMIT --<when :limit.IsSet
    :limit
--endwhen
;

-- name: FindAllAgentVersionsCount
SELECT 
    COUNT(*)
FROM
    agent_version
WHERE
    agent_id = :agent_id
AND --<when :query.IsSet
  id IN (
    SELECT rowid FROM agent_version_search(partite_search_query(:query))
  )
--endwhen
;

-- name: LabelAgentVersion
UPDATE agent_version
SET 
    label = :label
WHERE
    id = :agent_version_id
RETURNING *;

-- name: DeleteAgentVersion
DELETE FROM agent_version
WHERE
    id = :agent_version_id;