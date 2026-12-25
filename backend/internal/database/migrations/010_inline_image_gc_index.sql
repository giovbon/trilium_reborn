CREATE INDEX idx_inline_attachments_created ON note_attachments(created_at, id) WHERE is_inline = 1;
