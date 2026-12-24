package httpapi

import (
	"net/http"
	"strings"
)

const noteSuggestionLimit = 12

type NoteSuggestion struct {
	NoteID string `json:"noteId"`
	Title  string `json:"title"`
	Type   string `json:"type"`
}

// suggestNotes powers wiki-link completion. It matches note titles by
// case-insensitive substring, preferring prefix matches, so typing after "[["
// narrows the list as the user writes.
func (s *Server) suggestNotes(w http.ResponseWriter, r *http.Request) {
	page, err := parsePagination(r, noteSuggestionLimit)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_pagination", err.Error())
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(query) > maxSearchQueryBytes {
		writeError(w, http.StatusBadRequest, "search_query_too_long", "Search query must be 256 bytes or fewer")
		return
	}
	escaped := escapeLike(strings.ToLower(query))
	contains := "%" + escaped + "%"
	prefix := escaped + "%"

	var total int64
	if err := s.db.QueryRowContext(r.Context(), `
		SELECT COUNT(*) FROM notes
		WHERE is_deleted = 0 AND LOWER(title) LIKE ? ESCAPE '\'
	`, contains).Scan(&total); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not count note suggestions")
		return
	}

	rows, err := s.db.QueryContext(r.Context(), `
		SELECT id, title, type FROM notes
		WHERE is_deleted = 0 AND LOWER(title) LIKE ? ESCAPE '\'
		ORDER BY
			CASE WHEN LOWER(title) LIKE ? ESCAPE '\' THEN 0 ELSE 1 END,
			LENGTH(title),
			LOWER(title) COLLATE NOCASE,
			updated_at DESC
		LIMIT ? OFFSET ?
	`, contains, prefix, page.Limit, page.Offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not load note suggestions")
		return
	}
	defer rows.Close()
	items := make([]NoteSuggestion, 0)
	for rows.Next() {
		var item NoteSuggestion
		if err := rows.Scan(&item.NoteID, &item.Title, &item.Type); err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not read note suggestions")
			return
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not finish note suggestions")
		return
	}
	writePageHeaders(w, page, total)
	writeJSON(w, http.StatusOK, items)
}

func escapeLike(value string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(value)
}
