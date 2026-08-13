-- name: CreateModelSetRule
INSERT INTO model_set_rule (
    model_set_id,
    model_profile_id,
    "order",
    complexity,
    match_tags
) VALUES (
    :model_set_id,
    :model_profile_id,
    :order,
    :complexity,
    :match_tags
) RETURNING *;

-- name: UpdateModelSetRule
UPDATE model_set_rule SET
    --when :order.IsSet
    "order" = :order,
    , --+when :model_profile_id.IsSet
    model_profile_id = :model_profile_id
    , --+when :complexity.IsSet
    complexity = :complexity
    , --+when :match_tags.IsSet
    match_tags = :match_tags
    ---endwhen
WHERE id = :id
RETURNING *;

-- name: DeleteModelSetRule
DELETE FROM model_set_rule
WHERE id = :id;

-- name: DeleteModelSetRulesByModelSet
DELETE FROM model_set_rule
WHERE model_set_id = :model_set_id;

-- name: GetEditableModelSetRulesByModelSet
SELECT
    msr.*,
    m.provider_type AS model_provider_type,
    m.id AS model_provider_id,
    m.name AS model_provider_name,
    m.provider_config AS model_provider_config,
    mp.name AS model_profile_name,
    mp.profile_config AS model_profile_config
FROM
    model_set_rule msr
INNER JOIN model_profile mp ON msr.model_profile_id = mp.id
INNER JOIN model_provider m ON mp.provider_id = m.id
WHERE
    msr.model_set_id = :model_set_id
ORDER BY
    "order" ASC;

-- name: GetAllModelSetRulesByModelSet
SELECT
    msr.id,
    msr."order",
    msr.model_set_id,
    msr.model_profile_id,
    msr.complexity,
    msr.match_tags,
    m.provider_type AS model_provider_type,
    m.name AS model_provider_name,
    m.id AS model_provider_id,
    m.provider_config AS model_provider_config,
    mp.name AS model_profile_name,
    mp.profile_config AS model_profile_config
FROM
    model_set_rule msr
INNER JOIN model_profile mp ON msr.model_profile_id = mp.id
INNER JOIN model_provider m ON mp.provider_id = m.id
WHERE
    msr.model_set_id = :model_set_id
UNION ALL
SELECT
    -1 AS id,
    1000000000 AS "order",
    :model_set_id AS model_set_id,
    ms.default_model_profile_id AS model_profile_id,
    NULL AS complexity,
    NULL AS match_tags,
    m.provider_type AS model_provider_type,
    m.name AS model_provider_name,
    m.id AS model_provider_id,
    m.provider_config AS model_provider_config,
    mp.name AS model_profile_name,
    mp.profile_config AS model_profile_config
FROM
    model_set ms
INNER JOIN model_profile mp ON ms.default_model_profile_id = mp.id
INNER JOIN model_provider m ON mp.provider_id = m.id
WHERE
    ms.id = :model_set_id
ORDER BY
    "order" ASC;
