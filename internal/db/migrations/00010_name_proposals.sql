-- +goose Up

-- The files an owning app (Pilot, Prism) would rename if it were asked
-- to: its answer to a dry run of its own rename, as of the last complete
-- round of asking. Replaced as a whole per source; a round that fails
-- leaves the previous list in place. Nothing here was renamed.
CREATE TABLE name_proposals (
    source_id     TEXT NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
    owner_file_id TEXT NOT NULL,
    path          TEXT NOT NULL,
    new_path      TEXT NOT NULL,
    -- Subtitle files the app would move with it.
    extra_files   INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (source_id, owner_file_id)
);
CREATE INDEX name_proposals_path ON name_proposals (path);

ALTER TABLE sources ADD COLUMN names_checked_at TEXT;
ALTER TABLE sources ADD COLUMN names_error TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE sources DROP COLUMN names_error;
ALTER TABLE sources DROP COLUMN names_checked_at;
DROP TABLE name_proposals;
