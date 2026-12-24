package database

import (
	"database/sql"
	"io/fs"
	"path/filepath"
	"testing"
)

func TestAttachmentParentMigrationBackfillsExistingReferences(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "legacy-attachments.db"))
	if err != nil {
		t.Fatalf("open SQLite: %v", err)
	}
	defer db.Close()

	legacyMigrations := []string{
		"migrations/001_initial.sql",
		"migrations/002_document_storage.sql",
		"migrations/003_attachment_blobs.sql",
	}
	if _, err := db.Exec(`CREATE TABLE schema_migrations (version TEXT PRIMARY KEY, applied_at TEXT NOT NULL)`); err != nil {
		t.Fatalf("create migration ledger: %v", err)
	}
	for _, name := range legacyMigrations {
		contents, err := fs.ReadFile(migrationFiles, name)
		if err != nil {
			t.Fatalf("read migration %s: %v", name, err)
		}
		if _, err := db.Exec(string(contents)); err != nil {
			t.Fatalf("apply migration %s: %v", name, err)
		}
		if _, err := db.Exec(`INSERT INTO schema_migrations(version, applied_at) VALUES(?, 'now')`, name); err != nil {
			t.Fatalf("record migration %s: %v", name, err)
		}
	}

	const (
		noteID       = "legacy-note"
		attachmentID = "legacy-attachment"
		sha256Hex    = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	)
	if _, err := db.Exec(`
		INSERT INTO notes(id, title, type, mime, content, created_at, updated_at)
		VALUES(?, 'Legacy note', 'text', 'text/plain', '', 'now', 'now')
	`, noteID); err != nil {
		t.Fatalf("insert legacy note: %v", err)
	}
	if _, err := db.Exec(`
		INSERT INTO blobs(sha256, size, media_type, created_at)
		VALUES(?, 5, 'text/plain', 'now')
	`, sha256Hex); err != nil {
		t.Fatalf("insert legacy blob: %v", err)
	}
	if _, err := db.Exec(`
		INSERT INTO note_attachments(id, note_id, blob_sha256, file_name, created_at)
		VALUES(?, ?, ?, 'legacy.txt', 'now')
	`, attachmentID, noteID, sha256Hex); err != nil {
		t.Fatalf("insert legacy attachment: %v", err)
	}

	if err := migrate(db, migrationFiles); err != nil {
		t.Fatalf("apply pending migrations: %v", err)
	}

	var parentID sql.NullString
	if err := db.QueryRow(`SELECT parent_id FROM note_attachments WHERE id = ?`, attachmentID).Scan(&parentID); err != nil {
		t.Fatalf("read migrated attachment: %v", err)
	}
	if !parentID.Valid || parentID.String != noteID {
		t.Fatalf("migrated parent_id = %q (valid=%v), want %q", parentID.String, parentID.Valid, noteID)
	}

	// New deployments must be able to place the reference at the notebook root.
	if _, err := db.Exec(`UPDATE note_attachments SET parent_id = NULL WHERE id = ?`, attachmentID); err != nil {
		t.Fatalf("clear parent_id for root placement: %v", err)
	}
}
