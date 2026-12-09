-- name: ListSources :many
SELECT * FROM sources ORDER BY name;

-- name: UpsertSource :one
INSERT INTO sources (id, pulse_service_id, name, kind, api_url, status, last_synced_at, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (pulse_service_id) DO UPDATE SET
    name           = excluded.name,
    kind           = excluded.kind,
    api_url        = excluded.api_url,
    status         = excluded.status,
    last_synced_at = COALESCE(excluded.last_synced_at, sources.last_synced_at),
    updated_at     = excluded.updated_at
RETURNING *;

-- name: DeleteSource :exec
DELETE FROM sources WHERE id = ?;

-- name: SetSourceStatus :exec
UPDATE sources SET status = ?, updated_at = ? WHERE id = ?;
