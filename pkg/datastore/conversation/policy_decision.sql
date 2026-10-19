-- name: CreatePolicyDecision
INSERT INTO policy_decision (decision_id, action, outcome, trace, decided_at)
VALUES (:decision_id, :action, :outcome, :trace, :decided_at);

-- name: GetPolicyDecision
SELECT * FROM policy_decision WHERE decision_id = :decision_id;
