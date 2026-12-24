CREATE TABLE note_views (note_id TEXT PRIMARY KEY REFERENCES notes(id) ON DELETE CASCADE, view TEXT NOT NULL CHECK (view IN ('cards','list','grid')));
