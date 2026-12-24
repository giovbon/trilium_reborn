package database

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"sync"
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

func TestOpenConfiguresEveryPooledConnection(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "pooled-pragmas.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()

	if got := db.Stats().MaxOpenConnections; got != sqliteMaxOpenConnections {
		t.Fatalf("MaxOpenConnections = %d, want %d", got, sqliteMaxOpenConnections)
	}

	ctx := context.Background()
	connections := make([]*sql.Conn, sqliteMaxOpenConnections)
	for i := range connections {
		connections[i], err = db.Conn(ctx)
		if err != nil {
			t.Fatalf("open pooled connection %d: %v", i, err)
		}
		defer connections[i].Close()
	}

	for i, conn := range connections {
		t.Run(fmt.Sprintf("connection-%d", i+1), func(t *testing.T) {
			checkPragmaInt(t, ctx, conn, "foreign_keys", 1)
			checkPragmaInt(t, ctx, conn, "synchronous", 1)
			checkPragmaInt(t, ctx, conn, "busy_timeout", 5000)
			checkPragmaInt(t, ctx, conn, "temp_store", 2)

			var journalMode string
			if err := conn.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&journalMode); err != nil {
				t.Fatalf("read journal_mode: %v", err)
			}
			if journalMode != "wal" {
				t.Fatalf("journal_mode = %q, want wal", journalMode)
			}
		})
	}
}

func checkPragmaInt(t *testing.T, ctx context.Context, conn *sql.Conn, name string, want int) {
	t.Helper()
	var got int
	if err := conn.QueryRowContext(ctx, "PRAGMA "+name).Scan(&got); err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	if got != want {
		t.Fatalf("%s = %d, want %d", name, got, want)
	}
}

func TestOpenHandlesConcurrentWrites(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "concurrent-writes.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()

	const workers = 4
	const writesPerWorker = 25
	ctx := context.Background()
	var wg sync.WaitGroup
	errors := make(chan error, workers*writesPerWorker)

	for worker := 0; worker < workers; worker++ {
		worker := worker
		wg.Add(1)
		go func() {
			defer wg.Done()
			for item := 0; item < writesPerWorker; item++ {
				id := fmt.Sprintf("worker-%d-note-%d", worker, item)
				_, err := db.ExecContext(ctx, `
					INSERT INTO notes(id, title, type, mime, content, created_at, updated_at)
					VALUES(?, ?, 'text', 'text/plain', '', 'now', 'now')
				`, id, id)
				if err != nil {
					errors <- fmt.Errorf("insert %s: %w", id, err)
					return
				}
			}
		}()
	}

	wg.Wait()
	close(errors)
	for err := range errors {
		t.Error(err)
	}

	var count int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM notes").Scan(&count); err != nil {
		t.Fatalf("count inserted notes: %v", err)
	}
	want := workers * writesPerWorker
	if count != want {
		t.Fatalf("inserted note count = %d, want %d", count, want)
	}
}
