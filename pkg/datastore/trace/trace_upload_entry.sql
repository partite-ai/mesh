-- name: QueueTrace
INSERT INTO trace_upload_entry (trace_id, kind, row_id)
VALUES (:trace_id, 'trace', :trace_id)
ON CONFLICT DO NOTHING;

-- name: QueueRequest
INSERT INTO trace_upload_entry (trace_id, kind, row_id)
SELECT trace_id, 'request', id FROM trace_request WHERE id = :request_id
ON CONFLICT DO NOTHING;

-- name: QueueRequestStatus
INSERT INTO trace_upload_entry (trace_id, kind, row_id)
SELECT trace_id, 'request_status', id FROM trace_request
WHERE conversation_request_id = :conversation_request_id
ON CONFLICT DO NOTHING;

-- name: QueueHop
INSERT INTO trace_upload_entry (trace_id, kind, row_id)
SELECT r.trace_id, 'hop', h.id
FROM trace_hop h
JOIN trace_request r ON r.id = h.trace_request_id
WHERE h.id = :hop_id
ON CONFLICT DO NOTHING;

-- name: QueueMessage
INSERT INTO trace_upload_entry (trace_id, kind, row_id)
SELECT r.trace_id, 'message', m.id
FROM trace_message m
JOIN trace_hop h ON h.id = m.hop_id
JOIN trace_request r ON r.id = h.trace_request_id
WHERE m.id = :message_id
ON CONFLICT DO NOTHING;

-- name: QueueModel
INSERT INTO trace_upload_entry (trace_id, kind, row_id)
SELECT r.trace_id, 'model', mt.id
FROM trace_model mt
JOIN trace_message m ON m.id = mt.trace_message_id
JOIN trace_hop h ON h.id = m.hop_id
JOIN trace_request r ON r.id = h.trace_request_id
WHERE mt.id = :model_id
ON CONFLICT DO NOTHING;

-- name: QueueUnqueuedTraces
INSERT INTO trace_upload_entry (trace_id, kind, row_id)
SELECT t.id, 'trace', t.id
FROM trace t
WHERE NOT EXISTS (SELECT 1 FROM trace_upload_entry e WHERE e.kind = 'trace' AND e.row_id = t.id)
--when :trace_id.HasValue
AND t.id = :trace_id
--endwhen
ORDER BY t.id;

-- name: QueueUnqueuedRequests
INSERT INTO trace_upload_entry (trace_id, kind, row_id)
SELECT r.trace_id, 'request', r.id
FROM trace_request r
WHERE NOT EXISTS (SELECT 1 FROM trace_upload_entry e WHERE e.kind = 'request' AND e.row_id = r.id)
--when :trace_id.HasValue
AND r.trace_id = :trace_id
--endwhen
ORDER BY r.id;

-- name: QueueUnqueuedHops
INSERT INTO trace_upload_entry (trace_id, kind, row_id)
SELECT r.trace_id, 'hop', h.id
FROM trace_hop h
JOIN trace_request r ON r.id = h.trace_request_id
WHERE NOT EXISTS (SELECT 1 FROM trace_upload_entry e WHERE e.kind = 'hop' AND e.row_id = h.id)
--when :trace_id.HasValue
AND r.trace_id = :trace_id
--endwhen
ORDER BY h.id;

-- name: QueueUnqueuedMessages
INSERT INTO trace_upload_entry (trace_id, kind, row_id)
SELECT r.trace_id, 'message', m.id
FROM trace_message m
JOIN trace_hop h ON h.id = m.hop_id
JOIN trace_request r ON r.id = h.trace_request_id
WHERE NOT EXISTS (SELECT 1 FROM trace_upload_entry e WHERE e.kind = 'message' AND e.row_id = m.id)
--when :trace_id.HasValue
AND r.trace_id = :trace_id
--endwhen
ORDER BY m.id;

-- name: QueueUnqueuedModels
INSERT INTO trace_upload_entry (trace_id, kind, row_id)
SELECT r.trace_id, 'model', mt.id
FROM trace_model mt
JOIN trace_message m ON m.id = mt.trace_message_id
JOIN trace_hop h ON h.id = m.hop_id
JOIN trace_request r ON r.id = h.trace_request_id
WHERE NOT EXISTS (SELECT 1 FROM trace_upload_entry e WHERE e.kind = 'model' AND e.row_id = mt.id)
--when :trace_id.HasValue
AND r.trace_id = :trace_id
--endwhen
ORDER BY mt.id;

-- name: QueueUnqueuedRequestStatuses
-- A request is active until it ends, and has no status when it was traced
-- before statuses were kept. Neither has a status to send.
INSERT INTO trace_upload_entry (trace_id, kind, row_id)
SELECT r.trace_id, 'request_status', r.id
FROM trace_request r
WHERE r.status IS NOT NULL AND r.status <> 'active'
AND NOT EXISTS (SELECT 1 FROM trace_upload_entry e WHERE e.kind = 'request_status' AND e.row_id = r.id)
--when :trace_id.HasValue
AND r.trace_id = :trace_id
--endwhen
ORDER BY r.id;

-- name: FindTracesToUpload
SELECT trace_id
FROM trace_upload_entry
WHERE sent_at IS NULL
GROUP BY trace_id
ORDER BY MIN(seq);

-- name: FindUnsentEntries
SELECT *
FROM trace_upload_entry
WHERE trace_id = :trace_id AND sent_at IS NULL
ORDER BY seq
LIMIT :limit;

-- name: FindEntry
SELECT * FROM trace_upload_entry WHERE kind = :kind AND row_id = :row_id;

-- name: SetUploadKey
UPDATE trace_upload_entry
SET upload_key = :upload_key
WHERE trace_id = :trace_id AND sent_at IS NULL AND upload_key IS NULL AND seq <= :last_seq;

-- name: SetCloudID
UPDATE trace_upload_entry SET cloud_id = :cloud_id WHERE seq = :seq;

-- name: MarkUploadSent
UPDATE trace_upload_entry
SET sent_at = :sent_at, upload_key = NULL
WHERE trace_id = :trace_id AND sent_at IS NULL AND upload_key = :upload_key;

-- name: ClearUploadKey
UPDATE trace_upload_entry
SET upload_key = NULL
WHERE trace_id = :trace_id AND sent_at IS NULL AND upload_key = :upload_key;

-- name: MarkEntryLeftOut
UPDATE trace_upload_entry SET sent_at = :sent_at, upload_key = NULL WHERE seq = :seq;
