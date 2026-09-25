-- +goose Up

-- Tags change how an agent behaves, because a model set rule picks the model by
-- them. Everything that changes behavior belongs to the version that states it,
-- so the tags move to the version and a new version copies the ones it follows.
ALTER TABLE agent_version ADD COLUMN tags TEXT;

UPDATE agent_version
SET tags = (SELECT a.tags FROM agent a WHERE a.id = agent_version.agent_id);

ALTER TABLE agent DROP COLUMN tags;

-- +goose Down

ALTER TABLE agent ADD COLUMN tags TEXT;

UPDATE agent
SET tags = (
    SELECT av.tags
    FROM agent_version av
    WHERE av.agent_id = agent.id AND av.is_latest = 1
);

ALTER TABLE agent_version DROP COLUMN tags;
