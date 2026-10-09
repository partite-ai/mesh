-- +goose Up
-- +goose StatementBegin
-- A task definition's UI forms: UIs a client can show to complete the task,
-- such as an A2UI surface. A definition has at most one form of each type.
CREATE TABLE IF NOT EXISTS task_definition_ui_form (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    task_definition_id  INTEGER NOT NULL,
    type                TEXT NOT NULL,
    definition          TEXT NOT NULL,
    created_at          TIMESTAMP NOT NULL,
    updated_at          TIMESTAMP NOT NULL,
    UNIQUE (task_definition_id, type),
    FOREIGN KEY (task_definition_id) REFERENCES task_definition (id) ON DELETE CASCADE
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS task_definition_ui_form;
-- +goose StatementEnd
