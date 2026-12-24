package database

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"sync/atomic"
	"testing"
)

const benchmarkNoteCount = 12_000

// BenchmarkSQLiteReadPaths measures the SQL read paths used by the tree and
// FTS endpoints against an isolated synthetic notebook. It also compares
// concurrent read throughput with different database/sql pool widths.
func BenchmarkSQLiteReadPaths(b *testing.B) {
	db, rootID := newBenchmarkDatabase(b)
	defer db.Close()

	b.Run("TreePage", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if err := benchmarkTreePage(db, rootID); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("SearchPage", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if err := benchmarkSearchPage(db); err != nil {
				b.Fatal(err)
			}
		}
	})

	for _, maxOpen := range []int{1, 2, 4, 8} {
		maxOpen := maxOpen
		b.Run(fmt.Sprintf("ConcurrentMixedReads/Pool-%d", maxOpen), func(b *testing.B) {
			db.SetMaxOpenConns(maxOpen)
			db.SetMaxIdleConns(maxOpen)
			benchmarkConcurrentMixedReads(b, db, rootID)
		})
	}
}

func newBenchmarkDatabase(b *testing.B) (*sql.DB, string) {
	b.Helper()

	db, err := Open(filepath.Join(b.TempDir(), "benchmark.sqlite"))
	if err != nil {
		b.Fatalf("open benchmark database: %v", err)
	}

	const rootID = "benchmark-root"
	tx, err := db.Begin()
	if err != nil {
		_ = db.Close()
		b.Fatalf("begin benchmark seed: %v", err)
	}
	rollback := true
	defer func() {
		if rollback {
			_ = tx.Rollback()
		}
	}()

	const timestamp = "2026-01-01T00:00:00Z"
	if _, err := tx.Exec(
		"INSERT INTO notes(id, title, type, mime, content, created_at, updated_at) VALUES(?, 'Benchmark notebook', 'text', 'text/plain', '', ?, ?)",
		rootID, timestamp, timestamp,
	); err != nil {
		_ = db.Close()
		b.Fatalf("insert benchmark root: %v", err)
	}
	if _, err := tx.Exec(
		"INSERT INTO branches(id, parent_id, child_id, position, created_at) VALUES('benchmark-root-branch', NULL, ?, 0, ?)",
		rootID, timestamp,
	); err != nil {
		_ = db.Close()
		b.Fatalf("insert benchmark root branch: %v", err)
	}

	noteStmt, err := tx.Prepare(
		"INSERT INTO notes(id, title, type, mime, content, created_at, updated_at) VALUES(?, ?, 'text', 'text/plain', ?, ?, ?)",
	)
	if err != nil {
		_ = db.Close()
		b.Fatalf("prepare benchmark notes: %v", err)
	}
	defer noteStmt.Close()

	branchStmt, err := tx.Prepare(
		"INSERT INTO branches(id, parent_id, child_id, position, created_at) VALUES(?, ?, ?, ?, ?)",
	)
	if err != nil {
		_ = db.Close()
		b.Fatalf("prepare benchmark branches: %v", err)
	}
	defer branchStmt.Close()

	for i := 0; i < benchmarkNoteCount; i++ {
		id := fmt.Sprintf("benchmark-note-%05d", i)
		title := fmt.Sprintf("Synthetic note %05d", i)
		content := "synthetic body for tree and search performance measurements"
		if i%10 == 0 {
			content += " needle"
		}
		if _, err := noteStmt.Exec(id, title, content, timestamp, timestamp); err != nil {
			_ = db.Close()
			b.Fatalf("insert benchmark note %d: %v", i, err)
		}
		if _, err := branchStmt.Exec(
			fmt.Sprintf("benchmark-branch-%05d", i),
			rootID,
			id,
			i,
			timestamp,
		); err != nil {
			_ = db.Close()
			b.Fatalf("insert benchmark branch %d: %v", i, err)
		}
	}

	if err := tx.Commit(); err != nil {
		_ = db.Close()
		b.Fatalf("commit benchmark seed: %v", err)
	}
	rollback = false

	return db, rootID
}

// Keep these queries aligned with the count + page operations in the HTTP
// handlers. Measuring only the SELECT page would hide the count-query cost.
func benchmarkTreePage(db *sql.DB, parentID string) error {
	const countQuery = "SELECT COUNT(*) " +
		"FROM branches b JOIN notes n ON n.id = b.child_id " +
		"WHERE n.is_deleted = 0 AND b.parent_id IS ?"
	var total int64
	if err := db.QueryRow(countQuery, parentID).Scan(&total); err != nil {
		return err
	}

	const pageQuery = "SELECT b.id, n.id, n.title, n.type, n.updated_at, " +
		"EXISTS(SELECT 1 FROM branches child " +
		"JOIN notes active_child ON active_child.id = child.child_id AND active_child.is_deleted = 0 " +
		"WHERE child.parent_id = n.id) " +
		"FROM branches b JOIN notes n ON n.id = b.child_id " +
		"WHERE b.parent_id IS ? AND n.is_deleted = 0 " +
		"ORDER BY b.position, n.title COLLATE NOCASE LIMIT 100 OFFSET 0"
	rows, err := db.Query(pageQuery, parentID)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var branchID, noteID, title, noteType, updatedAt string
		var hasChildren int
		if err := rows.Scan(&branchID, &noteID, &title, &noteType, &updatedAt, &hasChildren); err != nil {
			return err
		}
	}
	return rows.Err()
}

func benchmarkSearchPage(db *sql.DB) error {
	const match = "\"needle\""
	var total int64
	if err := db.QueryRow(
		"SELECT COUNT(*) FROM notes_fts " +
			"JOIN notes n ON n.id = notes_fts.note_id " +
			"WHERE notes_fts MATCH ? AND n.is_deleted = 0",
		match,
	).Scan(&total); err != nil {
		return err
	}

	rows, err := db.Query(
		"SELECT n.id, n.title, n.type, n.updated_at, " +
			"snippet(notes_fts, 2, '<mark>', '</mark>', ' … ', 16) " +
			"FROM notes_fts JOIN notes n ON n.id = notes_fts.note_id " +
			"WHERE notes_fts MATCH ? AND n.is_deleted = 0 " +
			"ORDER BY rank LIMIT 50 OFFSET 0",
		match,
	)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var noteID, title, noteType, updatedAt, snippet string
		if err := rows.Scan(&noteID, &title, &noteType, &updatedAt, &snippet); err != nil {
			return err
		}
	}
	return rows.Err()
}

func benchmarkConcurrentMixedReads(b *testing.B, db *sql.DB, rootID string) {
	var sequence atomic.Uint64
	before := db.Stats()

	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			var err error
			if sequence.Add(1)%4 == 0 {
				err = benchmarkSearchPage(db)
			} else {
				err = benchmarkTreePage(db, rootID)
			}
			if err != nil {
				b.Errorf("concurrent read: %v", err)
				return
			}
		}
	})
	b.StopTimer()

	after := db.Stats()
	operations := float64(b.N)
	if operations > 0 {
		b.ReportMetric(float64(after.WaitCount-before.WaitCount)/operations, "pool-waits/op")
		b.ReportMetric(float64((after.WaitDuration-before.WaitDuration).Nanoseconds())/operations, "pool-wait-ns/op")
	}
}
