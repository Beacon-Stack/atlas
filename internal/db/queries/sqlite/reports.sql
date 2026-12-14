-- name: ListFilesForSpaceReport :many
-- What the space report adds up: every file the last scan found, in one
-- library or (with an empty id) in all.
SELECT library_id, path, rel_path, class, size_bytes, inode, nlink, probe_state, resolution, video_codec,
       hdr, container, audio_codec, audio_profile, atmos, owner_state
FROM files
WHERE missing_since IS NULL
  AND (sqlc.arg(library_id) = '' OR library_id = sqlc.arg(library_id));
