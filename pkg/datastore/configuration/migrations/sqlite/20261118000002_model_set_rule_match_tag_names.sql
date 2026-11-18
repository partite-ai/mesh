-- +goose Up
-- A model set rule's match tags name each tag once. An agent has one value
-- for a tag, so a rule asking for two would match no agent.
-- +goose StatementBegin
CREATE TRIGGER model_set_rule_match_tag_names_insert
BEFORE INSERT ON model_set_rule
WHEN json_type(NEW.match_tags) = 'array'
BEGIN
    SELECT RAISE(ABORT, 'chk_model_set_rule_match_tag_names')
    WHERE (SELECT count(*) FROM json_each(NEW.match_tags))
        <> (SELECT count(DISTINCT json_extract(value, '$.name')) FROM json_each(NEW.match_tags));
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER model_set_rule_match_tag_names_update
BEFORE UPDATE OF match_tags ON model_set_rule
WHEN json_type(NEW.match_tags) = 'array'
BEGIN
    SELECT RAISE(ABORT, 'chk_model_set_rule_match_tag_names')
    WHERE (SELECT count(*) FROM json_each(NEW.match_tags))
        <> (SELECT count(DISTINCT json_extract(value, '$.name')) FROM json_each(NEW.match_tags));
END;
-- +goose StatementEnd

-- +goose Down
DROP TRIGGER IF EXISTS model_set_rule_match_tag_names_update;
DROP TRIGGER IF EXISTS model_set_rule_match_tag_names_insert;
