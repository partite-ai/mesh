-- +goose Up

-- A rule or modification has one when expression, which reads everything its
-- action has; match is gone.
ALTER TABLE boundary_rule DROP COLUMN match_expression;
ALTER TABLE boundary_modification DROP COLUMN match_expression;

-- +goose Down
ALTER TABLE boundary_modification ADD COLUMN match_expression TEXT;
ALTER TABLE boundary_rule ADD COLUMN match_expression TEXT;
