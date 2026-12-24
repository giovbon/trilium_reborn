package httpapi

import "net/http"

// Derive backlinks from saved documents to avoid a stale secondary index.
func (s *Server) backlinks(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !validNoteID(id) {
		writeError(w, http.StatusBadRequest, "invalid_note_id", "Invalid note ID")
		return
	}
	page, err := parsePagination(r, searchPageSize)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_pagination", err.Error())
		return
	}
	const filter = ` FROM notes n WHERE n.is_deleted = 0 AND n.id <> ? AND n.document_json IS NOT NULL
 AND EXISTS (SELECT 1 FROM json_tree(n.document_json) j
 WHERE j.type = 'object' AND json_extract(CASE WHEN j.type = 'object' THEN j.value ELSE '{}' END, '$.type') = 'internalLink'
 AND json_extract(CASE WHEN j.type = 'object' THEN j.value ELSE '{}' END, '$.attrs.noteId') = ?) `
	var total int64
	if err := s.db.QueryRowContext(r.Context(), "SELECT COUNT(*)"+filter, id, id).Scan(&total); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not count backlinks")
		return
	}
	rows, err := s.db.QueryContext(r.Context(), "SELECT n.id, n.title, n.type, n.updated_at"+filter+" ORDER BY n.title COLLATE NOCASE, n.id LIMIT ? OFFSET ?", id, id, page.Limit, page.Offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not load backlinks")
		return
	}
	defer rows.Close()
	results := make([]SearchResult, 0)
	for rows.Next() {
		var item SearchResult
		if err := rows.Scan(&item.NoteID, &item.Title, &item.Type, &item.UpdatedAt); err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not read backlinks")
			return
		}
		results = append(results, item)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not finish backlinks")
		return
	}
	writePageHeaders(w, page, total)
	writeJSON(w, http.StatusOK, results)
}
