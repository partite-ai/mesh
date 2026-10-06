-- name: CreateSkill
INSERT INTO skill (
    name,
    declared_name,
    description,
    instructions,
    created_at,
    updated_at
) VALUES (
    :name,
    :declared_name,
    :description,
    :instructions,
    NOW(),
    NOW()
) RETURNING *;

-- name: CopySkill
-- Copies a skill to a new name. The copy has the content of the skill but none
-- of its files and none of the agents that use it.
INSERT INTO skill (
    name,
    declared_name,
    description,
    instructions,
    created_at,
    updated_at
) SELECT
    :name,
    declared_name,
    description,
    instructions,
    NOW(),
    NOW()
FROM skill
WHERE id = :id
RETURNING *;

-- name: GetSkill
SELECT id, name, declared_name, description, instructions, created_at, updated_at
FROM skill
WHERE id = :id;

-- name: GetSkillByName
SELECT id, name, declared_name, description, instructions, created_at, updated_at
FROM skill
WHERE name = :name;

-- name: FindSkillsForAgentVersion
SELECT
    skill.id,
    skill.name,
    skill.declared_name,
    skill.description,
    skill.instructions,
    skill.created_at,
    skill.updated_at
FROM skill_agent_association
INNER JOIN skill ON skill_agent_association.skill_id = skill.id
WHERE skill_agent_association.agent_version_id = :agent_version_id
ORDER BY skill.declared_name;

-- name: FindSkillsSharingAgentVersionsWithDeclaredName
-- The other skills of the agent versions that use a skill, with a given
-- declared name. An agent version can't hold two skills with the same
-- declared name, so a skill can't take the declared name of one of these.
SELECT DISTINCT
    other.id,
    other.name,
    other.declared_name,
    other.description,
    other.instructions,
    other.created_at,
    other.updated_at
FROM skill_agent_association own
INNER JOIN skill_agent_association shared
    ON shared.agent_version_id = own.agent_version_id
    AND shared.skill_id <> own.skill_id
INNER JOIN skill other ON other.id = shared.skill_id
WHERE own.skill_id = :skill_id
  AND other.declared_name = :declared_name;

-- name: FindAllSkills
SELECT
    id,
    name,
    declared_name,
    description,
    instructions,
    created_at,
    updated_at,
    :order_by! AS __cursor,
    lead(id) OVER (ORDER BY :order_by! :order!)  IS NULL AS __last
FROM
    skill
WHERE --<when :cursor.IsSet
    :order_by! :order!compare :cursor
AND --+when :query.IsSet
  (name LIKE '%' || :query || '%' OR declared_name LIKE '%' || :query || '%' OR description LIKE '%' || :query || '%')
--endwhen
ORDER BY
    :order_by! :order!
LIMIT --<when :limit.IsSet
    :limit
--endwhen
;

-- name: FindAllSkillsCount
SELECT COUNT(*) FROM skill
WHERE --<when :query.IsSet
  (name LIKE '%' || :query || '%' OR declared_name LIKE '%' || :query || '%' OR description LIKE '%' || :query || '%')
--endwhen
;

-- name: UpdateSkill
UPDATE skill
SET updated_at = NOW()

    --when :name.IsSet
    , name = :name
    --endwhen

    --when :declared_name.IsSet
    , declared_name = :declared_name
    --endwhen

    --when :description.IsSet
    , description = :description
    --endwhen

    --when :instructions.IsSet
    , instructions = :instructions
    --endwhen
WHERE id = :id
RETURNING *;

-- name: DeleteSkill
DELETE FROM skill WHERE id = :id;

-- name: GetSkillAgentCount
SELECT COUNT(DISTINCT agent.id)
FROM skill_agent_association
INNER JOIN agent_version ON skill_agent_association.agent_version_id = agent_version.id
INNER JOIN agent ON agent_version.agent_id = agent.id
WHERE skill_id = :skill_id;
