-- name: ListOwnerTitleIDs :many
-- The movies or series a source has files of, from its last file list.
SELECT DISTINCT title_id FROM owner_records WHERE source_id = ? AND title_id <> '' ORDER BY title_id;

-- name: DeleteNameProposalsBySource :exec
DELETE FROM name_proposals WHERE source_id = ?;

-- name: InsertNameProposal :exec
INSERT INTO name_proposals (source_id, owner_file_id, path, new_path, extra_files)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT (source_id, owner_file_id) DO NOTHING;

-- name: SetSourceNamesResult :exec
UPDATE sources SET names_checked_at = ?, names_error = '' WHERE id = ?;

-- name: SetSourceNamesError :exec
UPDATE sources SET names_error = ? WHERE id = ?;

-- name: ListNameProposals :many
-- Only files the last scan found: a proposal for a file Atlas does not
-- have is not shown.
SELECT p.source_id, p.path, p.new_path, p.extra_files,
       f.id AS file_id, f.library_id, f.owner_title, f.owner_year, f.season, f.episode
FROM name_proposals p
JOIN files f ON f.path = p.path AND f.missing_since IS NULL
ORDER BY p.path;

-- name: ListTakenNewPaths :many
-- Proposed names that some file already has.
SELECT DISTINCT p.new_path FROM name_proposals p
JOIN files t ON t.path = p.new_path AND t.missing_since IS NULL;

-- name: CountUntrackedVideos :one
SELECT COUNT(*) FROM files WHERE missing_since IS NULL AND owner_state = 'untracked';
