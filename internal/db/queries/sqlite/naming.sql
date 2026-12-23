-- name: ListOwnerTitleIDs :many
-- The movies or series a source has files of, from its last file list.
SELECT DISTINCT title_id FROM owner_records WHERE source_id = ? AND title_id <> '' ORDER BY title_id;

-- name: DeleteNameProposalsBySource :exec
DELETE FROM name_proposals WHERE source_id = ?;

-- name: InsertNameProposal :exec
INSERT INTO name_proposals (source_id, owner_file_id, title_id, path, new_path, extra_files, scoped)
VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (source_id, owner_file_id) DO NOTHING;

-- name: SetSourceNamesResult :exec
UPDATE sources SET names_checked_at = ?, names_error = '' WHERE id = ?;

-- name: SetSourceNamesError :exec
UPDATE sources SET names_error = ? WHERE id = ?;

-- name: ListNameProposals :many
-- Only files the last scan found: a proposal for a file Atlas does not
-- have is not shown.
SELECT p.source_id, p.title_id, p.path, p.new_path, p.extra_files, p.scoped,
       f.id AS file_id, f.library_id, f.owner_title, f.owner_year, f.season, f.episode
FROM name_proposals p
JOIN files f ON f.path = p.path AND f.missing_since IS NULL
ORDER BY p.path;

-- name: ListTakenNewPaths :many
-- Proposed names that some file already has.
SELECT DISTINCT p.new_path FROM name_proposals p
JOIN files t ON t.path = p.new_path AND t.missing_since IS NULL;

-- name: ListNameHolders :many
-- Listed files whose new name is held by another file of the same
-- title: the app has that title twice, and the listed file is a second
-- copy, not a file waiting for a rename.
SELECT p.path, t.id AS holder_id, t.path AS holder_path
FROM name_proposals p
JOIN files t ON t.path = p.new_path AND t.missing_since IS NULL AND t.path <> p.path
JOIN owner_records o ON o.source_id = p.source_id AND o.path = t.path AND o.title_id = p.title_id
WHERE p.title_id <> '';

-- name: CountUntrackedVideos :one
SELECT COUNT(*) FROM files WHERE missing_since IS NULL AND owner_state = 'untracked';

-- name: GetNameProposalByPath :one
SELECT * FROM name_proposals WHERE path = ? LIMIT 1;

-- name: ListNameProposalsByTitle :many
SELECT * FROM name_proposals WHERE source_id = ? AND title_id = ? ORDER BY owner_file_id;

-- name: DeleteNameProposalsByTitle :exec
DELETE FROM name_proposals WHERE source_id = ? AND title_id = ?;

-- name: ListSubtitleFiles :many
-- Subtitle files, to say which sit beside a video.
SELECT dir, name FROM files WHERE class = 'subtitle' AND missing_since IS NULL;

-- name: MoveFileRow :execrows
-- A file its app renamed keeps its row, and with it its id and what was
-- read from it. Nothing happens when the new path already has a row
-- (paths are unique).
UPDATE OR IGNORE files SET path = sqlc.arg(new_path), rel_path = sqlc.arg(rel_path), dir = sqlc.arg(dir), name = sqlc.arg(name)
WHERE path = sqlc.arg(old_path);

-- name: MoveOwnerRecord :exec
UPDATE owner_records SET path = sqlc.arg(new_path) WHERE source_id = sqlc.arg(source_id) AND path = sqlc.arg(old_path);
