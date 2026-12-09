-- +goose Up

-- owner_missing_since is set when the app that owned a library no longer
-- lists it, or has left Pulse. Atlas keeps the library and what it knows
-- about it; a person decides whether to keep it (keep_without_owner) or
-- remove it from Atlas.
ALTER TABLE libraries ADD COLUMN owner_missing_since TEXT;
ALTER TABLE libraries ADD COLUMN keep_without_owner INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE libraries DROP COLUMN keep_without_owner;
ALTER TABLE libraries DROP COLUMN owner_missing_since;
