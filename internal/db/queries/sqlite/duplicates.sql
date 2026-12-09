-- name: ListFilesToFingerprint :many
SELECT id, path, size_bytes FROM files
WHERE library_id = ? AND class = 'video' AND missing_since IS NULL AND sample_hash = ''
ORDER BY path;

-- name: SetFileSampleHash :exec
UPDATE files SET sample_hash = ? WHERE id = ?;

-- name: ListFilesForKeys :many
SELECT id, rel_path, owner_state, owner_title, owner_year, season, episode,
       title_key, parsed_title, parsed_year, edition, part
FROM files WHERE class = 'video';

-- name: SetFileTitleKey :exec
UPDATE files SET title_key = ?, parsed_title = ?, parsed_year = ?, edition = ?, part = ? WHERE id = ?;

-- name: ListDuplicateIgnores :many
SELECT kind, key FROM duplicate_ignores;

-- name: InsertDuplicateIgnore :exec
INSERT INTO duplicate_ignores (kind, key, created_at) VALUES (?, ?, ?)
ON CONFLICT (kind, key) DO NOTHING;

-- name: DeleteDuplicateIgnore :exec
DELETE FROM duplicate_ignores WHERE kind = ? AND key = ?;
