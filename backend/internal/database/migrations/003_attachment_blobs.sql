CREATE TABLE blobs (
    sha256      TEXT PRIMARY KEY CHECK (length(sha256) = 64),
    size        INTEGER NOT NULL CHECK (size >= 0),
    media_type  TEXT NOT NULL,
    created_at  TEXT NOT NULL
);

CREATE TABLE note_attachments (
    id          TEXT PRIMARY KEY,
    note_id     TEXT NOT NULL REFERENCES notes(id) ON DELETE CASCADE,
    blob_sha256 TEXT NOT NULL REFERENCES blobs(sha256) ON DELETE RESTRICT,
    file_name   TEXT NOT NULL,
    created_at  TEXT NOT NULL
);

CREATE INDEX idx_note_attachments_note_created ON note_attachments(note_id, created_at, id);
CREATE INDEX idx_note_attachments_blob ON note_attachments(blob_sha256);
