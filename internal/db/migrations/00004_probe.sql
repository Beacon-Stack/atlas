-- +goose Up

-- What ffprobe says about a file. The columns on files are a summary for
-- listing and filtering; streams holds every track.
--
-- probe_state: '' not read yet (or the file changed since), 'ok', or
-- 'failed' with the reason in probe_error.
ALTER TABLE files ADD COLUMN probe_state TEXT NOT NULL DEFAULT '' CHECK (probe_state IN ('', 'ok', 'failed'));
ALTER TABLE files ADD COLUMN probed_at TEXT;
ALTER TABLE files ADD COLUMN probe_error TEXT NOT NULL DEFAULT '';
ALTER TABLE files ADD COLUMN container TEXT NOT NULL DEFAULT '';
ALTER TABLE files ADD COLUMN duration_ms INTEGER NOT NULL DEFAULT 0;
ALTER TABLE files ADD COLUMN bitrate INTEGER NOT NULL DEFAULT 0;
ALTER TABLE files ADD COLUMN chapter_count INTEGER NOT NULL DEFAULT 0;
-- The first video track.
ALTER TABLE files ADD COLUMN video_codec TEXT NOT NULL DEFAULT '';
ALTER TABLE files ADD COLUMN width INTEGER NOT NULL DEFAULT 0;
ALTER TABLE files ADD COLUMN height INTEGER NOT NULL DEFAULT 0;
ALTER TABLE files ADD COLUMN resolution TEXT NOT NULL DEFAULT '';
ALTER TABLE files ADD COLUMN hdr TEXT NOT NULL DEFAULT '';
ALTER TABLE files ADD COLUMN bit_depth INTEGER NOT NULL DEFAULT 0;
ALTER TABLE files ADD COLUMN fps REAL NOT NULL DEFAULT 0;
-- The default audio track, or the first.
ALTER TABLE files ADD COLUMN audio_codec TEXT NOT NULL DEFAULT '';
ALTER TABLE files ADD COLUMN audio_profile TEXT NOT NULL DEFAULT '';
ALTER TABLE files ADD COLUMN audio_channels INTEGER NOT NULL DEFAULT 0;
-- 1 when any audio track carries Dolby Atmos.
ALTER TABLE files ADD COLUMN atmos INTEGER NOT NULL DEFAULT 0;
-- Distinct language tags in track order, comma-separated: "eng,fre".
ALTER TABLE files ADD COLUMN audio_langs TEXT NOT NULL DEFAULT '';
ALTER TABLE files ADD COLUMN subtitle_langs TEXT NOT NULL DEFAULT '';
ALTER TABLE files ADD COLUMN audio_count INTEGER NOT NULL DEFAULT 0;
ALTER TABLE files ADD COLUMN subtitle_count INTEGER NOT NULL DEFAULT 0;

CREATE INDEX files_probe_queue ON files (library_id, probe_state);

-- Every video, audio and subtitle track of a file. idx is the track's
-- index inside the file.
CREATE TABLE streams (
    file_id          TEXT NOT NULL REFERENCES files(id) ON DELETE CASCADE,
    idx              INTEGER NOT NULL,
    kind             TEXT NOT NULL CHECK (kind IN ('video', 'audio', 'subtitle')),
    codec            TEXT NOT NULL DEFAULT '',
    profile          TEXT NOT NULL DEFAULT '',
    language         TEXT NOT NULL DEFAULT '',
    title            TEXT NOT NULL DEFAULT '',
    is_default       INTEGER NOT NULL DEFAULT 0,
    forced           INTEGER NOT NULL DEFAULT 0,
    hearing_impaired INTEGER NOT NULL DEFAULT 0,
    commentary       INTEGER NOT NULL DEFAULT 0,
    bitrate          INTEGER NOT NULL DEFAULT 0,
    -- video
    width            INTEGER NOT NULL DEFAULT 0,
    height           INTEGER NOT NULL DEFAULT 0,
    fps              REAL NOT NULL DEFAULT 0,
    bit_depth        INTEGER NOT NULL DEFAULT 0,
    hdr              TEXT NOT NULL DEFAULT '',
    dv_profile       INTEGER NOT NULL DEFAULT 0,
    -- audio
    channels         INTEGER NOT NULL DEFAULT 0,
    channel_layout   TEXT NOT NULL DEFAULT '',
    atmos            INTEGER NOT NULL DEFAULT 0,
    -- subtitle: 0 for picture-based tracks (PGS, VobSub)
    text_based       INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (file_id, idx)
);

-- ffprobe's own output, kept for fields the summary leaves out.
CREATE TABLE file_probe_raw (
    file_id TEXT PRIMARY KEY REFERENCES files(id) ON DELETE CASCADE,
    json    TEXT NOT NULL
);

-- +goose Down
DROP TABLE file_probe_raw;
DROP TABLE streams;
DROP INDEX files_probe_queue;
ALTER TABLE files DROP COLUMN subtitle_count;
ALTER TABLE files DROP COLUMN audio_count;
ALTER TABLE files DROP COLUMN subtitle_langs;
ALTER TABLE files DROP COLUMN audio_langs;
ALTER TABLE files DROP COLUMN atmos;
ALTER TABLE files DROP COLUMN audio_channels;
ALTER TABLE files DROP COLUMN audio_profile;
ALTER TABLE files DROP COLUMN audio_codec;
ALTER TABLE files DROP COLUMN fps;
ALTER TABLE files DROP COLUMN bit_depth;
ALTER TABLE files DROP COLUMN hdr;
ALTER TABLE files DROP COLUMN resolution;
ALTER TABLE files DROP COLUMN height;
ALTER TABLE files DROP COLUMN width;
ALTER TABLE files DROP COLUMN video_codec;
ALTER TABLE files DROP COLUMN chapter_count;
ALTER TABLE files DROP COLUMN bitrate;
ALTER TABLE files DROP COLUMN duration_ms;
ALTER TABLE files DROP COLUMN container;
ALTER TABLE files DROP COLUMN probe_error;
ALTER TABLE files DROP COLUMN probed_at;
ALTER TABLE files DROP COLUMN probe_state;
