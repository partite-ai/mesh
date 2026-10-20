-- +goose Up

-- context.inject is split into skill.provide, tool.provide,
-- memory_search.provide and conversation_history.provide. A context.inject
-- rule's when may read any of the four, so it can't be carried over: it is
-- dropped.
DELETE FROM boundary_modification_set_tag WHERE modification_id IN (SELECT id FROM boundary_modification WHERE action = 'context.inject');
DELETE FROM boundary_modification_set_argument WHERE modification_id IN (SELECT id FROM boundary_modification WHERE action = 'context.inject');
DELETE FROM boundary_modification WHERE action = 'context.inject';
DELETE FROM boundary_rule WHERE action = 'context.inject';

-- +goose Down
