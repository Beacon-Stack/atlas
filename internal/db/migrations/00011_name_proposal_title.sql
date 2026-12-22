-- +goose Up

-- The movie or series a proposal belongs to. The apps rename by title,
-- so a rename asked from Atlas covers every proposal of one title.
-- Rows from before this column have '' until the next scan replaces them.
ALTER TABLE name_proposals ADD COLUMN title_id TEXT NOT NULL DEFAULT '';
CREATE INDEX name_proposals_title ON name_proposals (source_id, title_id);

-- +goose Down
DROP INDEX name_proposals_title;
ALTER TABLE name_proposals DROP COLUMN title_id;
