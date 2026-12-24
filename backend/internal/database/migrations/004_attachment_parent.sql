-- Attachments are placed in the same hierarchy as notes. `parent_id` is the
-- current location (NULL means the notebook root), while `note_id` keeps the
-- note that owns the attachment metadata and is updated when it moves to a
-- note. Existing references keep their original note as their location.
ALTER TABLE note_attachments ADD COLUMN parent_id TEXT REFERENCES notes(id) ON DELETE CASCADE;

UPDATE note_attachments SET parent_id = note_id WHERE parent_id IS NULL;

CREATE INDEX idx_note_attachments_parent_created
    ON note_attachments(parent_id, created_at, id);
