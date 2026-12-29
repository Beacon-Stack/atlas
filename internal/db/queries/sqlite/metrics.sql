-- name: CountFilesForMetrics :many
-- Every file on record, counted by what /metrics splits them by. Each
-- name of a hard-linked file counts, with its size.
SELECT library_id, class, owner_state, probe_state,
       CAST(missing_since IS NOT NULL AS INTEGER) AS missing,
       COUNT(*) AS files, CAST(SUM(size_bytes) AS INTEGER) AS bytes
FROM files
GROUP BY library_id, class, owner_state, probe_state, missing_since IS NOT NULL;

-- name: CountUnreadableFoldersByLibrary :many
SELECT library_id, COUNT(*) AS folders FROM unreadable_folders GROUP BY library_id;

-- name: CountRemovalRequests :many
SELECT r.source_id, r.status, COUNT(*) AS files, CAST(SUM(f.size_bytes) AS INTEGER) AS bytes
FROM removal_requests r
JOIN files f ON f.id = r.file_id
GROUP BY r.source_id, r.status;

-- name: CountNameProposalsBySource :many
-- Files their app would rename, of those the last scan found.
SELECT p.source_id, COUNT(*) AS files
FROM name_proposals p
JOIN files f ON f.path = p.path AND f.missing_since IS NULL
GROUP BY p.source_id;
