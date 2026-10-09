-- name: CreateTaskDefinitionUIForm
INSERT INTO task_definition_ui_form (
    task_definition_id,
    type,
    definition,
    created_at,
    updated_at
) VALUES (
    :task_definition_id,
    :type,
    :definition,
    NOW(),
    NOW()
) RETURNING *;

-- name: GetTaskDefinitionUIForm
SELECT id, task_definition_id, type, definition, created_at, updated_at
FROM task_definition_ui_form
WHERE id = :id;

-- name: FindTaskDefinitionUIFormsForTaskDefinition
SELECT id, task_definition_id, type, definition, created_at, updated_at
FROM task_definition_ui_form
WHERE task_definition_id = :task_definition_id
ORDER BY type;

-- name: DeleteTaskDefinitionUIForm
DELETE FROM task_definition_ui_form WHERE id = :id;

-- name: DeleteTaskDefinitionUIFormsForTaskDefinition
DELETE FROM task_definition_ui_form WHERE task_definition_id = :task_definition_id;
