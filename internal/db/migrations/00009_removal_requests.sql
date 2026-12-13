-- +goose Up

-- A file a person marked for removal. Atlas removes nothing: it asked
-- the app that owns the library (Prism, Pilot) to put the file on its
-- review list, and this row remembers that it did. remote_id is the
-- request's id in that app; status is the app's last answer about it
-- (checking: a person approved it and the app is moving the file to its
-- recycle bin).
CREATE TABLE removal_requests (
    file_id      TEXT PRIMARY KEY REFERENCES files(id) ON DELETE CASCADE,
    source_id    TEXT NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
    remote_id    TEXT NOT NULL,
    status       TEXT NOT NULL DEFAULT 'pending'
                 CHECK (status IN ('pending', 'checking', 'removed', 'dismissed')),
    -- Why the app last left the file alone, in its words.
    detail       TEXT NOT NULL DEFAULT '',
    requested_at TEXT NOT NULL,
    checked_at   TEXT NOT NULL
);

-- +goose Down
DROP TABLE removal_requests;
