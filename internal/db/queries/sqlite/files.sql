-- name: ListFileStatsByLibrary :many
SELECT id, path, class, size_bytes, mtime_ns, inode, nlink, missing_since FROM files WHERE library_id = ?;

-- name: SetFileClass :exec
-- The rules that sort files by name changed; the file itself did not.
UPDATE files SET class = ? WHERE id = ?;

-- name: InsertFile :exec
INSERT INTO files (id, library_id, path, rel_path, dir, name, ext, class, size_bytes, mtime_ns, dev, inode, nlink, first_seen_at, last_seen_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: UpdateFileSeen :exec
UPDATE files SET
    class = ?, size_bytes = ?, mtime_ns = ?, dev = ?, inode = ?, nlink = ?,
    last_seen_at = ?, missing_since = NULL,
    -- The file changed or came back: what was read from it may be stale.
    probe_state = '', sample_hash = ''
WHERE id = ?;

-- name: MarkFileMissing :exec
UPDATE files SET missing_since = ? WHERE id = ? AND missing_since IS NULL;

-- name: DeleteFile :exec
DELETE FROM files WHERE id = ?;

-- name: GetFile :one
SELECT * FROM files WHERE id = ?;

-- name: SetLibraryScanResult :exec
UPDATE libraries SET
    file_count  = (SELECT COUNT(*) FROM files f WHERE f.library_id = libraries.id AND f.missing_since IS NULL),
    video_count = (SELECT COUNT(*) FROM files f WHERE f.library_id = libraries.id AND f.missing_since IS NULL AND f.class = 'video'),
    total_bytes = (SELECT COALESCE(SUM(f.size_bytes), 0) FROM files f WHERE f.library_id = libraries.id AND f.missing_since IS NULL),
    last_scan_at    = sqlc.arg(at),
    last_scan_error = sqlc.arg(error)
WHERE libraries.id = sqlc.arg(id);

-- name: SetLibraryScanError :exec
UPDATE libraries SET last_scan_error = ? WHERE id = ?;

-- name: ListFilesToProbe :many
-- Videos not read yet, and ones that failed before sqlc.arg(retry_before).
SELECT id, path FROM files
WHERE library_id = sqlc.arg(library_id)
  AND class IN ('video', 'sample', 'extra')
  AND missing_since IS NULL
  AND (probe_state = '' OR (probe_state = 'failed' AND probed_at < sqlc.arg(retry_before)))
ORDER BY path;

-- name: SetFileProbe :exec
UPDATE files SET
    probe_state = sqlc.arg(state), probed_at = sqlc.arg(probed_at), probe_error = sqlc.arg(error),
    container = sqlc.arg(container), duration_ms = sqlc.arg(duration_ms), bitrate = sqlc.arg(bitrate),
    chapter_count = sqlc.arg(chapter_count),
    video_codec = sqlc.arg(video_codec), width = sqlc.arg(width), height = sqlc.arg(height),
    resolution = sqlc.arg(resolution), hdr = sqlc.arg(hdr), bit_depth = sqlc.arg(bit_depth), fps = sqlc.arg(fps),
    audio_codec = sqlc.arg(audio_codec), audio_profile = sqlc.arg(audio_profile),
    audio_channels = sqlc.arg(audio_channels), atmos = sqlc.arg(atmos),
    audio_langs = sqlc.arg(audio_langs), subtitle_langs = sqlc.arg(subtitle_langs),
    audio_count = sqlc.arg(audio_count), subtitle_count = sqlc.arg(subtitle_count)
WHERE id = sqlc.arg(id);

-- name: DeleteStreamsByFile :exec
DELETE FROM streams WHERE file_id = ?;

-- name: InsertStream :exec
INSERT INTO streams (file_id, idx, kind, codec, profile, language, title, is_default, forced, hearing_impaired,
    commentary, bitrate, width, height, fps, bit_depth, hdr, dv_profile, channels, channel_layout, atmos, text_based)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: ListStreamsByFile :many
SELECT * FROM streams WHERE file_id = ? ORDER BY idx;

-- name: UpsertProbeRaw :exec
INSERT INTO file_probe_raw (file_id, json) VALUES (?, ?)
ON CONFLICT (file_id) DO UPDATE SET json = excluded.json;

-- name: DeleteProbeRaw :exec
DELETE FROM file_probe_raw WHERE file_id = ?;

-- name: GetProbeRaw :one
SELECT json FROM file_probe_raw WHERE file_id = ?;

-- name: CountVideosByResolution :many
SELECT resolution AS value, COUNT(*) AS files FROM files
WHERE probe_state = 'ok' AND missing_since IS NULL AND resolution <> '' GROUP BY resolution;

-- name: CountVideosByCodec :many
SELECT video_codec AS value, COUNT(*) AS files FROM files
WHERE probe_state = 'ok' AND missing_since IS NULL AND video_codec <> '' GROUP BY video_codec;

-- name: CountVideosByHDR :many
SELECT hdr AS value, COUNT(*) AS files FROM files
WHERE probe_state = 'ok' AND missing_since IS NULL AND hdr <> '' GROUP BY hdr;
