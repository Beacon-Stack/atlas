-- +goose Up

-- title_key names what a video is: one movie cut and part, or one
-- episode. Videos sharing a key are the same title. It is built from the
-- owning app's record when there is one, else from the file's name
-- (parsed_title, parsed_year), and is empty when there is not enough to
-- go on. edition and part come from the file's name either way.
ALTER TABLE files ADD COLUMN title_key TEXT NOT NULL DEFAULT '';
ALTER TABLE files ADD COLUMN parsed_title TEXT NOT NULL DEFAULT '';
ALTER TABLE files ADD COLUMN parsed_year INTEGER NOT NULL DEFAULT 0;
ALTER TABLE files ADD COLUMN edition TEXT NOT NULL DEFAULT '';
ALTER TABLE files ADD COLUMN part INTEGER NOT NULL DEFAULT 0;
-- A hash of the file's size and three 1 MiB samples of it. Two files
-- with the same size and sample_hash are almost certainly identical.
ALTER TABLE files ADD COLUMN sample_hash TEXT NOT NULL DEFAULT '';
CREATE INDEX files_title_key ON files (title_key);

-- Groups of duplicates a person chose not to be shown again.
CREATE TABLE duplicate_ignores (
    kind       TEXT NOT NULL CHECK (kind IN ('title', 'identical')),
    key        TEXT NOT NULL,
    created_at TEXT NOT NULL,
    PRIMARY KEY (kind, key)
);

-- +goose Down
DROP TABLE duplicate_ignores;
DROP INDEX files_title_key;
ALTER TABLE files DROP COLUMN sample_hash;
ALTER TABLE files DROP COLUMN part;
ALTER TABLE files DROP COLUMN edition;
ALTER TABLE files DROP COLUMN parsed_year;
ALTER TABLE files DROP COLUMN parsed_title;
ALTER TABLE files DROP COLUMN title_key;
