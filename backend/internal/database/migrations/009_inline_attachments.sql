ALTER TABLE note_attachments ADD COLUMN is_inline BOOLEAN NOT NULL DEFAULT 0 CHECK (is_inline IN (0, 1));

CREATE INDEX idx_note_attachments_inline_parent
    ON note_attachments(parent_id, is_inline, created_at, id);
