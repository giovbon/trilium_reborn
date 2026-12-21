package httpapi

import (
	"database/sql"
	"net/http"
)

type TreeItem struct {
	BranchID    string `json:"branchId"`
	NoteID      string `json:"noteId"`
	Title       string `json:"title"`
	Type        string `json:"type"`
	UpdatedAt   string `json:"updatedAt"`
	HasChildren bool   `json:"hasChildren"`
}

func (s *Server) tree(w http.ResponseWriter, r *http.Request) {
	parentID := r.URL.Query().Get("parentId")
	var rows *sql.Rows
	var err error
	query := `
		SELECT b.id, n.id, n.title, n.type, n.updated_at,
		       EXISTS(
                SELECT 1 FROM branches child
                JOIN notes active_child ON active_child.id = child.child_id AND active_child.is_deleted = 0
                WHERE child.parent_id = n.id
            )
		FROM branches b
		JOIN notes n ON n.id = b.child_id
		WHERE b.parent_id IS NULL AND n.is_deleted = 0
		ORDER BY b.position, n.title COLLATE NOCASE`
	if parentID != "" {
		query = `
			SELECT b.id, n.id, n.title, n.type, n.updated_at,
			       EXISTS(
                SELECT 1 FROM branches child
                JOIN notes active_child ON active_child.id = child.child_id AND active_child.is_deleted = 0
                WHERE child.parent_id = n.id
            )
			FROM branches b
			JOIN notes n ON n.id = b.child_id
			WHERE b.parent_id = ? AND n.is_deleted = 0
			ORDER BY b.position, n.title COLLATE NOCASE`
		rows, err = s.db.QueryContext(r.Context(), query, parentID)
	} else {
		rows, err = s.db.QueryContext(r.Context(), query)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not load note tree")
		return
	}
	defer rows.Close()

	items := make([]TreeItem, 0)
	for rows.Next() {
		var item TreeItem
		var hasChildren int
		if err := rows.Scan(&item.BranchID, &item.NoteID, &item.Title, &item.Type, &item.UpdatedAt, &hasChildren); err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not read note tree")
			return
		}
		item.HasChildren = hasChildren != 0
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not finish reading note tree")
		return
	}
	writeJSON(w, http.StatusOK, items)
}
