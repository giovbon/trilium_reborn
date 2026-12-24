package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing/fstest"

	"path/filepath"
	"testing"

	"example.com/notes-core/backend/internal/database"
)

func TestSuggestNotesFiltersByTitleAndPrefersPrefix(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "suggest.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()
	handler := New(db, fstest.MapFS{})
	createTestNote(t, handler, "Receitas de bolo", nil)
	createTestNote(t, handler, "Bolo de cenoura", nil)
	createTestNote(t, handler, "Outra nota", nil)

	request := httptest.NewRequest(http.MethodGet, "/api/notes/suggest?q=bolo", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("suggest status = %d; body = %s", response.Code, response.Body.String())
	}
	var items []NoteSuggestion
	if err := json.Unmarshal(response.Body.Bytes(), &items); err != nil {
		t.Fatalf("decode suggestions: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("suggestions = %#v, want two matching notes", items)
	}
	if items[0].Title != "Bolo de cenoura" {
		t.Fatalf("first suggestion = %q, want prefix match first", items[0].Title)
	}

	// Empty query lists notes so completion opens with a useful starting list.
	request = httptest.NewRequest(http.MethodGet, "/api/notes/suggest", nil)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("empty suggest status = %d; body = %s", response.Code, response.Body.String())
	}
	var all []NoteSuggestion
	if err := json.Unmarshal(response.Body.Bytes(), &all); err != nil {
		t.Fatalf("decode empty suggestions: %v", err)
	}
	if len(all) != 3 {
		t.Fatalf("empty query suggestions = %d, want 3", len(all))
	}
}

func TestSuggestNotesEscapesWildcardsAndValidatesLimit(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "suggest-wildcards.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()
	handler := New(db, fstest.MapFS{})
	createTestNote(t, handler, "100% pronto", nil)
	createTestNote(t, handler, "Outra coisa", nil)

	request := httptest.NewRequest(http.MethodGet, "/api/notes/suggest?q="+"%25", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("wildcard suggest status = %d; body = %s", response.Code, response.Body.String())
	}
	var items []NoteSuggestion
	if err := json.Unmarshal(response.Body.Bytes(), &items); err != nil {
		t.Fatalf("decode suggestions: %v", err)
	}
	if len(items) != 1 || items[0].Title != "100% pronto" {
		t.Fatalf("literal %% suggestions = %#v, want only the matching note", items)
	}

	request = httptest.NewRequest(http.MethodGet, "/api/notes/suggest?limit=0", nil)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("invalid limit status = %d, want 400", response.Code)
	}
}
