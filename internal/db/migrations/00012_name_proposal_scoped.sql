-- +goose Up

-- 1 when the app answered with a scope: new_path is then the file's
-- name and its folder, and the app can be asked to change only one of
-- the two. 0 for an app that renames one way only.
ALTER TABLE name_proposals ADD COLUMN scoped INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE name_proposals DROP COLUMN scoped;
