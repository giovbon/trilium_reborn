package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"example.com/notes-core/backend/internal/database"
)

func doJSONRequest(t *testing.T, handler http.Handler, method, path string, payload any) *httptest.ResponseRecorder {
	t.Helper()
	var body []byte
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("encode request payload: %v", err)
		}
		body = encoded
	}
	request := httptest.NewRequest(method, path, bytes.NewReader(body))
	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func TestTreeReportsTypesChildrenAndAttachments(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(filepath.Join(root, "tree.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()
	handler := NewWithBlobDir(db, nil, filepath.Join(root, "blobs"))

	parent := createTestNote(t, handler, "Parent", nil)
	response := doJSONRequest(t, handler, http.MethodPost, "/api/notes", map[string]any{
		"title": "Child", "type": "text", "parentId": parent.ID,
	})
	if response.Code != http.StatusCreated {
		t.Fatalf("create child status = %d; body = %s", response.Code, response.Body.String())
	}
	response = doJSONRequest(t, handler, http.MethodPost, "/api/notes", map[string]any{
		"title": "Snippet", "type": "code", "content": "fmt.Println(1)",
	})
	if response.Code != http.StatusCreated {
		t.Fatalf("create code note status = %d; body = %s", response.Code, response.Body.String())
	}
	withAttachment := createTestNote(t, handler, "With attachment", nil)
	upload := uploadAttachmentForTest(t, handler, withAttachment.ID, "notes.txt", []byte("attachment"))
	if upload.Code != http.StatusCreated {
		t.Fatalf("upload attachment status = %d; body = %s", upload.Code, upload.Body.String())
	}

	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/tree", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("tree status = %d; body = %s", response.Code, response.Body.String())
	}
	var items []TreeItem
	if err := json.Unmarshal(response.Body.Bytes(), &items); err != nil {
		t.Fatalf("decode tree: %v", err)
	}
	byID := make(map[string]TreeItem, len(items))
	for _, item := range items {
		byID[item.NoteID] = item
	}
	if item := byID[parent.ID]; !item.HasChildren || item.HasAttachments {
		t.Fatalf("parent tree item = %#v, want children without attachments", item)
	}
	if item := byID[withAttachment.ID]; !item.HasAttachments || item.HasChildren {
		t.Fatalf("attachment tree item = %#v, want attachments without children", item)
	}
	var codeItem *TreeItem
	for _, item := range items {
		if item.Title == "Snippet" {
			item := item
			codeItem = &item
		}
	}
	if codeItem == nil || codeItem.Type != "code" {
		t.Fatalf("code tree item = %#v, want type code", codeItem)
	}

	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/tree?parentId="+parent.ID, nil))
	if response.Code != http.StatusOK {
		t.Fatalf("children tree status = %d; body = %s", response.Code, response.Body.String())
	}
	var children []TreeItem
	if err := json.Unmarshal(response.Body.Bytes(), &children); err != nil {
		t.Fatalf("decode children: %v", err)
	}
	if len(children) != 1 || children[0].Title != "Child" {
		t.Fatalf("children = %#v, want only Child", children)
	}
}

func TestSuggestNotesReflectsTitleUpdatesAndHidesTrash(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "suggest-updates.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()
	handler := New(db, nil)

	project := createTestNote(t, handler, "Alpha Project", nil)
	trashed := createTestNote(t, handler, "Alpha Archive", nil)
	createTestNote(t, handler, "Beta", nil)
	response := doJSONRequest(t, handler, http.MethodDelete, "/api/notes/"+trashed.ID, nil)
	if response.Code != http.StatusNoContent {
		t.Fatalf("delete note status = %d; body = %s", response.Code, response.Body.String())
	}
	response = doJSONRequest(t, handler, http.MethodPatch, "/api/notes/"+project.ID, map[string]any{
		"title":             "Renamed Alpha",
		"expectedUpdatedAt": project.UpdatedAt,
	})
	if response.Code != http.StatusOK {
		t.Fatalf("update note status = %d; body = %s", response.Code, response.Body.String())
	}

	suggest := func(query string) []NoteSuggestion {
		t.Helper()
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/notes/suggest?q="+query, nil))
		if response.Code != http.StatusOK {
			t.Fatalf("suggest %q status = %d; body = %s", query, response.Code, response.Body.String())
		}
		var items []NoteSuggestion
		if err := json.Unmarshal(response.Body.Bytes(), &items); err != nil {
			t.Fatalf("decode suggestions: %v", err)
		}
		return items
	}

	if items := suggest("alpha"); len(items) != 1 || items[0].Title != "Renamed Alpha" {
		t.Fatalf("suggest alpha = %#v, want only the renamed active note", items)
	}
	if items := suggest("project"); len(items) != 0 {
		t.Fatalf("suggest old title = %#v, want none", items)
	}
	if items := suggest(""); len(items) != 2 {
		t.Fatalf("empty suggest = %#v, want the two active notes", items)
	}
}
