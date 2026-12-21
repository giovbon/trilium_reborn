ALTER TABLE notes ADD COLUMN document_json TEXT;
ALTER TABLE notes ADD COLUMN document_version INTEGER NOT NULL DEFAULT 1 CHECK (document_version >= 1);
