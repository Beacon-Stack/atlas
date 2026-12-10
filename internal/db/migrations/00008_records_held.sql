-- +goose Up

-- records_held is 1 after a file list was held back because it would
-- have left most of a source's tracked files untracked at once (an app
-- that answers from an empty or reset database looks like this). The
-- list is taken as true when the next fetch says the same.
ALTER TABLE sources ADD COLUMN records_held INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE sources DROP COLUMN records_held;
