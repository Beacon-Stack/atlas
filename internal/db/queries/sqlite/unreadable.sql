-- name: UpsertUnreadableFolder :exec
-- since keeps the time the folder was first found unreadable.
INSERT INTO unreadable_folders (library_id, path, detail, since) VALUES (?, ?, ?, ?)
ON CONFLICT (library_id, path) DO UPDATE SET detail = excluded.detail;

-- name: DeleteUnreadableFolder :exec
DELETE FROM unreadable_folders WHERE library_id = ? AND path = ?;

-- name: ListUnreadableFoldersByLibrary :many
SELECT * FROM unreadable_folders WHERE library_id = ? ORDER BY path;

-- name: ListUnreadableFolders :many
SELECT * FROM unreadable_folders ORDER BY path;
