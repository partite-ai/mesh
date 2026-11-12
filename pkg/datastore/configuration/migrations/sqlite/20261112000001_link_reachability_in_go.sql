-- +goose Up
-- Whether an input reaches a link is worked out in Go when a draft is edited,
-- since it depends on the whole draft and not on the order links are written.
-- +goose StatementBegin
DROP TRIGGER IF EXISTS validate_link_insert;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER validate_link_insert
BEFORE INSERT ON link
FOR EACH ROW
BEGIN
  -- From and to agent versions must be different agents
  SELECT
    CASE
      WHEN (
        SELECT agent_id FROM agent_version av
        WHERE av.id = NEW.to_agent_version_id
      ) = (
        SELECT agent_id FROM agent_version av
        WHERE av.id = NEW.from_agent_version_id
      ) THEN
            RAISE(ABORT, 'chk_self_link')
      END;

  -- To agent versions must exist
  SELECT
    CASE
      WHEN NOT EXISTS (SELECT * FROM agent_version WHERE id = NEW.to_agent_version_id) THEN
        RAISE(ABORT, 'chk_to_agent_version_not_exist')
      END;
END;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TRIGGER IF EXISTS validate_link_insert;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER validate_link_insert
BEFORE INSERT ON link
FOR EACH ROW
BEGIN
  SELECT
    CASE
      WHEN (
        SELECT COUNT(*) FROM link l
        WHERE l.to_agent_version_id = NEW.from_agent_version_id
          AND l.mesh_version_id = NEW.mesh_version_id
      ) + (
        SELECT COUNT(*) FROM input i
        WHERE i.agent_version_id = NEW.from_agent_version_id
          AND i.mesh_version_id = NEW.mesh_version_id
      ) = 0 THEN
            RAISE(ABORT, 'chk_unlinked_from_agent_version')
      END;

  SELECT
    CASE
      WHEN (
        SELECT agent_id FROM agent_version av
        WHERE av.id = NEW.to_agent_version_id
      ) = (
        SELECT agent_id FROM agent_version av
        WHERE av.id = NEW.from_agent_version_id
      ) THEN
            RAISE(ABORT, 'chk_self_link')
      END;

  SELECT
    CASE
      WHEN NOT EXISTS (SELECT * FROM agent_version WHERE id = NEW.to_agent_version_id) THEN
        RAISE(ABORT, 'chk_to_agent_version_not_exist')
      END;
END;
-- +goose StatementEnd
