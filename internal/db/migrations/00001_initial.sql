-- +goose Up

-- Conventions: ids are UUID text, timestamps are RFC3339 UTC text,
-- booleans are INTEGER 0/1.

-- An app registered in Pulse whose libraries Atlas inventories (Pilot,
-- Prism). Its API key is never stored: it is read from Pulse when needed.
CREATE TABLE sources (
    id               TEXT PRIMARY KEY,
    pulse_service_id TEXT NOT NULL UNIQUE,
    name             TEXT NOT NULL,
    kind             TEXT NOT NULL CHECK (kind IN ('tv', 'movies')),
    api_url          TEXT NOT NULL,
    status           TEXT NOT NULL DEFAULT 'unknown',
    last_synced_at   TEXT,
    created_at       TEXT NOT NULL,
    updated_at       TEXT NOT NULL
);

-- A library folder a source reported. state says whether Atlas can see
-- the folder inside its own container; state_detail says why not.
CREATE TABLE libraries (
    id               TEXT PRIMARY KEY,
    source_id        TEXT NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
    owner_library_id TEXT NOT NULL,
    name             TEXT NOT NULL,
    root_path        TEXT NOT NULL,
    naming_format    TEXT NOT NULL DEFAULT '',
    folder_format    TEXT NOT NULL DEFAULT '',
    state            TEXT NOT NULL DEFAULT 'unknown'
                     CHECK (state IN ('unknown', 'ok', 'unreachable', 'empty', 'excluded')),
    state_detail     TEXT NOT NULL DEFAULT '',
    created_at       TEXT NOT NULL,
    updated_at       TEXT NOT NULL,
    UNIQUE (source_id, owner_library_id)
);

-- +goose Down
DROP TABLE libraries;
DROP TABLE sources;
