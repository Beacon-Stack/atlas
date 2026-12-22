-- name: GetOwnerRecordByPath :one
SELECT * FROM owner_records WHERE source_id = ? AND path = ?;

-- name: ListFilesInFolder :many
-- Every file the last scan found below one folder of a library. folder
-- is relative to the library and has no slash at its end.
SELECT id, path, rel_path, class, size_bytes, nlink, owner_state
FROM files
WHERE library_id = sqlc.arg(library_id) AND missing_since IS NULL
  AND substr(rel_path, 1, length(sqlc.arg(folder)) + 1) = sqlc.arg(folder) || '/'
ORDER BY rel_path;

-- name: CountOtherTitlesBelow :one
-- Files of other titles the app has below a folder. dir is absolute and
-- has no slash at its end.
SELECT COUNT(*) FROM owner_records
WHERE source_id = sqlc.arg(source_id) AND title_id <> sqlc.arg(title_id)
  AND substr(path, 1, length(sqlc.arg(dir)) + 1) = sqlc.arg(dir) || '/';
