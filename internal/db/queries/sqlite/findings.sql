-- name: ListVideosForFindings :many
-- Video files that are a finding by what their own row says: the last
-- scan did not find them, they are empty, or they could not be read.
-- In one library or (with an empty id) in all.
SELECT id, library_id, path, rel_path, class, size_bytes, missing_since, probe_state, probe_error
FROM files
WHERE class IN ('video', 'sample', 'extra')
  AND (missing_since IS NOT NULL OR size_bytes = 0 OR probe_state = 'failed')
  AND (sqlc.arg(library_id) = '' OR library_id = sqlc.arg(library_id))
ORDER BY path;

-- name: ListRecordsWithoutFile :many
-- What an app tracks at a path where the last scan found no file.
SELECT r.source_id, r.path, r.title, r.year, r.season, r.episode
FROM owner_records r
WHERE NOT EXISTS (SELECT 1 FROM files f WHERE f.path = r.path AND f.missing_since IS NULL)
ORDER BY r.path;

-- name: ListFilesForLeftovers :many
-- Files that can be clutter (never a plain video or a subtitle), and
-- the tracked videos, whose folders say where a clean-up can be asked.
SELECT id, library_id, rel_path, class, size_bytes, nlink, owner_state
FROM files
WHERE missing_since IS NULL
  AND (class IN ('sample', 'image', 'metadata', 'other') OR (class = 'video' AND owner_state = 'tracked'))
  AND (sqlc.arg(library_id) = '' OR library_id = sqlc.arg(library_id))
ORDER BY rel_path;
