-- +goose Up

-- The files each owning app (Pilot, Prism) says it tracks, as of the last
-- complete fetch. Replaced as a whole per source; a fetch that fails
-- leaves the previous list in place.
CREATE TABLE owner_records (
    source_id     TEXT NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
    owner_file_id TEXT NOT NULL,
    path          TEXT NOT NULL,
    size_bytes    INTEGER NOT NULL DEFAULT 0,
    -- The movie or series.
    title_id      TEXT NOT NULL,
    title         TEXT NOT NULL,
    year          INTEGER NOT NULL DEFAULT 0,
    -- Episodes only.
    season        INTEGER,
    episode       INTEGER,
    episode_title TEXT NOT NULL DEFAULT '',
    quality       TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (source_id, owner_file_id)
);
CREATE INDEX owner_records_path ON owner_records (path);

ALTER TABLE sources ADD COLUMN records_synced_at TEXT;
ALTER TABLE sources ADD COLUMN records_error TEXT NOT NULL DEFAULT '';
ALTER TABLE sources ADD COLUMN record_count INTEGER NOT NULL DEFAULT 0;

-- owner_state: '' not compared yet (or not a video), 'tracked' when the
-- owning app has a record with this exact path, 'untracked' when it has
-- none. The other columns copy the matching record.
ALTER TABLE files ADD COLUMN owner_state TEXT NOT NULL DEFAULT '' CHECK (owner_state IN ('', 'tracked', 'untracked'));
ALTER TABLE files ADD COLUMN owner_file_id TEXT NOT NULL DEFAULT '';
ALTER TABLE files ADD COLUMN owner_title_id TEXT NOT NULL DEFAULT '';
ALTER TABLE files ADD COLUMN owner_title TEXT NOT NULL DEFAULT '';
ALTER TABLE files ADD COLUMN owner_year INTEGER NOT NULL DEFAULT 0;
ALTER TABLE files ADD COLUMN season INTEGER;
ALTER TABLE files ADD COLUMN episode INTEGER;
ALTER TABLE files ADD COLUMN episode_title TEXT NOT NULL DEFAULT '';
CREATE INDEX files_owner_state ON files (library_id, owner_state);

-- +goose Down
DROP INDEX files_owner_state;
ALTER TABLE files DROP COLUMN episode_title;
ALTER TABLE files DROP COLUMN episode;
ALTER TABLE files DROP COLUMN season;
ALTER TABLE files DROP COLUMN owner_year;
ALTER TABLE files DROP COLUMN owner_title;
ALTER TABLE files DROP COLUMN owner_title_id;
ALTER TABLE files DROP COLUMN owner_file_id;
ALTER TABLE files DROP COLUMN owner_state;
ALTER TABLE sources DROP COLUMN record_count;
ALTER TABLE sources DROP COLUMN records_error;
ALTER TABLE sources DROP COLUMN records_synced_at;
DROP TABLE owner_records;
