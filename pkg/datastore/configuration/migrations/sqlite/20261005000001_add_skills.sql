-- +goose Up
-- +goose StatementBegin
-- A Skill is a set of instructions an agent loads when a task calls for them,
-- with the files those instructions refer to. It is uploaded as a skill
-- folder, and each of its files is a skill_file row as it was written, SKILL.md
-- among them. Declared name, description and instructions are read from that
-- SKILL.md.
--
-- The name is the skill's own name here and is unique; the declared name is
-- what an agent sees, and two skills may declare the same one. Agents read a
-- skill as it is now, so an upload over an existing skill changes it for every
-- agent version that uses it.
CREATE TABLE IF NOT EXISTS skill (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    name            TEXT NOT NULL,
    declared_name   TEXT NOT NULL,
    description     TEXT NOT NULL,
    instructions    TEXT NOT NULL,
    created_at      TIMESTAMP NOT NULL,
    updated_at      TIMESTAMP NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_skill_name
    ON skill (name);

-- One file of a skill, as it was written. Path is relative to the skill folder,
-- such as "SKILL.md" or "reference/forms.md". An upload replaces all of a skill's
-- files.
CREATE TABLE IF NOT EXISTS skill_file (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    skill_id        INTEGER NOT NULL,
    path            TEXT NOT NULL,
    content         TEXT NOT NULL,
    created_at      TIMESTAMP NOT NULL,
    updated_at      TIMESTAMP NOT NULL,
    UNIQUE (skill_id, path),
    FOREIGN KEY (skill_id) REFERENCES skill (id) ON DELETE CASCADE
);

-- A skill used by an agent can't be deleted until the agent stops using it.
CREATE TABLE IF NOT EXISTS skill_agent_association (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    agent_version_id    INTEGER NOT NULL,
    skill_id            INTEGER NOT NULL,
    created_at          TIMESTAMP NOT NULL,
    updated_at          TIMESTAMP NOT NULL,
    FOREIGN KEY (agent_version_id) REFERENCES agent_version (id) ON DELETE CASCADE,
    FOREIGN KEY (skill_id) REFERENCES skill (id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_skill_agent_association_unique
    ON skill_agent_association (agent_version_id, skill_id);
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS insert_agent_version_copy_skill_associations
AFTER INSERT ON agent_version WHEN NEW.is_latest = 1
BEGIN
  INSERT INTO skill_agent_association (
    agent_version_id,
    skill_id,
    created_at,
    updated_at
  ) SELECT
    NEW.id,
    skill_id,
    datetime('now', 'subsec'),
    datetime('now', 'subsec')
  FROM skill_agent_association
  WHERE agent_version_id = (
    SELECT id FROM agent_version
    WHERE agent_id = NEW.agent_id AND is_latest = 0
    ORDER BY ordinal DESC LIMIT 1
  );
END;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TRIGGER IF EXISTS insert_agent_version_copy_skill_associations;
DROP TABLE IF EXISTS skill_agent_association;
DROP TABLE IF EXISTS skill_file;
DROP TABLE IF EXISTS skill;
-- +goose StatementEnd
