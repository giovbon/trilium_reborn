package httpapi

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"
)

type Attribute struct {
	ID            string `json:"id"`
	NoteID        string `json:"noteId"`
	Kind          string `json:"kind"`
	Name          string `json:"name"`
	Value         string `json:"value"`
	IsInheritable bool   `json:"isInheritable"`
	Position      int64  `json:"position"`
	CreatedAt     string `json:"createdAt"`
	UpdatedAt     string `json:"updatedAt"`
}

type createAttributeRequest struct {
	Kind          string `json:"kind"`
	Name          string `json:"name"`
	Value         string `json:"value"`
	IsInheritable bool   `json:"isInheritable"`
}

func (s *Server) listAttributes(w http.ResponseWriter, r *http.Request) {
	page, err := parsePagination(r, defaultPageSize)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_pagination", err.Error())
		return
	}
	noteID := r.PathValue("id")
	var total int64
	if err := s.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM attributes WHERE note_id = ?`, noteID).Scan(&total); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not count attributes")
		return
	}
	rows, err := s.db.QueryContext(r.Context(), `
		SELECT id, note_id, kind, name, value, is_inheritable, position, created_at, updated_at
		FROM attributes
		WHERE note_id = ?
		ORDER BY position, name
		LIMIT ? OFFSET ?
	`, noteID, page.Limit, page.Offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not load attributes")
		return
	}
	defer rows.Close()
	items := make([]Attribute, 0)
	for rows.Next() {
		var item Attribute
		var inheritable int
		if err := rows.Scan(&item.ID, &item.NoteID, &item.Kind, &item.Name, &item.Value, &inheritable, &item.Position, &item.CreatedAt, &item.UpdatedAt); err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not read attributes")
			return
		}
		item.IsInheritable = inheritable != 0
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not finish reading attributes")
		return
	}
	writePageHeaders(w, page, total)
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) createAttribute(w http.ResponseWriter, r *http.Request) {
	var req createAttributeRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	req.Kind = strings.TrimSpace(req.Kind)
	req.Name = strings.TrimSpace(req.Name)
	if (req.Kind != "label" && req.Kind != "relation") || req.Name == "" || len(req.Name) > 200 || len(req.Value) > 4000 {
		writeError(w, http.StatusBadRequest, "invalid_attribute", "Attribute kind, name or value is invalid")
		return
	}
	noteID := r.PathValue("id")
	var exists int
	if err := s.db.QueryRowContext(r.Context(), `SELECT 1 FROM notes WHERE id = ? AND is_deleted = 0`, noteID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "note_not_found", "Note not found")
		} else {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not validate note")
		}
		return
	}
	id, err := newID()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "id_error", "Could not generate attribute ID")
		return
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err = s.db.ExecContext(r.Context(), `
		INSERT INTO attributes(id, note_id, kind, name, value, is_inheritable, position, created_at, updated_at)
		VALUES(?, ?, ?, ?, ?, ?, COALESCE((SELECT MAX(position) + 1 FROM attributes WHERE note_id = ?), 0), ?, ?)`,
		id, noteID, req.Kind, req.Name, req.Value, boolInt(req.IsInheritable), noteID, now, now)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not create attribute")
		return
	}
	writeJSON(w, http.StatusCreated, Attribute{ID: id, NoteID: noteID, Kind: req.Kind, Name: req.Name, Value: req.Value, IsInheritable: req.IsInheritable, CreatedAt: now, UpdatedAt: now})
}

func (s *Server) deleteAttribute(w http.ResponseWriter, r *http.Request) {
	result, err := s.db.ExecContext(r.Context(), `DELETE FROM attributes WHERE id = ?`, r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not delete attribute")
		return
	}
	rows, err := result.RowsAffected()
	if err != nil || rows == 0 {
		writeError(w, http.StatusNotFound, "attribute_not_found", "Attribute not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}
