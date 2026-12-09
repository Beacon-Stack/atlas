-- name: ListFileStatsByLibrary :many
SELECT id, path, size_bytes, mtime_ns, inode, nlink, missing_since FROM files WHERE library_id = ?;

-- name: InsertFile :exec
INSERT INTO files (id, library_id, path, rel_path, dir, name, ext, class, size_bytes, mtime_ns, dev, inode, nlink, first_seen_at, last_seen_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: UpdateFileSeen :exec
UPDATE files SET
    class = ?, size_bytes = ?, mtime_ns = ?, dev = ?, inode = ?, nlink = ?,
    last_seen_at = ?, missing_since = NULL
WHERE id = ?;

-- name: MarkFileMissing :exec
UPDATE files SET missing_since = ? WHERE id = ? AND missing_since IS NULL;

-- name: DeleteFile :exec
DELETE FROM files WHERE id = ?;

-- name: GetFile :one
SELECT * FROM files WHERE id = ?;

-- name: SetLibraryScanResult :exec
UPDATE libraries SET
    file_count  = (SELECT COUNT(*) FROM files f WHERE f.library_id = libraries.id AND f.missing_since IS NULL),
    video_count = (SELECT COUNT(*) FROM files f WHERE f.library_id = libraries.id AND f.missing_since IS NULL AND f.class = 'video'),
    total_bytes = (SELECT COALESCE(SUM(f.size_bytes), 0) FROM files f WHERE f.library_id = libraries.id AND f.missing_since IS NULL),
    last_scan_at    = sqlc.arg(at),
    last_scan_error = sqlc.arg(error)
WHERE libraries.id = sqlc.arg(id);

-- name: SetLibraryScanError :exec
UPDATE libraries SET last_scan_error = ? WHERE id = ?;
