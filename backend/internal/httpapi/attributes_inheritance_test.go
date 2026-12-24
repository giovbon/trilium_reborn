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

func createInheritedTestAttribute(t *testing.T, handler http.Handler, noteID, kind, name, value string, inheritable bool) Attribute {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"kind": kind, "name": name, "value": value, "isInheritable": inheritable,
	})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/notes/"+noteID+"/attributes", bytes.NewReader(body))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("create attribute %q status = %d; body = %s", name, response.Code, response.Body.String())
	}
	var item Attribute
	if err := json.Unmarshal(response.Body.Bytes(), &item); err != nil {
		t.Fatalf("decode attribute %q: %v", name, err)
	}
	return item
}

func getInheritedTestAttributes(t *testing.T, handler http.Handler, noteID, query string) ([]InheritedAttribute, *httptest.ResponseRecorder) {
	t.Helper()
	url := "/api/notes/" + noteID + "/inherited-attributes"
	if query != "" {
		url += "?" + query
	}
	request := httptest.NewRequest(http.MethodGet, url, nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("list inherited attributes status = %d; body = %s", response.Code, response.Body.String())
	}
	var items []InheritedAttribute
	if err := json.Unmarshal(response.Body.Bytes(), &items); err != nil {
		t.Fatalf("decode inherited attributes: %v", err)
	}
	return items, response
}

func TestInheritedAttributesTraverseAllParentsAndDeduplicateCommonAncestor(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "inherited-dag.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()

	handler := New(db, nil)
	root := createTestNote(t, handler, "Root", nil)
	parentA := createTestNote(t, handler, "Parent A", &root.ID)
	parentB := createTestNote(t, handler, "Parent B", &root.ID)
	child := createTestNote(t, handler, "Child", &parentA.ID)

	body, _ := json.Marshal(map[string]any{"parentId": parentB.ID, "childId": child.ID})
	request := httptest.NewRequest(http.MethodPost, "/api/branches", bytes.NewReader(body))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated && response.Code != http.StatusOK {
		t.Fatalf("create second parent status = %d; body = %s", response.Code, response.Body.String())
	}

	rootInherited := createInheritedTestAttribute(t, handler, root.ID, "label", "project", "notes-core", true)
	createInheritedTestAttribute(t, handler, root.ID, "label", "private", "no", false)
	parentAInherited := createInheritedTestAttribute(t, handler, parentA.ID, "label", "area", "backend", true)
	parentBInherited := createInheritedTestAttribute(t, handler, parentB.ID, "label", "related", "architecture", true)
	createInheritedTestAttribute(t, handler, child.ID, "label", "local-only", "yes", true)

	items, response := getInheritedTestAttributes(t, handler, child.ID, "")
	if len(items) != 3 {
		t.Fatalf("inherited attributes count = %d, want 3: %#v", len(items), items)
	}
	if response.Header().Get("X-Total-Count") != "3" {
		t.Fatalf("X-Total-Count = %q, want 3", response.Header().Get("X-Total-Count"))
	}

	gotIDs := make(map[string]int)
	gotSources := make(map[string]string)
	for _, item := range items {
		gotIDs[item.ID]++
		gotSources[item.NoteID] = item.SourceNoteTitle
		if !item.IsInheritable {
			t.Errorf("inherited attribute %q is not marked inheritable", item.Name)
		}
	}
	for _, id := range []string{rootInherited.ID, parentAInherited.ID, parentBInherited.ID} {
		if gotIDs[id] != 1 {
			t.Errorf("attribute %q appeared %d times, want exactly once", id, gotIDs[id])
		}
	}
	if gotIDs[rootInherited.ID] != 1 {
		t.Fatalf("common ancestor attribute was not deduplicated: %#v", gotIDs)
	}
	if gotSources[root.ID] != "Root" || gotSources[parentA.ID] != "Parent A" || gotSources[parentB.ID] != "Parent B" {
		t.Fatalf("source titles = %#v", gotSources)
	}
	for _, item := range items {
		if item.Name == "local-only" || item.Name == "private" {
			t.Fatalf("non-inherited attribute %q leaked into inherited result", item.Name)
		}
	}

	firstPage, pageResponse := getInheritedTestAttributes(t, handler, child.ID, "limit=2&offset=0")
	if len(firstPage) != 2 || pageResponse.Header().Get("X-Has-More") != "true" {
		t.Fatalf("first page length/has-more = %d/%q, want 2/true", len(firstPage), pageResponse.Header().Get("X-Has-More"))
	}
	secondPage, pageResponse := getInheritedTestAttributes(t, handler, child.ID, "limit=2&offset=2")
	if len(secondPage) != 1 || pageResponse.Header().Get("X-Has-More") != "false" {
		t.Fatalf("second page length/has-more = %d/%q, want 1/false", len(secondPage), pageResponse.Header().Get("X-Has-More"))
	}
}

func TestInheritedAttributesDoNotCrossDeletedAncestor(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "inherited-deleted.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()

	handler := New(db, nil)
	root := createTestNote(t, handler, "Root", nil)
	middle := createTestNote(t, handler, "Deleted middle", &root.ID)
	child := createTestNote(t, handler, "Child", &middle.ID)
	createInheritedTestAttribute(t, handler, root.ID, "label", "root-label", "hidden", true)
	createInheritedTestAttribute(t, handler, middle.ID, "label", "middle-label", "deleted", true)

	request := httptest.NewRequest(http.MethodDelete, "/api/notes/"+middle.ID, nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusNoContent {
		t.Fatalf("delete ancestor status = %d; body = %s", response.Code, response.Body.String())
	}

	items, _ := getInheritedTestAttributes(t, handler, child.ID, "")
	if len(items) != 0 {
		t.Fatalf("deleted ancestor still contributed attributes: %#v", items)
	}
}

func TestCreateAttributeDefaultsToLabelAndRejectsRelation(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "labels-only.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()
	handler := New(db, nil)
	note := createTestNote(t, handler, "Labels", nil)

	body, _ := json.Marshal(map[string]any{"name": "status", "value": "draft"})
	request := httptest.NewRequest(http.MethodPost, "/api/notes/"+note.ID+"/attributes", bytes.NewReader(body))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("create attribute without kind status = %d; body = %s", response.Code, response.Body.String())
	}
	var item Attribute
	if err := json.Unmarshal(response.Body.Bytes(), &item); err != nil {
		t.Fatalf("decode attribute: %v", err)
	}
	if item.Kind != "label" {
		t.Fatalf("attribute kind = %q, want label", item.Kind)
	}

	body, _ = json.Marshal(map[string]any{"kind": "relation", "name": "related", "value": "other"})
	request = httptest.NewRequest(http.MethodPost, "/api/notes/"+note.ID+"/attributes", bytes.NewReader(body))
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("create relation attribute status = %d, want 400; body = %s", response.Code, response.Body.String())
	}
}

func TestInheritedAttributesRejectUnknownAndDeletedNotes(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "inherited-not-found.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()

	handler := New(db, nil)
	note := createTestNote(t, handler, "Deleted", nil)
	request := httptest.NewRequest(http.MethodDelete, "/api/notes/"+note.ID, nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	for _, id := range []string{"missing", note.ID} {
		request := httptest.NewRequest(http.MethodGet, "/api/notes/"+id+"/inherited-attributes", nil)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusNotFound {
			t.Errorf("inherited attributes for %q status = %d, want 404", id, response.Code)
		}
	}
}
