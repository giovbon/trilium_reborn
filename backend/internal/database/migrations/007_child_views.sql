ALTER TABLE note_views RENAME TO old_note_views;
CREATE TABLE note_views (note_id TEXT PRIMARY KEY REFERENCES notes(id) ON DELETE CASCADE, view TEXT NOT NULL CHECK (view IN ('list','grid','compact')));
INSERT INTO note_views(note_id,view) SELECT note_id, CASE WHEN view='cards' THEN 'list' ELSE view END FROM old_note_views;
DROP TABLE old_note_views;
