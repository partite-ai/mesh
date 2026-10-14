-- +goose Up

-- Checkpoints never change once they are written. A step adds a child to the
-- checkpoint it was taken from, and what happens to an action is written beside
-- it as a result or a suspension. Runs in flight when this migration runs are
-- dropped.
DROP TABLE IF EXISTS checkpoint_action;
ALTER TABLE checkpoint RENAME TO checkpoint_old;

-- Request attachments held only the count of model calls, which is now read
-- from the checkpoints.
DROP TABLE IF EXISTS conversation_request_attachment;

CREATE TABLE checkpoint (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    conversation_id  INTEGER NOT NULL REFERENCES conversation (id) ON DELETE CASCADE,
    request_id       INTEGER NOT NULL REFERENCES conversation_request (id) ON DELETE CASCADE,
    node_id          TEXT NOT NULL,
    response_links   TEXT,
    parent_id        INTEGER REFERENCES checkpoint (id) ON DELETE CASCADE,
    entry_id         INTEGER REFERENCES checkpoint (id) ON DELETE CASCADE,
    depth            INTEGER NOT NULL,
    final            BOOLEAN NOT NULL DEFAULT FALSE,
    failure_error    TEXT,
    failure_retry_at TIMESTAMP,
    failure_attempt  INTEGER,
    created_at       TIMESTAMP NOT NULL,

    -- An entry checkpoint has no parent and no entry, and is at depth zero.
    CHECK ((parent_id IS NULL) = (entry_id IS NULL)),
    CHECK ((parent_id IS NULL) = (depth = 0)),
    CHECK (depth >= 0),
    -- A failure has its error, retry time and attempt together.
    CHECK ((failure_error IS NULL) = (failure_retry_at IS NULL)),
    CHECK ((failure_error IS NULL) = (failure_attempt IS NULL))
);

-- New checkpoints take ids the old ones never used: traces still map hops to
-- the old ids.
INSERT INTO sqlite_sequence (name, seq)
SELECT 'checkpoint', COALESCE(MAX(id), 0) FROM checkpoint_old;
DROP TABLE checkpoint_old;

-- At most one step is taken from a checkpoint.
CREATE UNIQUE INDEX checkpoint_parent ON checkpoint (parent_id);
CREATE INDEX checkpoint_entry ON checkpoint (entry_id, depth);
CREATE INDEX checkpoint_request ON checkpoint (request_id, id);

CREATE TABLE checkpoint_part (
    checkpoint_id INTEGER NOT NULL REFERENCES checkpoint (id) ON DELETE CASCADE,
    idx           INTEGER NOT NULL,
    part          TEXT NOT NULL,

    PRIMARY KEY (checkpoint_id, idx)
);

CREATE TABLE checkpoint_action (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    checkpoint_id INTEGER NOT NULL REFERENCES checkpoint (id) ON DELETE CASCADE,
    action_id     TEXT NOT NULL,
    idx           INTEGER NOT NULL,
    action_type   TEXT NOT NULL CHECK (action_type IN ('executeAgent', 'callTool', 'respond')),
    target        TEXT NOT NULL,
    input         TEXT NOT NULL,
    created_at    TIMESTAMP NOT NULL,

    UNIQUE (checkpoint_id, action_id)
);

-- An action has at most one result.
CREATE TABLE checkpoint_action_result (
    checkpoint_id INTEGER NOT NULL,
    action_id     TEXT NOT NULL,
    results       TEXT NOT NULL,
    is_error      BOOLEAN NOT NULL,
    created_at    TIMESTAMP NOT NULL,

    PRIMARY KEY (checkpoint_id, action_id),
    FOREIGN KEY (checkpoint_id, action_id) REFERENCES checkpoint_action (checkpoint_id, action_id) ON DELETE CASCADE
);

-- An action waits for a reply at most once.
CREATE TABLE checkpoint_action_suspension (
    checkpoint_id INTEGER NOT NULL,
    action_id     TEXT NOT NULL,
    created_at    TIMESTAMP NOT NULL,

    PRIMARY KEY (checkpoint_id, action_id),
    FOREIGN KEY (checkpoint_id, action_id) REFERENCES checkpoint_action (checkpoint_id, action_id) ON DELETE CASCADE
);

-- Work scheduled on this mesh, deleted once it is done. attempts counts the
-- times a worker took it, across restarts.
CREATE TABLE work_item (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    conversation_id INTEGER NOT NULL REFERENCES conversation (id) ON DELETE CASCADE,
    request_id      INTEGER NOT NULL REFERENCES conversation_request (id) ON DELETE CASCADE,
    token           TEXT NOT NULL,
    not_before      TIMESTAMP NOT NULL,
    attempts        INTEGER NOT NULL DEFAULT 0,
    created_at      TIMESTAMP NOT NULL
);

CREATE INDEX work_item_due ON work_item (not_before, id);

-- +goose Down

DROP TABLE work_item;
DROP TABLE checkpoint_action_suspension;
DROP TABLE checkpoint_action_result;
DROP TABLE checkpoint_action;
DROP TABLE checkpoint_part;
DROP TABLE checkpoint;
