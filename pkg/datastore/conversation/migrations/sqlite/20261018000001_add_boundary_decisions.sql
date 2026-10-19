-- +goose Up
ALTER TABLE conversation ADD COLUMN route_id TEXT;

CREATE TABLE IF NOT EXISTS boundary_decision (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    decision_id  TEXT NOT NULL,
    action       TEXT NOT NULL,
    outcome      TEXT NOT NULL,
    trace        TEXT NOT NULL,
    decided_at   TIMESTAMP NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_boundary_decision_decision_id ON boundary_decision (decision_id);
CREATE INDEX IF NOT EXISTS idx_boundary_decision_decided_at ON boundary_decision (decided_at);

-- +goose Down
DROP TABLE IF EXISTS boundary_decision;
ALTER TABLE conversation DROP COLUMN route_id;
