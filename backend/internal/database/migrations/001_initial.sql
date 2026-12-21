CREATE TABLE notes (
    id          TEXT PRIMARY KEY,
    title       TEXT NOT NULL DEFAULT 'Untitled',
    type        TEXT NOT NULL DEFAULT 'text',
    mime        TEXT NOT NULL DEFAULT 'text/plain',
    content     TEXT NOT NULL DEFAULT '',
    is_deleted  INTEGER NOT NULL DEFAULT 0 CHECK (is_deleted IN (0, 1)),
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
);

CREATE INDEX idx_notes_updated_at ON notes(updated_at DESC);
CREATE INDEX idx_notes_active_title ON notes(is_deleted, title COLLATE NOCASE);

-- A branch is a relationship, not the note itself. A note can therefore
-- appear under more than one parent without duplicating its content.
-- NULL parent_id represents the virtual root of the notebook.
CREATE TABLE branches (
    id          TEXT PRIMARY KEY,
    parent_id   TEXT NULL REFERENCES notes(id) ON DELETE CASCADE,
    child_id    TEXT NOT NULL REFERENCES notes(id) ON DELETE CASCADE,
    position    INTEGER NOT NULL DEFAULT 0,
    created_at  TEXT NOT NULL,
    CHECK (parent_id IS NULL OR parent_id <> child_id)
);

CREATE UNIQUE INDEX idx_branches_unique_edge
    ON branches(COALESCE(parent_id, ''), child_id);
CREATE INDEX idx_branches_parent_position
    ON branches(parent_id, position, child_id);
CREATE INDEX idx_branches_child ON branches(child_id);

CREATE TABLE attributes (
    id             TEXT PRIMARY KEY,
    note_id        TEXT NOT NULL REFERENCES notes(id) ON DELETE CASCADE,
    kind           TEXT NOT NULL CHECK (kind IN ('label', 'relation')),
    name           TEXT NOT NULL,
    value          TEXT NOT NULL DEFAULT '',
    is_inheritable INTEGER NOT NULL DEFAULT 0 CHECK (is_inheritable IN (0, 1)),
    position       INTEGER NOT NULL DEFAULT 0,
    created_at     TEXT NOT NULL,
    updated_at     TEXT NOT NULL
);

CREATE INDEX idx_attributes_note_position ON attributes(note_id, position, name);
CREATE INDEX idx_attributes_name_value ON attributes(name, value);

CREATE VIRTUAL TABLE notes_fts USING fts5(
    note_id UNINDEXED,
    title,
    content,
    tokenize = 'unicode61 remove_diacritics 2'
);

CREATE TRIGGER notes_fts_insert AFTER INSERT ON notes BEGIN
    INSERT INTO notes_fts(note_id, title, content)
    VALUES (new.id, new.title, new.content);
END;

CREATE TRIGGER notes_fts_update AFTER UPDATE OF title, content ON notes BEGIN
    DELETE FROM notes_fts WHERE note_id = old.id;
    INSERT INTO notes_fts(note_id, title, content)
    VALUES (new.id, new.title, new.content);
END;

CREATE TRIGGER notes_fts_delete AFTER DELETE ON notes BEGIN
    DELETE FROM notes_fts WHERE note_id = old.id;
END;
