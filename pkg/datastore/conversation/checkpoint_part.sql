-- name: insertCheckpointPart
INSERT INTO checkpoint_part(checkpoint_id, idx, part) VALUES (:checkpoint_id, :idx, :part);
