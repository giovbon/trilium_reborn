package database

import (
	"context"
	"path/filepath"
	"testing"
)

func TestOpenAppliesSchemaAndFTSTriggers(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "notes.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer db.Close()

	ctx := context.Background()
	_, err = db.ExecContext(ctx, `
		INSERT INTO notes(id, title, type, mime, content, created_at, updated_at)
		VALUES('test-note', 'Initial title', 'text', 'text/plain', 'searchable sample', 'now', 'now')
	`)
	if err != nil {
		t.Fatalf("insert note: %v", err)
	}

	var found string
	if err := db.QueryRowContext(ctx, `SELECT note_id FROM notes_fts WHERE notes_fts MATCH 'searchable'`).Scan(&found); err != nil {
		t.Fatalf("FTS query after insert: %v", err)
	}
	if found != "test-note" {
		t.Fatalf("FTS found note %q, want test-note", found)
	}

	_, err = db.ExecContext(ctx, `UPDATE notes SET title = 'Updated title' WHERE id = 'test-note'`)
	if err != nil {
		t.Fatalf("update note: %v", err)
	}
	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM notes_fts WHERE notes_fts MATCH 'Initial'`).Scan(&count); err != nil {
		t.Fatalf("FTS old-title query: %v", err)
	}
	if count != 0 {
		t.Fatalf("old title still indexed, count = %d", count)
	}
}
