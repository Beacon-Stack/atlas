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

-- name: ListOtherNamesOfFile :many
-- Other names (hard links) of one file inside the libraries of the same
-- app: same inode and size, both with more than one name on disk.
SELECT o.path
FROM files f
JOIN libraries fl ON fl.id = f.library_id
JOIN files o ON o.inode = f.inode AND o.size_bytes = f.size_bytes AND o.id <> f.id
JOIN libraries ol ON ol.id = o.library_id AND ol.source_id = fl.source_id
WHERE f.id = ? AND f.inode <> 0 AND f.nlink > 1 AND o.nlink > 1 AND o.missing_since IS NULL
ORDER BY o.path;
