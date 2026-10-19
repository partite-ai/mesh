-- name: CreatePolicy
INSERT INTO policy (
    name,
    document,
    created_at,
    updated_at
) VALUES (
    :name,
    :document,
    NOW(),
    NOW()
) RETURNING *;

-- name: UpdatePolicy
UPDATE policy SET
    name = :name,
    document = :document,
    updated_at = NOW()
WHERE
    id = :id
RETURNING *;

-- name: GetPolicy
SELECT * FROM policy WHERE id = :id;

-- name: DeletePolicy
DELETE FROM policy WHERE id = :id;

-- name: FindAllPoliciesCount
SELECT COUNT(*) FROM policy
WHERE --<when :query.IsSet
  id IN (
    SELECT rowid FROM policy_search(partite_search_query(:query))
  )
--endwhen
;

-- name: FindAllPolicies
SELECT
    *,
    :order_by! AS __cursor,
    lead(id) OVER (ORDER BY :order_by! :order!) IS NULL AS __last
FROM
    policy
WHERE --<when :cursor.IsSet
    :order_by! :order!compare :cursor
AND --+when :query.IsSet
  id IN (
    SELECT rowid FROM policy_search(partite_search_query(:query))
  )
--endwhen
ORDER BY
    :order_by! :order!
LIMIT --<when :limit.IsSet
    :limit
--endwhen
;

-- name: FindMeshPolicies
SELECT policy.* FROM policy
JOIN mesh_policy ON mesh_policy.policy_id = policy.id
WHERE mesh_policy.mesh_id = :mesh_id
ORDER BY policy.name ASC;

-- name: FindAccessPointPolicies
SELECT policy.* FROM policy
JOIN access_point_policy ON access_point_policy.policy_id = policy.id
WHERE access_point_policy.access_point_id = :access_point_id
ORDER BY policy.name ASC;

-- name: FindPolicyMeshIDs
SELECT mesh_id FROM mesh_policy WHERE policy_id = :policy_id ORDER BY mesh_id ASC;

-- name: FindPolicyAccessPointIDs
SELECT access_point_id FROM access_point_policy WHERE policy_id = :policy_id ORDER BY access_point_id ASC;

-- name: DetachMeshPolicies
DELETE FROM mesh_policy WHERE mesh_id = :mesh_id;

-- name: AttachMeshPolicy
INSERT INTO mesh_policy (mesh_id, policy_id) VALUES (:mesh_id, :policy_id);

-- name: DetachAccessPointPolicies
DELETE FROM access_point_policy WHERE access_point_id = :access_point_id;

-- name: AttachAccessPointPolicy
INSERT INTO access_point_policy (access_point_id, policy_id) VALUES (:access_point_id, :policy_id);
