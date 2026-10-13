-- +goose Up
CREATE TABLE IF NOT EXISTS credential (
    id                   INTEGER PRIMARY KEY AUTOINCREMENT,
    owner_kind           TEXT NOT NULL,
    owner_id             TEXT NOT NULL,
    name                 TEXT NOT NULL,
    method               TEXT NOT NULL,
    metadata             BLOB NOT NULL,
    token_grant          BLOB,
    access_token_type    TEXT,
    access_token_expiry  TIMESTAMP,
    version              INTEGER NOT NULL,
    created_at           TIMESTAMP NOT NULL,
    updated_at           TIMESTAMP NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_credential_owner_name ON credential (owner_kind, owner_id, name);

CREATE TABLE IF NOT EXISTS credential_secret (
    credential_id  INTEGER NOT NULL,
    role           TEXT NOT NULL,
    value          BLOB NOT NULL,

    PRIMARY KEY (credential_id, role),
    FOREIGN KEY (credential_id) REFERENCES credential (id) ON DELETE CASCADE
);

-- +goose Down
DROP TABLE IF EXISTS credential_secret;
DROP INDEX IF EXISTS idx_credential_owner_name;
DROP TABLE IF EXISTS credential;
