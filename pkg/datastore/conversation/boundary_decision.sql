-- name: CreateBoundaryDecision
INSERT INTO boundary_decision (decision_id, action, outcome, trace, decided_at)
VALUES (:decision_id, :action, :outcome, :trace, :decided_at);

-- name: GetBoundaryDecision
SELECT * FROM boundary_decision WHERE decision_id = :decision_id;
