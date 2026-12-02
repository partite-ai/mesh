-- name: CreateLink
INSERT INTO link (
    mesh_version_id,
    name,
    description,
    from_agent_version_id,
    to_agent_version_id,
    transfers_control,
    created_at
) VALUES (
    :mesh_version_id,
    :name,
    :description,
    :from_agent_version_id,
    :to_agent_version_id,
    :transfers_control,
    NOW()
) RETURNING *;

-- name: FindLinksForMeshVersion
SELECT * FROM link WHERE mesh_version_id = :mesh_version_id;

-- name: FindOutboundLinksForAgentVersion
SELECT * FROM link WHERE from_agent_version_id = :agent_version_id;

-- name: FindInboundLinksForAgentVersion
SELECT * FROM link WHERE to_agent_version_id = :agent_version_id;
