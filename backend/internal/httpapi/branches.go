package httpapi

import (
	"database/sql"
	"errors"
	"net/http"
	"time"
)

type createBranchRequest struct {
	ParentID *string `json:"parentId"`
	ChildID  string  `json:"childId"`
}

func (s *Server) createBranch(w http.ResponseWriter, r *http.Request) {
	var req createBranchRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.ChildID == "" {
		writeError(w, http.StatusBadRequest, "invalid_child", "childId is required")
		return
	}
	if req.ParentID != nil && *req.ParentID == "" {
		req.ParentID = nil
	}
	if req.ParentID != nil && *req.ParentID == req.ChildID {
		writeError(w, http.StatusConflict, "cycle", "A note cannot be its own parent")
		return
	}

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not start transaction")
		return
	}
	defer tx.Rollback()

	var childActive int
	if err := tx.QueryRowContext(r.Context(), `SELECT 1 FROM notes WHERE id = ? AND is_deleted = 0`, req.ChildID).Scan(&childActive); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "child_not_found", "Child note not found")
		} else {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not validate child note")
		}
		return
	}

	if req.ParentID != nil {
		var parentActive int
		if err := tx.QueryRowContext(r.Context(), `SELECT 1 FROM notes WHERE id = ? AND is_deleted = 0`, *req.ParentID).Scan(&parentActive); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				writeError(w, http.StatusNotFound, "parent_not_found", "Parent note not found")
			} else {
				writeError(w, http.StatusInternalServerError, "database_error", "Could not validate parent note")
			}
			return
		}
		var createsCycle int
		err := tx.QueryRowContext(r.Context(), `
			WITH RECURSIVE descendants(id) AS (
				SELECT child_id FROM branches WHERE parent_id = ?
				UNION
				SELECT b.child_id FROM branches b JOIN descendants d ON b.parent_id = d.id
			)
			SELECT EXISTS(SELECT 1 FROM descendants WHERE id = ?)
		`, req.ChildID, *req.ParentID).Scan(&createsCycle)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not validate branch")
			return
		}
		if createsCycle != 0 {
			writeError(w, http.StatusConflict, "cycle", "This relationship would create a cycle")
			return
		}
	}

	var existing string
	if req.ParentID == nil {
		err = tx.QueryRowContext(r.Context(), `SELECT id FROM branches WHERE parent_id IS NULL AND child_id = ?`, req.ChildID).Scan(&existing)
	} else {
		err = tx.QueryRowContext(r.Context(), `SELECT id FROM branches WHERE parent_id = ? AND child_id = ?`, *req.ParentID, req.ChildID).Scan(&existing)
	}
	if err == nil {
		writeJSON(w, http.StatusOK, map[string]string{"branchId": existing, "status": "already_exists"})
		return
	}
	if err != sql.ErrNoRows {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not check existing branch")
		return
	}

	branchID, err := newID()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "id_error", "Could not generate branch ID")
		return
	}
	position, err := nextPosition(r.Context(), tx, req.ParentID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not order branch")
		return
	}
	_, err = tx.ExecContext(r.Context(), `INSERT INTO branches(id, parent_id, child_id, position, created_at) VALUES(?, ?, ?, ?, ?)`, branchID, nullableParent(req.ParentID), req.ChildID, position, time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not create branch")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not save branch")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"branchId": branchID, "status": "created"})
}

func (s *Server) deleteBranch(w http.ResponseWriter, r *http.Request) {
	result, err := s.db.ExecContext(r.Context(), `DELETE FROM branches WHERE id = ?`, r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not remove branch")
		return
	}
	rows, err := result.RowsAffected()
	if err != nil || rows == 0 {
		writeError(w, http.StatusNotFound, "branch_not_found", "Branch not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
