package httpapi

import (
	"net/http"
)

type TreeItem struct {
	BranchID       string `json:"branchId"`
	NoteID         string `json:"noteId"`
	Title          string `json:"title"`
	Type           string `json:"type"`
	UpdatedAt      string `json:"updatedAt"`
	HasChildren    bool   `json:"hasChildren"`
	Preview string `json:"preview,omitempty"`
	HasAttachments bool   `json:"hasAttachments"`
}

func (s *Server) tree(w http.ResponseWriter, r *http.Request) {
	page, err := parsePagination(r, defaultPageSize)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_pagination", err.Error())
		return
	}
	parentID := r.URL.Query().Get("parentId")

	countQuery := `
		SELECT COUNT(*)
		FROM branches b
		JOIN notes n ON n.id = b.child_id
		WHERE n.is_deleted = 0 AND b.parent_id IS ?
	`
	var total int64
	if err := s.db.QueryRowContext(r.Context(), countQuery, nullableQueryParent(parentID)).Scan(&total); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not count note tree items")
		return
	}

	query := `
		SELECT b.id, n.id, n.title, n.type, n.updated_at,
		       EXISTS(
                SELECT 1 FROM branches child
                JOIN notes active_child ON active_child.id = child.child_id AND active_child.is_deleted = 0
                WHERE child.parent_id = n.id
            ),
		       EXISTS(SELECT 1 FROM note_attachments a WHERE a.parent_id = n.id),
 CASE WHEN ? THEN substr(n.content,1,500) ELSE '' END
		FROM branches b
		JOIN notes n ON n.id = b.child_id
		WHERE b.parent_id IS ? AND n.is_deleted = 0
		ORDER BY b.position, n.title COLLATE NOCASE
		LIMIT ? OFFSET ?
	`
	rows, err := s.db.QueryContext(r.Context(), query, r.URL.Query().Get("preview") == "1", nullableQueryParent(parentID), page.Limit, page.Offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not load note tree")
		return
	}
	defer rows.Close()

	items := make([]TreeItem, 0)
	for rows.Next() {
		var item TreeItem
		var hasChildren, hasAttachments int
		if err := rows.Scan(&item.BranchID, &item.NoteID, &item.Title, &item.Type, &item.UpdatedAt, &hasChildren, &hasAttachments, &item.Preview); err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not read note tree")
			return
		}
		item.HasChildren = hasChildren != 0
		item.HasAttachments = hasAttachments != 0
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not finish reading note tree")
		return
	}
	writePageHeaders(w, page, total)
	writeJSON(w, http.StatusOK, items)
}

func nullableQueryParent(parentID string) any {
	if parentID == "" {
		return nil
	}
	return parentID
}
