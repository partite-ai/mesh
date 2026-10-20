-- +goose Up

-- A client secret can exist before it belongs to a client, so it can be shown
-- at the moment it is asked for rather than after a save. A client takes it
-- when the client is saved.
--
-- An unattached secret signs nothing in: a sign-in finds secrets through their
-- client, so a secret with none matches no row.
CREATE TABLE access_point_client_secret_new (
    id                      INTEGER PRIMARY KEY AUTOINCREMENT,
    access_point_client_id  INTEGER REFERENCES access_point_client (id) ON DELETE CASCADE,
    secret_hash             BLOB NOT NULL,
    expires_at              TIMESTAMP,
    last_used_at            TIMESTAMP,
    created_at              TIMESTAMP NOT NULL
);

INSERT INTO access_point_client_secret_new (id, access_point_client_id, secret_hash, expires_at, last_used_at, created_at)
SELECT id, access_point_client_id, secret_hash, expires_at, last_used_at, created_at
FROM access_point_client_secret;

DROP TABLE access_point_client_secret;
ALTER TABLE access_point_client_secret_new RENAME TO access_point_client_secret;

CREATE INDEX IF NOT EXISTS idx_access_point_client_secret_client_id ON access_point_client_secret (access_point_client_id);

-- Finds secrets nothing has claimed, for the cleanup that discards them.
CREATE INDEX IF NOT EXISTS idx_access_point_client_secret_unattached ON access_point_client_secret (created_at)
WHERE access_point_client_id IS NULL;

-- +goose Down
DELETE FROM access_point_client_secret WHERE access_point_client_id IS NULL;
DROP INDEX IF EXISTS idx_access_point_client_secret_unattached;
CREATE TABLE access_point_client_secret_old (
    id                      INTEGER PRIMARY KEY AUTOINCREMENT,
    access_point_client_id  INTEGER NOT NULL REFERENCES access_point_client (id) ON DELETE CASCADE,
    secret_hash             BLOB NOT NULL,
    expires_at              TIMESTAMP,
    last_used_at            TIMESTAMP,
    created_at              TIMESTAMP NOT NULL
);
INSERT INTO access_point_client_secret_old (id, access_point_client_id, secret_hash, expires_at, last_used_at, created_at)
SELECT id, access_point_client_id, secret_hash, expires_at, last_used_at, created_at
FROM access_point_client_secret;
DROP TABLE access_point_client_secret;
ALTER TABLE access_point_client_secret_old RENAME TO access_point_client_secret;
CREATE INDEX IF NOT EXISTS idx_access_point_client_secret_client_id ON access_point_client_secret (access_point_client_id);
