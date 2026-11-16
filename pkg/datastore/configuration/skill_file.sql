-- name: CreateSkillFile
INSERT INTO skill_file (
    skill_id,
    path,
    blob_id,
    created_at,
    updated_at
) VALUES (
    :skill_id,
    :path,
    :blob_id,
    NOW(),
    NOW()
) RETURNING id, skill_id, path, blob_id, created_at, updated_at;

-- name: GetSkillFile
SELECT skill_file.id, skill_file.skill_id, skill_file.path, skill_file.blob_id,
    configuration_blob.size, skill_file.created_at, skill_file.updated_at
FROM skill_file
JOIN configuration_blob ON configuration_blob.id = skill_file.blob_id
WHERE skill_file.id = :id;

-- name: GetSkillFileByPath
SELECT skill_file.id, skill_file.skill_id, skill_file.path, skill_file.blob_id,
    configuration_blob.size, skill_file.created_at, skill_file.updated_at
FROM skill_file
JOIN configuration_blob ON configuration_blob.id = skill_file.blob_id
WHERE skill_file.skill_id = :skill_id AND skill_file.path = :path;

-- name: FindSkillFilesForSkill
SELECT skill_file.id, skill_file.skill_id, skill_file.path, skill_file.blob_id,
    configuration_blob.size, skill_file.created_at, skill_file.updated_at
FROM skill_file
JOIN configuration_blob ON configuration_blob.id = skill_file.blob_id
WHERE skill_file.skill_id = :skill_id
ORDER BY skill_file.path;

-- name: FindSkillFilesForAgentVersion
-- The files an agent reads with read_skill_file. SKILL.md is left out: the
-- agent gets its instructions from load_skill.
SELECT
    skill_file.id,
    skill_file.skill_id,
    skill_file.path,
    skill_file.blob_id,
    configuration_blob.size,
    skill_file.created_at,
    skill_file.updated_at
FROM skill_agent_association
INNER JOIN skill_file ON skill_agent_association.skill_id = skill_file.skill_id
INNER JOIN configuration_blob ON configuration_blob.id = skill_file.blob_id
WHERE skill_agent_association.agent_version_id = :agent_version_id
  AND skill_file.path <> 'SKILL.md'
ORDER BY skill_file.skill_id, skill_file.path;

-- name: DeleteSkillFilesForSkill
DELETE FROM skill_file WHERE skill_id = :skill_id;

-- name: UpsertSkillFile
-- A file given new content takes a new blob, and its old blob is deleted.
INSERT INTO skill_file (
    skill_id,
    path,
    blob_id,
    created_at,
    updated_at
) VALUES (
    :skill_id,
    :path,
    :blob_id,
    NOW(),
    NOW()
) ON CONFLICT (skill_id, path) DO UPDATE
SET blob_id = excluded.blob_id,
    updated_at = NOW();

-- name: DeleteSkillFileByPath
DELETE FROM skill_file WHERE skill_id = :skill_id AND path = :path;
