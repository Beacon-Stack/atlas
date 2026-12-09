-- name: DeleteOwnerRecordsBySource :exec
DELETE FROM owner_records WHERE source_id = ?;

-- name: InsertOwnerRecord :exec
INSERT INTO owner_records (source_id, owner_file_id, path, size_bytes, title_id, title, year, season, episode, episode_title, quality)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (source_id, owner_file_id) DO NOTHING;

-- name: SetSourceRecordsResult :exec
UPDATE sources SET records_synced_at = ?, records_error = '', record_count = ?, records_held = 0 WHERE id = ?;

-- name: SetSourceRecordsHeld :exec
-- A list was held back; the next one that says the same is accepted.
UPDATE sources SET records_held = 1, records_error = ? WHERE id = ?;

-- name: SetSourceRecordsError :exec
UPDATE sources SET records_error = ? WHERE id = ?;

-- name: CountOwnerStatesByLibrary :many
SELECT library_id, owner_state, COUNT(*) AS files FROM files
WHERE missing_since IS NULL AND owner_state <> '' GROUP BY library_id, owner_state;

-- name: CountRecordsWithoutFile :many
-- Records whose file Atlas has not found, per source.
SELECT r.source_id, COUNT(*) AS records FROM owner_records r
WHERE NOT EXISTS (SELECT 1 FROM files f WHERE f.path = r.path AND f.missing_since IS NULL)
GROUP BY r.source_id;
