package database

import (
	"context"
	"database/sql"
	"io/fs"
	"path/filepath"
	"testing"
)

func TestDocumentMigrationPreservesExistingPlainText(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "legacy.db"))
	if err != nil {
		t.Fatalf("open SQLite: %v", err)
	}
	defer db.Close()

	initial, err := fs.ReadFile(migrationFiles, "migrations/001_initial.sql")
	if err != nil {
		t.Fatalf("read initial migration: %v", err)
	}
	if _, err := db.Exec(string(initial)); err != nil {
		t.Fatalf("apply initial migration: %v", err)
	}
	if _, err := db.Exec(`CREATE TABLE schema_migrations (version TEXT PRIMARY KEY, applied_at TEXT NOT NULL)`); err != nil {
		t.Fatalf("create migration ledger: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO schema_migrations(version, applied_at) VALUES('migrations/001_initial.sql', 'now')`); err != nil {
		t.Fatalf("record initial migration: %v", err)
	}

	const legacyContent = "This legacy note must remain byte-for-byte unchanged."
	if _, err := db.Exec(`
		INSERT INTO notes(id, title, type, mime, content, created_at, updated_at)
		VALUES('legacy-note', 'Legacy', 'text', 'text/plain', ?, 'now', 'now')
	`, legacyContent); err != nil {
		t.Fatalf("insert legacy note: %v", err)
	}

	if err := migrate(db, migrationFiles); err != nil {
		t.Fatalf("apply pending migrations: %v", err)
	}

	var content string
	var document sql.NullString
	var version int
	if err := db.QueryRowContext(context.Background(), `
		SELECT content, document_json, document_version FROM notes WHERE id = 'legacy-note'
	`).Scan(&content, &document, &version); err != nil {
		t.Fatalf("read migrated legacy note: %v", err)
	}
	if content != legacyContent {
		t.Fatalf("legacy content changed: got %q, want %q", content, legacyContent)
	}
	if document.Valid {
		t.Fatalf("legacy note unexpectedly received a rich document: %q", document.String)
	}
	if version != 1 {
		t.Fatalf("document version = %d, want 1", version)
	}
}
