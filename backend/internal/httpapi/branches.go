package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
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
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not start transaction")
		return
	}
	defer tx.Rollback()

	branchID := r.PathValue("id")
	var childID string
	var parent sql.NullString
	if err := tx.QueryRowContext(r.Context(), `
		SELECT child_id, parent_id FROM branches WHERE id = ?
	`, branchID).Scan(&childID, &parent); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "branch_not_found", "Branch not found")
		} else {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not load branch")
		}
		return
	}

	var locations int
	if err := tx.QueryRowContext(r.Context(), `
		SELECT COUNT(*) FROM branches WHERE child_id = ?
	`, childID).Scan(&locations); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not count note locations")
		return
	}
	if locations <= 1 {
		writeError(w, http.StatusConflict, "last_branch", "Esta é a última localização da nota. Exclua a nota para removê-la da árvore.")
		return
	}

	if _, err := tx.ExecContext(r.Context(), `DELETE FROM branches WHERE id = ?`, branchID); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not remove branch")
		return
	}
	var parentID *string
	if parent.Valid {
		value := parent.String
		parentID = &value
	}
	if err := compactBranchPositions(r.Context(), tx, parentID); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not reorder remaining branches")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not save branch removal")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}


// updateBranchRequest moves a branch to another parent and/or changes its
// zero-based position among that parent's children. parentId is required;
// JSON null means the notebook root.
type updateBranchRequest struct {
	ParentID json.RawMessage `json:"parentId"`
	Position *int64          `json:"position"`
}

func (s *Server) updateBranch(w http.ResponseWriter, r *http.Request) {
	var req updateBranchRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if len(req.ParentID) == 0 {
		writeError(w, http.StatusBadRequest, "missing_parent", "parentId is required; use null for the root")
		return
	}

	var newParentID *string
	if string(req.ParentID) != "null" {
		var value string
		if err := json.Unmarshal(req.ParentID, &value); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_parent", "parentId must be a string or null")
			return
		}
		if value != "" {
			newParentID = &value
		}
	}
	if req.Position != nil && *req.Position < 0 {
		writeError(w, http.StatusBadRequest, "invalid_position", "position must be zero or greater")
		return
	}

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not start transaction")
		return
	}
	defer tx.Rollback()

	branchID := r.PathValue("id")
	var childID string
	var oldParent sql.NullString
	if err := tx.QueryRowContext(r.Context(), `
		SELECT child_id, parent_id FROM branches WHERE id = ?
	`, branchID).Scan(&childID, &oldParent); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "branch_not_found", "Branch not found")
		} else {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not load branch")
		}
		return
	}
	var oldParentID *string
	if oldParent.Valid {
		value := oldParent.String
		oldParentID = &value
	}

	if newParentID != nil {
		if *newParentID == childID {
			writeError(w, http.StatusConflict, "cycle", "A note cannot be its own parent")
			return
		}
		var active int
		if err := tx.QueryRowContext(r.Context(), `
			SELECT 1 FROM notes WHERE id = ? AND is_deleted = 0
		`, *newParentID).Scan(&active); err != nil {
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
		`, childID, *newParentID).Scan(&createsCycle)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not validate branch")
			return
		}
		if createsCycle != 0 {
			writeError(w, http.StatusConflict, "cycle", "This relationship would create a cycle")
			return
		}
	}

	if _, err := tx.ExecContext(r.Context(), `
		UPDATE branches SET parent_id = ? WHERE id = ?
	`, nullableParent(newParentID), branchID); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not move branch")
		return
	}

	if !sameNullableID(oldParentID, newParentID) {
		if err := compactBranchPositions(r.Context(), tx, oldParentID); err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not reorder previous siblings")
			return
		}
	}
	if err := placeBranchAt(r.Context(), tx, newParentID, branchID, req.Position); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not order branch")
		return
	}

	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not save branch")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"branchId": branchID, "parentId": newParentID, "status": "updated"})
}

func sameNullableID(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func compactBranchPositions(ctx context.Context, tx *sql.Tx, parentID *string) error {
	rows, err := tx.QueryContext(ctx, `
		SELECT id FROM branches WHERE parent_id IS ? ORDER BY position, id
	`, nullableParent(parentID))
	if err != nil {
		return err
	}
	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for position, id := range ids {
		if _, err := tx.ExecContext(ctx, `UPDATE branches SET position = ? WHERE id = ?`, position, id); err != nil {
			return err
		}
	}
	return nil
}

func placeBranchAt(ctx context.Context, tx *sql.Tx, parentID *string, movingBranchID string, requested *int64) error {
	rows, err := tx.QueryContext(ctx, `
		SELECT id FROM branches
		WHERE parent_id IS ? AND id <> ?
		ORDER BY position, id
	`, nullableParent(parentID), movingBranchID)
	if err != nil {
		return err
	}
	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}

	position := int64(len(ids))
	if requested != nil {
		position = *requested
		if position > int64(len(ids)) {
			position = int64(len(ids))
		}
	}
	ordered := make([]string, 0, len(ids)+1)
	ordered = append(ordered, ids[:position]...)
	ordered = append(ordered, movingBranchID)
	ordered = append(ordered, ids[position:]...)
	for index, id := range ordered {
		if _, err := tx.ExecContext(ctx, `UPDATE branches SET position = ? WHERE id = ?`, index, id); err != nil {
			return err
		}
	}
	return nil
}
