package httpapi

import (
	"net/http"
	"strings"
)

type SearchResult struct {
	NoteID    string `json:"noteId"`
	Title     string `json:"title"`
	Type      string `json:"type"`
	UpdatedAt string `json:"updatedAt"`
	Snippet   string `json:"snippet"`
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if query == "" {
		writeJSON(w, http.StatusOK, []SearchResult{})
		return
	}
	match := ftsMatchQuery(query)
	if match == "" {
		writeJSON(w, http.StatusOK, []SearchResult{})
		return
	}
	rows, err := s.db.QueryContext(r.Context(), `
		SELECT n.id, n.title, n.type, n.updated_at,
		       snippet(notes_fts, 2, '<mark>', '</mark>', ' … ', 16)
		FROM notes_fts
		JOIN notes n ON n.id = notes_fts.note_id
		WHERE notes_fts MATCH ? AND n.is_deleted = 0
		ORDER BY rank
		LIMIT 50`, match)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_search", "Search query could not be parsed")
		return
	}
	defer rows.Close()
	results := make([]SearchResult, 0)
	for rows.Next() {
		var item SearchResult
		if err := rows.Scan(&item.NoteID, &item.Title, &item.Type, &item.UpdatedAt, &item.Snippet); err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not read search results")
			return
		}
		results = append(results, item)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not finish search")
		return
	}
	writeJSON(w, http.StatusOK, results)
}

// Quote each whitespace-separated token so ordinary user text is treated as
// terms, not as raw FTS5 syntax. Terms are ANDed to keep initial semantics simple.
func ftsMatchQuery(query string) string {
	terms := strings.Fields(query)
	quoted := make([]string, 0, len(terms))
	for _, term := range terms {
		term = strings.ReplaceAll(term, `"`, `""`)
		if term != "" {
			quoted = append(quoted, `"`+term+`"`)
		}
	}
	return strings.Join(quoted, " AND ")
}
