-- name: UpsertRemovalRequest :exec
INSERT INTO removal_requests (file_id, source_id, remote_id, status, detail, requested_at, checked_at)
VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (file_id) DO UPDATE SET
    source_id = excluded.source_id, remote_id = excluded.remote_id, status = excluded.status,
    detail = excluded.detail, requested_at = excluded.requested_at, checked_at = excluded.checked_at;

-- name: ListRemovalRequests :many
SELECT * FROM removal_requests ORDER BY requested_at DESC, file_id;

-- name: SetRemovalRequestStatus :exec
UPDATE removal_requests SET status = ?, detail = ?, checked_at = ? WHERE file_id = ?;

-- name: DeleteRemovalRequest :exec
DELETE FROM removal_requests WHERE file_id = ?;

-- name: GetSource :one
SELECT * FROM sources WHERE id = ?;
