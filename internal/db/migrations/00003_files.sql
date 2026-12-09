-- +goose Up

-- One row per file found under a library folder. Columns up to nlink are
-- what the disk says; later migrations add what ffprobe and the owning
-- app say.
--
-- missing_since is set the first time a scan does not find the file, and
-- the row is removed only when a later scan still does not find it.
CREATE TABLE files (
    id            TEXT PRIMARY KEY,
    library_id    TEXT NOT NULL REFERENCES libraries(id) ON DELETE CASCADE,
    path          TEXT NOT NULL UNIQUE,
    rel_path      TEXT NOT NULL,
    dir           TEXT NOT NULL,
    name          TEXT NOT NULL,
    ext           TEXT NOT NULL,
    class         TEXT NOT NULL
                  CHECK (class IN ('video', 'sample', 'extra', 'subtitle', 'image', 'metadata', 'other')),
    size_bytes    INTEGER NOT NULL,
    mtime_ns      INTEGER NOT NULL,
    dev           INTEGER NOT NULL DEFAULT 0,
    inode         INTEGER NOT NULL DEFAULT 0,
    nlink         INTEGER NOT NULL DEFAULT 1,
    first_seen_at TEXT NOT NULL,
    last_seen_at  TEXT NOT NULL,
    missing_since TEXT
);

CREATE INDEX files_library_class ON files (library_id, class);
CREATE INDEX files_name ON files (name, id);
CREATE INDEX files_size ON files (size_bytes, id);
CREATE INDEX files_inode ON files (inode);

ALTER TABLE libraries ADD COLUMN file_count INTEGER NOT NULL DEFAULT 0;
ALTER TABLE libraries ADD COLUMN video_count INTEGER NOT NULL DEFAULT 0;
ALTER TABLE libraries ADD COLUMN total_bytes INTEGER NOT NULL DEFAULT 0;
ALTER TABLE libraries ADD COLUMN last_scan_at TEXT;
ALTER TABLE libraries ADD COLUMN last_scan_error TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE libraries DROP COLUMN last_scan_error;
ALTER TABLE libraries DROP COLUMN last_scan_at;
ALTER TABLE libraries DROP COLUMN total_bytes;
ALTER TABLE libraries DROP COLUMN video_count;
ALTER TABLE libraries DROP COLUMN file_count;
DROP TABLE files;
