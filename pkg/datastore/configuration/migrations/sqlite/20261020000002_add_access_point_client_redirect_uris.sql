-- +goose Up

-- Where the access point's authorization endpoint may send a client back to
-- with a code. A client with none can't use the authorization code flow.
CREATE TABLE IF NOT EXISTS access_point_client_redirect_uri (
    id                      INTEGER PRIMARY KEY AUTOINCREMENT,
    access_point_client_id  INTEGER NOT NULL REFERENCES access_point_client (id) ON DELETE CASCADE,
    uri                     TEXT NOT NULL,
    created_at              TIMESTAMP NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_access_point_client_redirect_uri_client_id ON access_point_client_redirect_uri (access_point_client_id);

-- +goose Down
DROP TABLE IF EXISTS access_point_client_redirect_uri;
