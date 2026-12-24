package database

import (
	"database/sql"
	"io/fs"
	"path/filepath"
	"testing"
)

func TestLabelsOnlyMigrationConvertsLegacyRelations(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "legacy-relations.db"))
	if err != nil {
		t.Fatalf("open SQLite: %v", err)
	}
	defer db.Close()

	legacyMigrations := []string{
		"migrations/001_initial.sql",
		"migrations/002_document_storage.sql",
		"migrations/003_attachment_blobs.sql",
		"migrations/004_attachment_parent.sql",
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

	if _, err := db.Exec(`
		INSERT INTO notes(id, title, type, mime, content, created_at, updated_at)
		VALUES('legacy-note', 'Legacy', 'text', 'text/plain', '', 'now', 'now')
	`); err != nil {
		t.Fatalf("insert legacy note: %v", err)
	}
	if _, err := db.Exec(`
		INSERT INTO attributes(id, note_id, kind, name, value, is_inheritable, position, created_at, updated_at)
		VALUES('legacy-rel', 'legacy-note', 'relation', 'related', 'other', 0, 0, 'now', 'now')
	`); err != nil {
		t.Fatalf("insert legacy relation: %v", err)
	}

	if err := migrate(db, migrationFiles); err != nil {
		t.Fatalf("apply pending migrations: %v", err)
	}

	var kind string
	if err := db.QueryRow(`SELECT kind FROM attributes WHERE id = 'legacy-rel'`).Scan(&kind); err != nil {
		t.Fatalf("read migrated attribute: %v", err)
	}
	if kind != "label" {
		t.Fatalf("migrated attribute kind = %q, want label", kind)
	}
}
