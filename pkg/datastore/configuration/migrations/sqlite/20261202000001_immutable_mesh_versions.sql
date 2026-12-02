-- +goose Up
-- A mesh version is written once and never changes after. The draft, which
-- edits changed in place, gives way to the mesh's latest version: what a
-- request that names no version runs on.

DROP TRIGGER IF EXISTS update_mesh_version_set_draft;
DROP TRIGGER IF EXISTS update_mesh_version_insert_draft;
DROP INDEX IF EXISTS idx_mesh_version_draft;

-- The draft always has the mesh's highest ordinal, so it is the latest.
ALTER TABLE mesh_version RENAME COLUMN is_draft TO is_latest;
CREATE UNIQUE INDEX idx_mesh_version_latest ON mesh_version (mesh_id, is_latest) WHERE is_latest = 1;

-- +goose StatementBegin
CREATE TRIGGER insert_mesh_version_set_latest BEFORE INSERT ON mesh_version WHEN NEW.is_latest = 1
BEGIN
  UPDATE mesh_version SET is_latest = 0 WHERE mesh_id = NEW.mesh_id AND is_latest = 1;
END;
-- +goose StatementEnd

-- Deleting the latest version makes the newest one left the latest. A mesh
-- keeps at least one version for as long as it exists.
-- +goose StatementBegin
CREATE TRIGGER delete_mesh_version_move_latest AFTER DELETE ON mesh_version WHEN OLD.is_latest = 1
BEGIN
  SELECT CASE
    WHEN EXISTS (SELECT 1 FROM mesh WHERE id = OLD.mesh_id)
      AND NOT EXISTS (SELECT 1 FROM mesh_version WHERE mesh_id = OLD.mesh_id)
    THEN RAISE(ABORT, 'chk_mesh_keeps_a_version')
  END;
  UPDATE mesh_version SET is_latest = 1
  WHERE id = (SELECT id FROM mesh_version WHERE mesh_id = OLD.mesh_id ORDER BY ordinal DESC LIMIT 1);
END;
-- +goose StatementEnd

-- The same holds for agent versions.
-- +goose StatementBegin
CREATE TRIGGER delete_agent_version_move_latest AFTER DELETE ON agent_version WHEN OLD.is_latest = 1
BEGIN
  SELECT CASE
    WHEN EXISTS (SELECT 1 FROM agent WHERE id = OLD.agent_id)
      AND NOT EXISTS (SELECT 1 FROM agent_version WHERE agent_id = OLD.agent_id)
    THEN RAISE(ABORT, 'chk_agent_keeps_a_version')
  END;
  UPDATE agent_version SET is_latest = 1
  WHERE id = (SELECT id FROM agent_version WHERE agent_id = OLD.agent_id ORDER BY ordinal DESC LIMIT 1);
END;
-- +goose StatementEnd

-- Inputs and links are removed only with their version, so nothing is left
-- for these to clean up.
DROP TRIGGER IF EXISTS delete_input_cleanup_links;
DROP TRIGGER IF EXISTS delete_link_cleanup_links;

-- +goose StatementBegin
CREATE TRIGGER mesh_version_model_set_immutable BEFORE UPDATE OF model_set_id ON mesh_version
WHEN NEW.model_set_id <> OLD.model_set_id
BEGIN
  SELECT RAISE(ABORT, 'chk_mesh_version_immutable');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER input_immutable BEFORE UPDATE ON input
BEGIN
  SELECT RAISE(ABORT, 'chk_mesh_version_immutable');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER input_response_immutable BEFORE UPDATE ON input_response
BEGIN
  SELECT RAISE(ABORT, 'chk_mesh_version_immutable');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER link_immutable BEFORE UPDATE ON link
BEGIN
  SELECT RAISE(ABORT, 'chk_mesh_version_immutable');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER link_response_immutable BEFORE UPDATE ON link_response
BEGIN
  SELECT RAISE(ABORT, 'chk_mesh_version_immutable');
END;
-- +goose StatementEnd

DROP INDEX IF EXISTS idx_link_stable_id;
ALTER TABLE link DROP COLUMN stable_id;

ALTER TABLE input DROP COLUMN updated_at;
ALTER TABLE input_response DROP COLUMN updated_at;
ALTER TABLE link DROP COLUMN updated_at;
ALTER TABLE link_response DROP COLUMN updated_at;

-- +goose Down
DROP TRIGGER IF EXISTS mesh_version_model_set_immutable;
DROP TRIGGER IF EXISTS input_immutable;
DROP TRIGGER IF EXISTS input_response_immutable;
DROP TRIGGER IF EXISTS link_immutable;
DROP TRIGGER IF EXISTS link_response_immutable;

ALTER TABLE input ADD COLUMN updated_at TIMESTAMP NOT NULL DEFAULT '1970-01-01 00:00:00';
UPDATE input SET updated_at = created_at;
ALTER TABLE input_response ADD COLUMN updated_at TIMESTAMP NOT NULL DEFAULT '1970-01-01 00:00:00';
UPDATE input_response SET updated_at = created_at;
ALTER TABLE link ADD COLUMN updated_at TIMESTAMP NOT NULL DEFAULT '1970-01-01 00:00:00';
UPDATE link SET updated_at = created_at;
ALTER TABLE link_response ADD COLUMN updated_at TIMESTAMP NOT NULL DEFAULT '1970-01-01 00:00:00';
UPDATE link_response SET updated_at = created_at;

-- A column added to a table can't default to a function's result, so the
-- stable IDs are given after.
ALTER TABLE link ADD COLUMN stable_id TEXT NOT NULL DEFAULT '';
UPDATE link SET stable_id = partite_gen_random_id();
CREATE INDEX idx_link_stable_id ON link(stable_id);

-- +goose StatementBegin
CREATE TRIGGER delete_input_cleanup_links AFTER DELETE ON input
BEGIN
  DELETE FROM link WHERE link.from_agent_version_id = OLD.agent_version_id AND OLD.mesh_version_id = link.mesh_version_id
    AND NOT EXISTS (
      SELECT 1 FROM link l WHERE l.to_agent_version_id = OLD.agent_version_id AND OLD.mesh_version_id = l.mesh_version_id
    )
    AND NOT EXISTS (
      SELECT 1 FROM input i WHERE i.agent_version_id = OLD.agent_version_id AND OLD.mesh_version_id = i.mesh_version_id
    );
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER delete_link_cleanup_links AFTER DELETE ON link
BEGIN
  DELETE FROM link WHERE link.from_agent_version_id = OLD.to_agent_version_id AND OLD.mesh_version_id = link.mesh_version_id
    AND NOT EXISTS (
      SELECT 1 FROM link l WHERE l.to_agent_version_id = OLD.to_agent_version_id AND OLD.mesh_version_id = l.mesh_version_id
    )
    AND NOT EXISTS (
      SELECT 1 FROM input i WHERE i.agent_version_id = OLD.to_agent_version_id AND OLD.mesh_version_id = i.mesh_version_id
    );
END;
-- +goose StatementEnd

DROP TRIGGER IF EXISTS delete_agent_version_move_latest;
DROP TRIGGER IF EXISTS delete_mesh_version_move_latest;
DROP TRIGGER IF EXISTS insert_mesh_version_set_latest;
DROP INDEX IF EXISTS idx_mesh_version_latest;

ALTER TABLE mesh_version RENAME COLUMN is_latest TO is_draft;
CREATE UNIQUE INDEX idx_mesh_version_draft ON mesh_version (mesh_id, is_draft) WHERE is_draft = 1;

-- +goose StatementBegin
CREATE TRIGGER update_mesh_version_set_draft BEFORE UPDATE OF is_draft ON mesh_version WHEN NEW.is_draft = 1
BEGIN
  UPDATE mesh_version SET is_draft = 0, updated_at = datetime('now', 'subsec') WHERE mesh_id = NEW.mesh_id AND is_draft = 1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER update_mesh_version_insert_draft BEFORE INSERT ON mesh_version WHEN NEW.is_draft = 1
BEGIN
  UPDATE mesh_version SET is_draft = 0, updated_at = datetime('now', 'subsec') WHERE mesh_id = NEW.mesh_id AND is_draft = 1;
END;
-- +goose StatementEnd
