-- name: CreateWorkspace
-- RETURNING includes scope (not just id + timestamps) so the resolver
-- gets a fully-populated Workspace — workspaceResolver.Scope reads
-- the field directly and would error on the zero default otherwise.
INSERT INTO workspace (
    name,
    scope,
    created_at,
    updated_at
) VALUES (
    :name,
    :scope,
    NOW(),
    NOW()
) RETURNING id, name, scope, created_at, updated_at;

-- name: GetWorkspace
SELECT id, name, scope, created_at, updated_at
FROM workspace
WHERE id = :id;

-- name: GetWorkspaceByName
SELECT id, name, scope, created_at, updated_at
FROM workspace
WHERE name = :name;

-- name: FindWorkspacesByIDs
SELECT id, name, scope, created_at, updated_at
FROM workspace
WHERE id IN (:ids);

-- name: FindAllWorkspaces
SELECT
    id,
    name,
    scope,
    created_at,
    updated_at,
    :order_by! AS __cursor,
    lead(id) OVER (ORDER BY :order_by! :order!)  IS NULL AS __last
FROM
    workspace
WHERE --<when :cursor.IsSet
    :order_by! :order!compare :cursor
AND --+when :query.IsSet
  id IN (
    SELECT rowid FROM workspace_search(partite_search_query(:query))
  )
--endwhen
ORDER BY
    :order_by! :order!
LIMIT --<when :limit.IsSet
    :limit
--endwhen
;

-- name: FindAllWorkspacesCount
SELECT COUNT(*) FROM workspace
WHERE --<when :query.IsSet
  id IN (
    SELECT rowid FROM workspace_search(partite_search_query(:query))
  )
--endwhen
;

-- name: UpdateWorkspace
UPDATE workspace
SET updated_at = NOW()

    --when :name.IsSet
    , name = :name
    --endwhen
WHERE id = :id
RETURNING *;

-- name: DeleteWorkspace
DELETE FROM workspace WHERE id = :id;
