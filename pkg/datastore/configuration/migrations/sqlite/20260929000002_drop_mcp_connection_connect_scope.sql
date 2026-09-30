-- +goose Up

-- mcp-connection:connect is gone. Relays now authenticate with a tunnel key that
-- names one subscription, so the scope grants nothing and is stripped rather than
-- left behind as a meaningless entry.
UPDATE api_key
SET scopes = (
    SELECT COALESCE(json_group_array(value), json('[]'))
    FROM json_each(api_key.scopes)
    WHERE value <> 'mcp-connection:connect'
)
WHERE EXISTS (
    SELECT 1 FROM json_each(api_key.scopes) WHERE value = 'mcp-connection:connect'
);

-- +goose Down

-- The scope no longer exists, so there is nothing to restore.
SELECT 1;
