package httpapi

import (
	"encoding/json"
	"example.com/notes-core/backend/internal/database"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func TestInternalLinksAndBacklinks(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "links.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	h := New(db, fstest.MapFS{})
	call := func(method, path, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		if w.Code != status {
			t.Fatalf("%s %s: status %d, body %s", method, path, w.Code, w.Body.String())
		}
		return w
	}
	create := func(body string) Note {
		t.Helper()
		w := call("POST", "/api/notes", body, http.StatusCreated)
		var n Note
		if err := json.Unmarshal(w.Body.Bytes(), &n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	target := create(`{"title":"Target","type":"text"}`)
	doc := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"link","marks":[{"type":"internalLink","attrs":{"noteId":"` + target.ID + `"}}]},{"type":"text","text":" again","marks":[{"type":"internalLink","attrs":{"noteId":"` + target.ID + `"}}]}]}]}`
	source := create(`{"title":"Source","type":"text","document":` + doc + `}`)
	w := call("GET", "/api/notes/"+target.ID+"/backlinks", "", http.StatusOK)
	var results []SearchResult
	if err := json.Unmarshal(w.Body.Bytes(), &results); err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].NoteID != source.ID {
		t.Fatalf("backlinks: %#v", results)
	}
	call("PATCH", "/api/notes/"+source.ID, `{"content":"no links"}`, http.StatusOK)
	w = call("GET", "/api/notes/"+target.ID+"/backlinks", "", http.StatusOK)
	if strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatalf("stale backlinks: %s", w.Body.String())
	}
	call("POST", "/api/notes", `{"document":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"bad","marks":[{"type":"internalLink","attrs":{"noteId":"javascript:bad"}}]}]}]}}`, http.StatusBadRequest)
	call("GET", "/api/notes/invalid/backlinks", "", http.StatusBadRequest)
}
