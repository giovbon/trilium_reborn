package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"time"
)

const (
	inlineImageCleanupInterval = 24 * time.Hour
	inlineImageRetention       = 24 * time.Hour
)

func (s *Server) runInlineImageCleanupLoop() {
	run := func() {
		s.blobMu.Lock()
		defer s.blobMu.Unlock()
		removed, err := cleanupUnreferencedInlineImages(context.Background(), s.db, s.blobDir, time.Now().Add(-inlineImageRetention))
		if err != nil {
			slog.Error("inline image garbage collection failed", "error", err)
			return
		}
		if removed > 0 { slog.Info("removed unreferenced inline images", "count", removed) }
	}
	run()
	ticker := time.NewTicker(inlineImageCleanupInterval)
	defer ticker.Stop()
	for range ticker.C { run() }
}

func cleanupUnreferencedInlineImages(ctx context.Context, db *sql.DB, blobDir string, cutoff time.Time) (int, error) {
	rows, err := db.QueryContext(ctx, `SELECT document_json FROM notes WHERE document_json IS NOT NULL`)
	if err != nil { return 0, err }
	referenced := make(map[string]struct{})
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil { rows.Close(); return 0, err }
		if err := collectInlineImageIDs(json.RawMessage(raw), referenced); err != nil {
			rows.Close()
			return 0, err // Fail closed if any stored document is malformed.
		}
	}
	if err := rows.Err(); err != nil { rows.Close(); return 0, err }
	rows.Close()

	candidates, err := db.QueryContext(ctx, `SELECT id, blob_sha256, created_at FROM note_attachments WHERE is_inline = 1`)
	if err != nil { return 0, err }
	type candidate struct{ id, hash string }
	var stale []candidate
	for candidates.Next() {
		var item candidate
		var createdAt string
		if err := candidates.Scan(&item.id, &item.hash, &createdAt); err != nil { candidates.Close(); return 0, err }
		if _, used := referenced[item.id]; used { continue }
		created, err := time.Parse(time.RFC3339Nano, createdAt)
		if err != nil { candidates.Close(); return 0, err }
		if created.Before(cutoff) { stale = append(stale, item) }
	}
	if err := candidates.Err(); err != nil { candidates.Close(); return 0, err }
	candidates.Close()
	if len(stale) == 0 { return 0, nil }

	tx, err := db.BeginTx(ctx, nil)
	if err != nil { return 0, err }
	defer tx.Rollback()
	hashes := make(map[string]struct{})
	for _, item := range stale {
		if _, err := tx.ExecContext(ctx, `DELETE FROM note_attachments WHERE id = ? AND is_inline = 1`, item.id); err != nil { return 0, err }
		hashes[item.hash] = struct{}{}
	}
	var filesToRemove []string
	for hash := range hashes {
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM note_attachments WHERE blob_sha256 = ?`, hash).Scan(&count); err != nil { return 0, err }
		if count != 0 { continue }
		if _, err := tx.ExecContext(ctx, `DELETE FROM blobs WHERE sha256 = ?`, hash); err != nil { return 0, err }
		if path := blobStoragePath(blobDir, hash); path != "" { filesToRemove = append(filesToRemove, path) }
	}
	if err := tx.Commit(); err != nil { return 0, err }
	for _, path := range filesToRemove {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			slog.Error("remove orphaned inline image blob", "path", path, "error", err)
		}
	}
	return len(stale), nil
}

func collectInlineImageIDs(raw json.RawMessage, referenced map[string]struct{}) error {
	var root any
	if err := json.Unmarshal(raw, &root); err != nil { return err }
	var walk func(any)
	walk = func(value any) {
		switch node := value.(type) {
		case map[string]any:
			if node["type"] == "image" {
				if attrs, ok := node["attrs"].(map[string]any); ok {
					if id, ok := attrs["attachmentId"].(string); ok && id != "" { referenced[id] = struct{}{} }
				}
			}
			for _, child := range node { walk(child) }
		case []any:
			for _, child := range node { walk(child) }
		}
	}
	walk(root)
	return nil
}
