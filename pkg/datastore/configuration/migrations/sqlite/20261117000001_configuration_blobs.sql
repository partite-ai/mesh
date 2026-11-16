-- +goose Up

-- The content of a particle artifact, a webhook handler artifact or a skill
-- file is kept in a blob: in the blob's data when it is small, else in the blob
-- store under blob_key. Each blob belongs to the one row that names it.
CREATE TABLE configuration_blob (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    size       INTEGER NOT NULL,
    data       BLOB,
    blob_key   TEXT,
    created_at TIMESTAMP NOT NULL,
    -- The row whose content was moved to the blob by this migration, dropped
    -- once every row names its blob.
    moved_from    TEXT,
    moved_from_id INTEGER
);

-- Deleting a blob whose content is in the blob store queues its key here, in
-- the same transaction, and a cleanup deletes the content from the blob store.
CREATE TABLE configuration_blob_pending_delete (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    blob_key        TEXT NOT NULL,
    enqueued_at     TIMESTAMP NOT NULL,
    last_attempt_at TIMESTAMP,
    attempts        INTEGER NOT NULL DEFAULT 0,
    last_error      TEXT
);
CREATE INDEX idx_configuration_blob_pending_delete_last_attempt_at ON configuration_blob_pending_delete (last_attempt_at);

-- +goose StatementBegin
CREATE TRIGGER configuration_blob_queues_its_content AFTER DELETE ON configuration_blob
WHEN OLD.blob_key IS NOT NULL
BEGIN
    INSERT INTO configuration_blob_pending_delete (blob_key, enqueued_at) VALUES (OLD.blob_key, NOW());
END;
-- +goose StatementEnd

-- The content of each row moves to a blob of its own. A column added here
-- can't be NOT NULL, and one with a foreign key couldn't be dropped again, so
-- blob_id has neither; every row is written with one.
CREATE INDEX idx_configuration_blob_moved_from ON configuration_blob (moved_from, moved_from_id);

INSERT INTO configuration_blob (size, data, created_at, moved_from, moved_from_id)
SELECT length(CAST(artifact_bytes AS BLOB)), artifact_bytes, created_at, 'particle_artifact', id FROM particle_artifact;
ALTER TABLE particle_artifact ADD COLUMN blob_id INTEGER;
UPDATE particle_artifact SET blob_id = (
    SELECT id FROM configuration_blob WHERE moved_from = 'particle_artifact' AND moved_from_id = particle_artifact.id
);
ALTER TABLE particle_artifact DROP COLUMN artifact_bytes;

INSERT INTO configuration_blob (size, data, created_at, moved_from, moved_from_id)
SELECT length(CAST(artifact_bytes AS BLOB)), artifact_bytes, created_at, 'webhook_handler_artifact', id FROM webhook_handler_artifact;
ALTER TABLE webhook_handler_artifact ADD COLUMN blob_id INTEGER;
UPDATE webhook_handler_artifact SET blob_id = (
    SELECT id FROM configuration_blob WHERE moved_from = 'webhook_handler_artifact' AND moved_from_id = webhook_handler_artifact.id
);
ALTER TABLE webhook_handler_artifact DROP COLUMN artifact_bytes;

INSERT INTO configuration_blob (size, data, created_at, moved_from, moved_from_id)
SELECT length(CAST(content AS BLOB)), CAST(content AS BLOB), created_at, 'skill_file', id FROM skill_file;
ALTER TABLE skill_file ADD COLUMN blob_id INTEGER;
UPDATE skill_file SET blob_id = (
    SELECT id FROM configuration_blob WHERE moved_from = 'skill_file' AND moved_from_id = skill_file.id
);
ALTER TABLE skill_file DROP COLUMN content;

DROP INDEX idx_configuration_blob_moved_from;
ALTER TABLE configuration_blob DROP COLUMN moved_from;
ALTER TABLE configuration_blob DROP COLUMN moved_from_id;

-- A deleted row takes its blob with it, and a skill file given new content
-- takes its old blob.
-- +goose StatementBegin
CREATE TRIGGER particle_artifact_deletes_its_blob AFTER DELETE ON particle_artifact
BEGIN
    DELETE FROM configuration_blob WHERE id = OLD.blob_id;
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER webhook_handler_artifact_deletes_its_blob AFTER DELETE ON webhook_handler_artifact
BEGIN
    DELETE FROM configuration_blob WHERE id = OLD.blob_id;
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER skill_file_deletes_its_blob AFTER DELETE ON skill_file
BEGIN
    DELETE FROM configuration_blob WHERE id = OLD.blob_id;
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER skill_file_deletes_its_replaced_blob AFTER UPDATE OF blob_id ON skill_file
WHEN OLD.blob_id IS NOT NEW.blob_id
BEGIN
    DELETE FROM configuration_blob WHERE id = OLD.blob_id;
END;
-- +goose StatementEnd

-- +goose Down

DROP TRIGGER IF EXISTS skill_file_deletes_its_replaced_blob;
DROP TRIGGER IF EXISTS skill_file_deletes_its_blob;
DROP TRIGGER IF EXISTS webhook_handler_artifact_deletes_its_blob;
DROP TRIGGER IF EXISTS particle_artifact_deletes_its_blob;

-- Content in the blob store isn't in the database, so it comes back empty.
ALTER TABLE skill_file ADD COLUMN content TEXT NOT NULL DEFAULT '';
UPDATE skill_file SET content = COALESCE(
    (SELECT CAST(data AS TEXT) FROM configuration_blob WHERE id = skill_file.blob_id), '');
ALTER TABLE skill_file DROP COLUMN blob_id;

ALTER TABLE webhook_handler_artifact ADD COLUMN artifact_bytes BLOB NOT NULL DEFAULT x'';
UPDATE webhook_handler_artifact SET artifact_bytes = COALESCE(
    (SELECT data FROM configuration_blob WHERE id = webhook_handler_artifact.blob_id), x'');
ALTER TABLE webhook_handler_artifact DROP COLUMN blob_id;

ALTER TABLE particle_artifact ADD COLUMN artifact_bytes BLOB NOT NULL DEFAULT x'';
UPDATE particle_artifact SET artifact_bytes = COALESCE(
    (SELECT data FROM configuration_blob WHERE id = particle_artifact.blob_id), x'');
ALTER TABLE particle_artifact DROP COLUMN blob_id;

DROP TRIGGER IF EXISTS configuration_blob_queues_its_content;
DROP TABLE configuration_blob_pending_delete;
DROP TABLE configuration_blob;
