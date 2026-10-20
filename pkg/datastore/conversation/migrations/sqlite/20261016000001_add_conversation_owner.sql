-- +goose Up
ALTER TABLE conversation ADD COLUMN owner_access_point_id TEXT;
ALTER TABLE conversation ADD COLUMN owner_issuer TEXT;
ALTER TABLE conversation ADD COLUMN owner_subject TEXT;

-- +goose Down
ALTER TABLE conversation DROP COLUMN owner_subject;
ALTER TABLE conversation DROP COLUMN owner_issuer;
ALTER TABLE conversation DROP COLUMN owner_access_point_id;
