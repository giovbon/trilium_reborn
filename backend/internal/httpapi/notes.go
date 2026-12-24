package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
)

type Note struct {
	ID              string          `json:"id"`
	Title           string          `json:"title"`
	Type            string          `json:"type"`
	MIME            string          `json:"mime"`
	Content         string          `json:"content"`
	Document        json.RawMessage `json:"document,omitempty"`
	DocumentVersion int             `json:"documentVersion"`
	CreatedAt       string          `json:"createdAt"`
	UpdatedAt       string          `json:"updatedAt"`
}

const maxNoteContentBytes = 4 << 20

type createNoteRequest struct {
	Title    string          `json:"title"`
	Type     string          `json:"type"`
	Content  string          `json:"content"`
	Document json.RawMessage `json:"document"`
	ParentID *string         `json:"parentId"`
}

type updateNoteRequest struct {
	Title             *string         `json:"title"`
	Type              *string         `json:"type"`
	Content           *string         `json:"content"`
	Document          json.RawMessage `json:"document"`
	ExpectedUpdatedAt *string         `json:"expectedUpdatedAt"`
}

func (s *Server) getNote(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var note Note
	var documentJSON sql.NullString
	err := s.db.QueryRowContext(r.Context(), `
		SELECT id, title, type, mime, content, document_json, document_version, created_at, updated_at
		FROM notes WHERE id = ? AND is_deleted = 0`, id,
	).Scan(&note.ID, &note.Title, &note.Type, &note.MIME, &note.Content, &documentJSON, &note.DocumentVersion, &note.CreatedAt, &note.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "note_not_found", "Note not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not load note")
		return
	}
	if documentJSON.Valid {
		note.Document = json.RawMessage(documentJSON.String)
	}
	writeJSON(w, http.StatusOK, note)
}

func (s *Server) createNote(w http.ResponseWriter, r *http.Request) {
	var req createNoteRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	var documentJSON any
	var document json.RawMessage
	if len(req.Document) > 0 {
		if req.Content != "" {
			writeError(w, http.StatusBadRequest, "ambiguous_note_content", "Send either content or document, not both")
			return
		}
		validated, projection, err := validateAndProjectDocument(req.Document)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_document", err.Error())
			return
		}
		document = validated
		documentJSON = string(validated)
		req.Content = projection
	}
	if len(req.Content) > maxNoteContentBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "note_content_too_large", "Note content exceeds the 4 MiB limit")
		return
	}
	if req.ParentID != nil && *req.ParentID == "" {
		req.ParentID = nil
	}
	req.Title = strings.TrimSpace(req.Title)
	if req.Title == "" {
		req.Title = "Untitled"
	}
	if req.Type == "" {
		req.Type = "text"
	}
	if len(req.Title) > 500 || len(req.Type) > 40 {
		writeError(w, http.StatusBadRequest, "invalid_note", "Title or type is too long")
		return
	}

	now := time.Now().UTC().Format(time.RFC3339Nano)
	id, err := newID()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "id_error", "Could not generate note ID")
		return
	}
	branchID, err := newID()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "id_error", "Could not generate branch ID")
		return
	}

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not start transaction")
		return
	}
	defer tx.Rollback()

	if req.ParentID != nil && *req.ParentID != "" {
		var active int
		if err := tx.QueryRowContext(r.Context(), `SELECT 1 FROM notes WHERE id = ? AND is_deleted = 0`, *req.ParentID).Scan(&active); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				writeError(w, http.StatusNotFound, "parent_not_found", "Parent note not found")
			} else {
				writeError(w, http.StatusInternalServerError, "database_error", "Could not validate parent note")
			}
			return
		}
	}

	if _, err := tx.ExecContext(r.Context(), `
		INSERT INTO notes(id, title, type, mime, content, document_json, document_version, created_at, updated_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, req.Title, req.Type, defaultMIME(req.Type), req.Content, documentJSON, currentDocumentVersion, now, now); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not create note")
		return
	}
	position, err := nextPosition(r.Context(), tx, req.ParentID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not order note")
		return
	}
	if _, err := tx.ExecContext(r.Context(), `
		INSERT INTO branches(id, parent_id, child_id, position, created_at)
		VALUES(?, ?, ?, ?, ?)`, branchID, nullableParent(req.ParentID), id, position, now); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not add note to tree")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not save note")
		return
	}

	note := Note{ID: id, Title: req.Title, Type: req.Type, MIME: defaultMIME(req.Type), Content: req.Content, Document: document, DocumentVersion: currentDocumentVersion, CreatedAt: now, UpdatedAt: now}
	writeJSON(w, http.StatusCreated, note)
}

func (s *Server) updateNote(w http.ResponseWriter, r *http.Request) {
	var req updateNoteRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	id := r.PathValue("id")
	sets := make([]string, 0, 3)
	args := make([]any, 0, 5)
	updatedTitle := ""
	hasTitle := false
	if req.Title != nil {
		title := strings.TrimSpace(*req.Title)
		if title == "" || len(title) > 500 {
			writeError(w, http.StatusBadRequest, "invalid_title", "Title must contain between 1 and 500 characters")
			return
		}
		sets = append(sets, "title = ?")
		args = append(args, title)
		updatedTitle = title
		hasTitle = true
	}
	if req.Type != nil {
		if *req.Type == "" || len(*req.Type) > 40 {
			writeError(w, http.StatusBadRequest, "invalid_type", "Invalid note type")
			return
		}
		sets = append(sets, "type = ?", "mime = ?")
		args = append(args, *req.Type, defaultMIME(*req.Type))
	}
	if len(req.Document) > 0 {
		if req.Content != nil {
			writeError(w, http.StatusBadRequest, "ambiguous_note_content", "Send either content or document, not both")
			return
		}
		validated, projection, err := validateAndProjectDocument(req.Document)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_document", err.Error())
			return
		}
		sets = append(sets, "content = ?", "document_json = ?", "document_version = ?")
		args = append(args, projection, string(validated), currentDocumentVersion)
	} else if req.Content != nil {
		if len(*req.Content) > maxNoteContentBytes {
			writeError(w, http.StatusRequestEntityTooLarge, "note_content_too_large", "Note content exceeds the 4 MiB limit")
			return
		}
		sets = append(sets, "content = ?", "document_json = NULL", "document_version = ?")
		args = append(args, *req.Content, currentDocumentVersion)
	}
	if len(sets) == 0 {
		writeError(w, http.StatusBadRequest, "empty_update", "No fields supplied for update")
		return
	}
	updatedAt := time.Now().UTC()
	if req.ExpectedUpdatedAt != nil {
		expected := strings.TrimSpace(*req.ExpectedUpdatedAt)
		if expected == "" {
			writeError(w, http.StatusBadRequest, "invalid_version", "expectedUpdatedAt cannot be empty")
			return
		}
		previous, parseErr := time.Parse(time.RFC3339Nano, expected)
		if parseErr != nil {
			writeError(w, http.StatusBadRequest, "invalid_version", "expectedUpdatedAt must be an RFC3339 timestamp")
			return
		}
		if !updatedAt.After(previous) {
			updatedAt = previous.Add(time.Nanosecond)
		}
		*req.ExpectedUpdatedAt = expected
	}

	sets = append(sets, "updated_at = ?")
	args = append(args, updatedAt.Format(time.RFC3339Nano), id)
	query := "UPDATE notes SET " + strings.Join(sets, ", ") + " WHERE id = ? AND is_deleted = 0"
	if req.ExpectedUpdatedAt != nil {
		query += " AND updated_at = ?"
		args = append(args, *req.ExpectedUpdatedAt)
	}

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not start note update transaction")
		return
	}
	defer tx.Rollback()

	result, err := tx.ExecContext(r.Context(), query, args...)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not update note")
		return
	}
	rows, err := result.RowsAffected()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not verify note update")
		return
	}
	if rows == 0 {
		if req.ExpectedUpdatedAt != nil {
			var exists int
			err := tx.QueryRowContext(r.Context(), "SELECT 1 FROM notes WHERE id = ? AND is_deleted = 0", id).Scan(&exists)
			if errors.Is(err, sql.ErrNoRows) {
				writeError(w, http.StatusNotFound, "note_not_found", "Note not found")
			} else if err != nil {
				writeError(w, http.StatusInternalServerError, "database_error", "Could not verify note version")
			} else {
				writeError(w, http.StatusConflict, "note_conflict", "A nota foi alterada em outro lugar. Recarregue a versão mais recente antes de salvar.")
			}
			return
		}
		writeError(w, http.StatusNotFound, "note_not_found", "Note not found")
		return
	}
	if hasTitle {
		if err := s.updateLinksToNote(r.Context(), tx, id, updatedTitle); err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not update links to the renamed note")
			return
		}
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not save note update")
		return
	}
	s.getNote(w, r)
}

func (s *Server) deleteNote(w http.ResponseWriter, r *http.Request) {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	result, err := s.db.ExecContext(r.Context(), `UPDATE notes SET is_deleted = 1, updated_at = ? WHERE id = ? AND is_deleted = 0`, now, r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not delete note")
		return
	}
	rows, err := result.RowsAffected()
	if err != nil || rows == 0 {
		writeError(w, http.StatusNotFound, "note_not_found", "Note not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func nextPosition(ctx context.Context, tx *sql.Tx, parentID *string) (int64, error) {
	var position int64
	if parentID == nil || *parentID == "" {
		err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(position) + 1, 0) FROM branches WHERE parent_id IS NULL`).Scan(&position)
		return position, err
	}
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(position) + 1, 0) FROM branches WHERE parent_id = ?`, *parentID).Scan(&position)
	return position, err
}

func nullableParent(parentID *string) any {
	if parentID == nil || *parentID == "" {
		return nil
	}
	return *parentID
}

func defaultMIME(noteType string) string {
	switch noteType {
	case "code":
		return "text/plain"
	case "file":
		return "application/octet-stream"
	default:
		return "text/plain"
	}
}

type TrashItem struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Type      string `json:"type"`
	DeletedAt string `json:"deletedAt"`
}

func (s *Server) listTrash(w http.ResponseWriter, r *http.Request) {
	page, err := parsePagination(r, defaultPageSize)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_pagination", err.Error())
		return
	}
	var total int64
	if err := s.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM notes WHERE is_deleted = 1`).Scan(&total); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not count deleted notes")
		return
	}
	rows, err := s.db.QueryContext(r.Context(), `
		SELECT id, title, type, updated_at
		FROM notes
		WHERE is_deleted = 1
		ORDER BY updated_at DESC, title COLLATE NOCASE
		LIMIT ? OFFSET ?
	`, page.Limit, page.Offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not list deleted notes")
		return
	}
	defer rows.Close()

	items := make([]TrashItem, 0)
	for rows.Next() {
		var item TrashItem
		if err := rows.Scan(&item.ID, &item.Title, &item.Type, &item.DeletedAt); err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not read deleted notes")
			return
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not finish reading deleted notes")
		return
	}
	writePageHeaders(w, page, total)
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) restoreNote(w http.ResponseWriter, r *http.Request) {
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not start restore transaction")
		return
	}
	defer tx.Rollback()

	noteID := r.PathValue("id")
	now := time.Now().UTC().Format(time.RFC3339Nano)
	result, err := tx.ExecContext(r.Context(), `
		UPDATE notes SET is_deleted = 0, updated_at = ?
		WHERE id = ? AND is_deleted = 1
	`, now, noteID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not restore note")
		return
	}
	rows, err := result.RowsAffected()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not verify restored note")
		return
	}
	if rows == 0 {
		var exists int
		if err := tx.QueryRowContext(r.Context(), `SELECT 1 FROM notes WHERE id = ?`, noteID).Scan(&exists); errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "note_not_found", "Deleted note not found")
		} else if err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not find note")
		} else {
			writeError(w, http.StatusConflict, "note_not_deleted", "Note is not in the trash")
		}
		return
	}

	// Keep existing branches. If every path to the note runs through a deleted
	// ancestor (or it has no branch), create a root location so restoration is
	// immediately visible and the note cannot become unreachable.
	var reachable int
	err = tx.QueryRowContext(r.Context(), `
		WITH RECURSIVE reachable(id) AS (
			SELECT b.child_id
			FROM branches b
			JOIN notes n ON n.id = b.child_id AND n.is_deleted = 0
			WHERE b.parent_id IS NULL
			UNION
			SELECT b.child_id
			FROM branches b
			JOIN reachable p ON p.id = b.parent_id
			JOIN notes n ON n.id = b.child_id AND n.is_deleted = 0
		)
		SELECT EXISTS(SELECT 1 FROM reachable WHERE id = ?)
	`, noteID).Scan(&reachable)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not check restored note visibility")
		return
	}
	if reachable == 0 {
		branchID, err := newID()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "id_error", "Could not generate root location")
			return
		}
		position, err := nextPosition(r.Context(), tx, nil)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not order restored note")
			return
		}
		if _, err := tx.ExecContext(r.Context(), `
			INSERT INTO branches(id, parent_id, child_id, position, created_at)
			VALUES(?, NULL, ?, ?, ?)
		`, branchID, noteID, position, now); err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not make restored note visible")
			return
		}
	}

	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not commit note restoration")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
