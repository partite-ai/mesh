-- name: Get
SELECT * FROM input WHERE id = :id;

-- name: CreateInput
INSERT INTO input (
    mesh_version_id,
    name,
    agent_version_id,
    updated_at,
    created_at
) VALUES (
    (SELECT id FROM mesh_version WHERE mesh_id = :mesh_id AND is_draft = true),
    :name,
    (SELECT id FROM agent_version WHERE agent_id = :agent_id AND is_latest = true),
    NOW(),
    NOW()
) RETURNING *;

-- name: DeleteInput
DELETE FROM input 
WHERE name = :name 
AND mesh_version_id = (SELECT id FROM mesh_version WHERE mesh_id = :mesh_id AND is_draft = true)
RETURNING *;

-- name: FindInputsForMeshVersion
SELECT * FROM input WHERE mesh_version_id = :mesh_version_id;

-- name: UpdateInput
UPDATE input SET
    updated_at = NOW()

    --when :new_input_name.IsSet
    ,name = :new_input_name
    --endwhen

    --when :new_agent_version_id.IsSet
    ,agent_version_id = :new_agent_version_id
    --endwhen

WHERE mesh_version_id = (SELECT id FROM mesh_version WHERE mesh_id = :mesh_id AND is_draft = true) AND name = :name RETURNING *;

-- name: UpdateMeshInputAgentVersions
UPDATE input SET
    agent_version_id = :new_agent_version_id,
    updated_at = NOW()
WHERE mesh_version_id = (SELECT id FROM mesh_version WHERE mesh_id = :mesh_id AND is_draft = true) AND agent_version_id = :agent_version_id RETURNING *;

-- name: UpdateDraftAgentVersions
UPDATE input SET
    agent_version_id = :new_agent_version_id,
    updated_at = NOW()
FROM
    mesh_version,
	agent_version iav,
	agent_version nav
WHERE input.mesh_version_id = mesh_version.id AND mesh_version.is_draft
    AND iav.id = input.agent_version_id AND iav.agent_id = nav.agent_id
	AND nav.id = :new_agent_version_id;

-- name: AgentVersionInputCount
SELECT COUNT(*) FROM input
WHERE mesh_version_id = (SELECT id FROM mesh_version WHERE mesh_id = :mesh_id AND is_draft = true) AND agent_version_id = :agent_version_id;
