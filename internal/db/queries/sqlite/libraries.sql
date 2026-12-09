-- name: ListLibraries :many
SELECT * FROM libraries ORDER BY name;

-- name: ListLibrariesBySource :many
SELECT * FROM libraries WHERE source_id = ? ORDER BY name;

-- name: UpsertLibrary :one
INSERT INTO libraries (id, source_id, owner_library_id, name, root_path, naming_format, folder_format, state, state_detail, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (source_id, owner_library_id) DO UPDATE SET
    name          = excluded.name,
    root_path     = excluded.root_path,
    naming_format = excluded.naming_format,
    folder_format = excluded.folder_format,
    state         = excluded.state,
    state_detail  = excluded.state_detail,
    owner_missing_since = NULL,
    keep_without_owner  = 0,
    updated_at    = excluded.updated_at
RETURNING *;

-- name: DeleteLibrary :exec
DELETE FROM libraries WHERE id = ?;

-- name: GetLibrary :one
SELECT * FROM libraries WHERE id = ?;

-- name: MarkLibraryOwnerMissing :exec
UPDATE libraries SET
    owner_missing_since = COALESCE(owner_missing_since, sqlc.arg(since)),
    state        = sqlc.arg(state),
    state_detail = sqlc.arg(state_detail),
    updated_at   = sqlc.arg(since)
WHERE id = sqlc.arg(id);

-- name: SetLibraryKeepWithoutOwner :exec
UPDATE libraries SET keep_without_owner = ?, updated_at = ? WHERE id = ?;
