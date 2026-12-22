-- name: ListFilesForSpaceReport :many
-- What the space report adds up: every video file the last scan found
-- (samples and extras included), in one library or (with an empty id)
-- in all. Subtitles, images and the like are not counted.
SELECT library_id, path, rel_path, class, size_bytes, inode, nlink, probe_state, resolution, video_codec,
       hdr, container, audio_codec, audio_profile, atmos, owner_state
FROM files
WHERE missing_since IS NULL
  AND class IN ('video', 'sample', 'extra')
  AND (sqlc.arg(library_id) = '' OR library_id = sqlc.arg(library_id));
