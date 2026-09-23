-- name: CreateMemoryStoreScope
INSERT INTO memory_store_scope (
    memory_store_id,
    description,
    kind,
    key,
    value,
    match,
    extraction_enabled,
    extraction_prompt,
    extraction_model_profile_id,
    consolidation_enabled,
    consolidation_prompt,
    consolidation_model_profile_id,
    created_at,
    updated_at
) VALUES (
    :memory_store_id,
    :description,
    :kind,
    :key,
    :value,
    :match,
    :extraction_enabled,
    :extraction_prompt,
    :extraction_model_profile_id,
    :consolidation_enabled,
    :consolidation_prompt,
    :consolidation_model_profile_id,
    NOW(),
    NOW()
) RETURNING *;

-- name: UpdateMemoryStoreScope
UPDATE memory_store_scope
SET
    updated_at = NOW()


    --when :description.IsSet
    , description = :description
    --endwhen

    --when :match.IsSet
    , match = :match
    --endwhen

    --when :extraction_enabled.IsSet
    , extraction_enabled = :extraction_enabled
    --endwhen

    --when :extraction_prompt.IsSet
    , extraction_prompt = :extraction_prompt
    --endwhen

    --when :extraction_model_profile_id.IsSet
    , extraction_model_profile_id = :extraction_model_profile_id
    --endwhen

    --when :consolidation_enabled.IsSet
    , consolidation_enabled = :consolidation_enabled
    --endwhen

    --when :consolidation_prompt.IsSet
    , consolidation_prompt = :consolidation_prompt
    --endwhen

    --when :consolidation_model_profile_id.IsSet
    , consolidation_model_profile_id = :consolidation_model_profile_id
    --endwhen
WHERE id = :id
RETURNING *;

-- name: DeleteMemoryStoreScope
DELETE FROM memory_store_scope WHERE id = :id;

-- name: DeleteMemoryStoreScopesByStore
DELETE FROM memory_store_scope WHERE memory_store_id = :memory_store_id;

-- name: GetMemoryStoreScope
SELECT * FROM memory_store_scope WHERE id = :id;

-- name: FindMemoryStoreScopes
SELECT * FROM memory_store_scope
WHERE memory_store_id = :memory_store_id
ORDER BY key ASC;
