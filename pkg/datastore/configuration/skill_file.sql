-- name: CreateSkillFile
INSERT INTO skill_file (
    skill_id,
    path,
    content,
    created_at,
    updated_at
) VALUES (
    :skill_id,
    :path,
    :content,
    NOW(),
    NOW()
) RETURNING id, skill_id, path, octet_length(content) AS size, created_at, updated_at;

-- name: GetSkillFile
SELECT id, skill_id, path, content, octet_length(content) AS size, created_at, updated_at
FROM skill_file
WHERE id = :id;

-- name: GetSkillFileByPath
SELECT id, skill_id, path, content, octet_length(content) AS size, created_at, updated_at
FROM skill_file
WHERE skill_id = :skill_id AND path = :path;

-- name: FindSkillFilesForSkill
SELECT id, skill_id, path, octet_length(content) AS size, created_at, updated_at
FROM skill_file
WHERE skill_id = :skill_id
ORDER BY path;

-- name: FindSkillFilesForAgentVersion
-- The files an agent reads with read_skill_file. SKILL.md is left out: the
-- agent gets its instructions from load_skill.
SELECT
    skill_file.id,
    skill_file.skill_id,
    skill_file.path,
    octet_length(skill_file.content) AS size,
    skill_file.created_at,
    skill_file.updated_at
FROM skill_agent_association
INNER JOIN skill_file ON skill_agent_association.skill_id = skill_file.skill_id
WHERE skill_agent_association.agent_version_id = :agent_version_id
  AND skill_file.path <> 'SKILL.md'
ORDER BY skill_file.skill_id, skill_file.path;

-- name: DeleteSkillFilesForSkill
DELETE FROM skill_file WHERE skill_id = :skill_id;

-- name: FindSkillFilesWithContentForSkill
SELECT id, skill_id, path, content, octet_length(content) AS size, created_at, updated_at
FROM skill_file
WHERE skill_id = :skill_id
ORDER BY path;

-- name: CopySkillFiles
INSERT INTO skill_file (
    skill_id,
    path,
    content,
    created_at,
    updated_at
) SELECT
    :to_skill_id,
    path,
    content,
    NOW(),
    NOW()
FROM skill_file
WHERE skill_id = :from_skill_id;

-- name: UpsertSkillFile
INSERT INTO skill_file (
    skill_id,
    path,
    content,
    created_at,
    updated_at
) VALUES (
    :skill_id,
    :path,
    :content,
    NOW(),
    NOW()
) ON CONFLICT (skill_id, path) DO UPDATE
SET content = excluded.content,
    updated_at = NOW();

-- name: DeleteSkillFileByPath
DELETE FROM skill_file WHERE skill_id = :skill_id AND path = :path;
