-- name: InsertWorkItem
INSERT INTO
    work_item(conversation_id, request_id, token, not_before, created_at)
VALUES
    (:conversation_id, :request_id, :token, :not_before, NOW());

-- name: ListWorkItems
SELECT * FROM work_item ORDER BY not_before, id LIMIT :limit;

-- name: TakeWorkItem
UPDATE work_item SET attempts = attempts + 1 WHERE id = :id RETURNING *;

-- name: DelayWorkItem
UPDATE work_item SET not_before = :not_before WHERE id = :id;

-- name: DeleteWorkItem
DELETE FROM work_item WHERE id = :id;
