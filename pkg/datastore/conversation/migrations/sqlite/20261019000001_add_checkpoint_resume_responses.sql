-- +goose Up

-- A call that is resumed can suspend again, as an approved call then waits for
-- an MCP server's reply, so a suspension is numbered: seq is how many
-- suspensions the action had before it. The call resumes from its latest
-- suspension. wait_name says what the call waits for, and state is what the
-- tool that suspended needs to resume. A suspension from before these existed
-- is a task's or an MCP server's reply.
CREATE TABLE checkpoint_action_suspension_numbered (
    checkpoint_id INTEGER NOT NULL,
    action_id     TEXT NOT NULL,
    seq           INTEGER NOT NULL,
    wait_name     TEXT NOT NULL,
    state         TEXT,
    created_at    TIMESTAMP NOT NULL,

    PRIMARY KEY (checkpoint_id, action_id, seq),
    FOREIGN KEY (checkpoint_id, action_id) REFERENCES checkpoint_action (checkpoint_id, action_id) ON DELETE CASCADE
);
INSERT INTO checkpoint_action_suspension_numbered (checkpoint_id, action_id, seq, wait_name, state, created_at)
    SELECT s.checkpoint_id, s.action_id, 0,
        CASE WHEN json_extract(a.target, '$.url') LIKE 'task:%' THEN 'task.response' ELSE 'mcp.reply' END,
        NULL, s.created_at
    FROM checkpoint_action_suspension s
    JOIN checkpoint_action a ON a.checkpoint_id = s.checkpoint_id AND a.action_id = s.action_id;
DROP TABLE checkpoint_action_suspension;
ALTER TABLE checkpoint_action_suspension_numbered RENAME TO checkpoint_action_suspension;

-- The response a suspension is resumed with, such as a user's reply to a task.
-- An error response holds what the model is told. A suspension has at most
-- one.
CREATE TABLE checkpoint_action_resume_response (
    checkpoint_id INTEGER NOT NULL,
    action_id     TEXT NOT NULL,
    seq           INTEGER NOT NULL,
    response      TEXT NOT NULL,
    is_error      BOOLEAN NOT NULL,
    created_at    TIMESTAMP NOT NULL,

    PRIMARY KEY (checkpoint_id, action_id, seq),
    FOREIGN KEY (checkpoint_id, action_id, seq) REFERENCES checkpoint_action_suspension (checkpoint_id, action_id, seq) ON DELETE CASCADE
);

-- +goose Down

DROP TABLE checkpoint_action_resume_response;
CREATE TABLE checkpoint_action_suspension_single (
    checkpoint_id INTEGER NOT NULL,
    action_id     TEXT NOT NULL,
    created_at    TIMESTAMP NOT NULL,

    PRIMARY KEY (checkpoint_id, action_id),
    FOREIGN KEY (checkpoint_id, action_id) REFERENCES checkpoint_action (checkpoint_id, action_id) ON DELETE CASCADE
);
INSERT INTO checkpoint_action_suspension_single (checkpoint_id, action_id, created_at)
    SELECT checkpoint_id, action_id, created_at FROM checkpoint_action_suspension WHERE seq = 0;
DROP TABLE checkpoint_action_suspension;
ALTER TABLE checkpoint_action_suspension_single RENAME TO checkpoint_action_suspension;
