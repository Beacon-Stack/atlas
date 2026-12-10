-- +goose Up

-- Folders inside a library that the last scan could not read (no
-- permission, a disk error). What Atlas already knows about the files
-- beneath one is left as it is until the folder can be read again. The
-- list is brought up to date by every scan that walks the library; since
-- is when a folder was first found unreadable.
CREATE TABLE unreadable_folders (
    library_id TEXT NOT NULL REFERENCES libraries(id) ON DELETE CASCADE,
    path       TEXT NOT NULL,
    detail     TEXT NOT NULL DEFAULT '',
    since      TEXT NOT NULL,
    PRIMARY KEY (library_id, path)
);

-- +goose Down
DROP TABLE unreadable_folders;
