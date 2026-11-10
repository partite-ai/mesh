-- +goose Up

-- Each row repeats the workspace and the conversation its namespace names,
-- "ws-g/{workspace}" or "ws-c/{conversation}/{workspace}", so deleting a
-- workspace's values or a conversation's values goes through an index
-- rather than a LIKE that reads the whole table.
ALTER TABLE workspace_kv ADD COLUMN workspace_id TEXT NOT NULL DEFAULT '';
ALTER TABLE workspace_kv ADD COLUMN conversation_id TEXT;

UPDATE workspace_kv SET workspace_id = substr(namespace, 6)
WHERE substr(namespace, 1, 5) = 'ws-g/';

UPDATE workspace_kv SET
    conversation_id = substr(namespace, 6, instr(substr(namespace, 6), '/') - 1),
    workspace_id = substr(substr(namespace, 6), instr(substr(namespace, 6), '/') + 1)
WHERE substr(namespace, 1, 5) = 'ws-c/';

CREATE INDEX IF NOT EXISTS idx_workspace_kv_workspace_id ON workspace_kv (workspace_id);
CREATE INDEX IF NOT EXISTS idx_workspace_kv_conversation_id ON workspace_kv (conversation_id)
    WHERE conversation_id IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS idx_workspace_kv_conversation_id;
DROP INDEX IF EXISTS idx_workspace_kv_workspace_id;
ALTER TABLE workspace_kv DROP COLUMN conversation_id;
ALTER TABLE workspace_kv DROP COLUMN workspace_id;
