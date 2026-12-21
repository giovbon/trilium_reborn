package httpapi

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"testing/fstest"

	"example.com/notes-core/backend/internal/database"
)

func TestNotesBranchesAndCycleProtection(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()

	static := fs.FS(fstestMapFS())
	handler := New(db, static)

	rootA := createTestNote(t, handler, "Alpha", nil)
	rootB := createTestNote(t, handler, "Beta", nil)
	child := createTestNote(t, handler, "Child", &rootA.ID)

	// The same note may be placed under a second parent without duplicating it.
	body, _ := json.Marshal(map[string]any{"parentId": rootB.ID, "childId": child.ID})
	request := httptest.NewRequest(http.MethodPost, "/api/branches", bytes.NewReader(body))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated && response.Code != http.StatusOK {
		t.Fatalf("create second parent status = %d, body = %s", response.Code, response.Body.String())
	}

	// Child -> Alpha would close the existing Alpha -> Child path.
	body, _ = json.Marshal(map[string]any{"parentId": child.ID, "childId": rootA.ID})
	request = httptest.NewRequest(http.MethodPost, "/api/branches", bytes.NewReader(body))
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusConflict {
		t.Fatalf("cycle branch status = %d, want %d; body = %s", response.Code, http.StatusConflict, response.Body.String())
	}
}

func createTestNote(t *testing.T, handler http.Handler, title string, parentID *string) Note {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"title": title, "type": "text", "content": "content for " + title, "parentId": parentID,
	})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/notes", bytes.NewReader(body))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("create note %q status = %d; body = %s", title, response.Code, response.Body.String())
	}
	var note Note
	if err := json.Unmarshal(response.Body.Bytes(), &note); err != nil {
		t.Fatalf("decode created note: %v", err)
	}
	return note
}

// The API integration test does not serve frontend assets, but it supplies an
// empty FS to exercise the same handler construction used by the real app.
func fstestMapFS() fstest.MapFS {
	return fstest.MapFS{}
}


func TestDeleteBranchRemovesOnlyOneLocationAndCompactsOrder(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "delete-branch.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()

	handler := New(db, fstest.MapFS{})
	parentA := createTestNote(t, handler, "Parent A", nil)
	parentB := createTestNote(t, handler, "Parent B", nil)
	child := createTestNote(t, handler, "Shared child", &parentA.ID)
	sibling := createTestNote(t, handler, "Sibling", &parentA.ID)

	body, _ := json.Marshal(map[string]any{"parentId": parentB.ID, "childId": child.ID})
	request := httptest.NewRequest(http.MethodPost, "/api/branches", bytes.NewReader(body))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("create second location status = %d; body = %s", response.Code, response.Body.String())
	}

	var branchID string
	if err := db.QueryRow(`SELECT id FROM branches WHERE parent_id = ? AND child_id = ?`, parentA.ID, child.ID).Scan(&branchID); err != nil {
		t.Fatalf("find branch to remove: %v", err)
	}
	request = httptest.NewRequest(http.MethodDelete, "/api/branches/"+branchID, nil)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusNoContent {
		t.Fatalf("delete branch status = %d; body = %s", response.Code, response.Body.String())
	}

	var remainingLocations int
	if err := db.QueryRow(`SELECT COUNT(*) FROM branches WHERE child_id = ?`, child.ID).Scan(&remainingLocations); err != nil {
		t.Fatalf("count remaining locations: %v", err)
	}
	if remainingLocations != 1 {
		t.Fatalf("remaining locations = %d, want 1", remainingLocations)
	}
	var remainingParent string
	if err := db.QueryRow(`SELECT parent_id FROM branches WHERE child_id = ?`, child.ID).Scan(&remainingParent); err != nil {
		t.Fatalf("load remaining location: %v", err)
	}
	if remainingParent != parentB.ID {
		t.Fatalf("remaining parent = %q, want %q", remainingParent, parentB.ID)
	}

	var siblingPosition int64
	if err := db.QueryRow(`SELECT position FROM branches WHERE parent_id = ? AND child_id = ?`, parentA.ID, sibling.ID).Scan(&siblingPosition); err != nil {
		t.Fatalf("load sibling position: %v", err)
	}
	if siblingPosition != 0 {
		t.Fatalf("sibling position = %d, want 0 after compaction", siblingPosition)
	}

	request = httptest.NewRequest(http.MethodGet, "/api/notes/"+child.ID, nil)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("shared note status after unlink = %d; body = %s", response.Code, response.Body.String())
	}
}

func TestDeleteBranchRejectsLastLocation(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "last-branch.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()

	handler := New(db, fstest.MapFS{})
	note := createTestNote(t, handler, "Keep me reachable", nil)

	var branchID string
	if err := db.QueryRow(`SELECT id FROM branches WHERE child_id = ?`, note.ID).Scan(&branchID); err != nil {
		t.Fatalf("find note branch: %v", err)
	}
	request := httptest.NewRequest(http.MethodDelete, "/api/branches/"+branchID, nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusConflict {
		t.Fatalf("delete last branch status = %d, want %d; body = %s", response.Code, http.StatusConflict, response.Body.String())
	}

	var locations int
	if err := db.QueryRow(`SELECT COUNT(*) FROM branches WHERE child_id = ?`, note.ID).Scan(&locations); err != nil {
		t.Fatalf("count note locations: %v", err)
	}
	if locations != 1 {
		t.Fatalf("locations after rejected unlink = %d, want 1", locations)
	}

	request = httptest.NewRequest(http.MethodGet, "/api/notes/"+note.ID, nil)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("note should remain accessible, got status %d", response.Code)
	}
}


func TestTrashListsOnlyDeletedNotes(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "trash-list.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()

	handler := New(db, fstest.MapFS{})
	active := createTestNote(t, handler, "Active note", nil)
	deleted := createTestNote(t, handler, "Deleted note", nil)

	request := httptest.NewRequest(http.MethodDelete, "/api/notes/"+deleted.ID, nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusNoContent {
		t.Fatalf("delete note status = %d; body = %s", response.Code, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodGet, "/api/trash", nil)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("list trash status = %d; body = %s", response.Code, response.Body.String())
	}
	var items []TrashItem
	if err := json.Unmarshal(response.Body.Bytes(), &items); err != nil {
		t.Fatalf("decode trash: %v", err)
	}
	if len(items) != 1 || items[0].ID != deleted.ID || items[0].Title != "Deleted note" {
		t.Fatalf("trash items = %#v, want only deleted note %q", items, deleted.ID)
	}
	if items[0].DeletedAt == "" {
		t.Fatal("trash item should include its deletion timestamp")
	}
	if items[0].ID == active.ID {
		t.Fatal("active note must not appear in trash")
	}
}

func TestRestoreNotePreservesBranchesAndAddsRootWhenNeeded(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "restore-note.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()

	handler := New(db, fstest.MapFS{})
	parent := createTestNote(t, handler, "Deleted parent", nil)
	child := createTestNote(t, handler, "Restored child", &parent.ID)

	// Both notes are put in the trash; restoring the child first must not leave
	// it hidden under its still-deleted parent.
	for _, id := range []string{parent.ID, child.ID} {
		request := httptest.NewRequest(http.MethodDelete, "/api/notes/"+id, nil)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusNoContent {
			t.Fatalf("delete note %q status = %d; body = %s", id, response.Code, response.Body.String())
		}
	}

	request := httptest.NewRequest(http.MethodPost, "/api/notes/"+child.ID+"/restore", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusNoContent {
		t.Fatalf("restore child status = %d; body = %s", response.Code, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodGet, "/api/tree", nil)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	var roots []TreeItem
	if err := json.Unmarshal(response.Body.Bytes(), &roots); err != nil {
		t.Fatalf("decode root tree: %v", err)
	}
	foundChild := false
	for _, item := range roots {
		if item.NoteID == child.ID {
			foundChild = true
			break
		}
	}
	if !foundChild {
		t.Fatalf("restored child %q should have a visible root location; roots = %#v", child.ID, roots)
	}

	// The original parent relationship remains available for later restoration.
	var originalBranchCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM branches WHERE parent_id = ? AND child_id = ?`, parent.ID, child.ID).Scan(&originalBranchCount); err != nil {
		t.Fatalf("count original branch: %v", err)
	}
	if originalBranchCount != 1 {
		t.Fatalf("original parent relationship count = %d, want 1", originalBranchCount)
	}

	request = httptest.NewRequest(http.MethodGet, "/api/notes/"+child.ID, nil)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	var restored Note
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &restored) != nil {
		t.Fatalf("restored note should be readable: status = %d; body = %s", response.Code, response.Body.String())
	}
	if restored.Content != child.Content || restored.Title != child.Title {
		t.Fatalf("restored note content changed: %#v", restored)
	}
}

func TestRestoreNoteRejectsActiveAndUnknownNotes(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "restore-errors.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()

	handler := New(db, fstest.MapFS{})
	active := createTestNote(t, handler, "Still active", nil)
	request := httptest.NewRequest(http.MethodPost, "/api/notes/"+active.ID+"/restore", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusConflict {
		t.Fatalf("restore active note status = %d, want %d", response.Code, http.StatusConflict)
	}

	request = httptest.NewRequest(http.MethodPost, "/api/notes/does-not-exist/restore", nil)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusNotFound {
		t.Fatalf("restore unknown note status = %d, want %d", response.Code, http.StatusNotFound)
	}
}

func TestUpdateNotePersistsTitleAndContent(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "update-note.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()

	handler := New(db, fstest.MapFS{})
	note := createTestNote(t, handler, "Before", nil)

	body, err := json.Marshal(map[string]string{
		"title":   "After",
		"content": "This content must persist.",
	})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPatch, "/api/notes/"+note.ID, bytes.NewReader(body))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("update status = %d; body = %s", response.Code, response.Body.String())
	}

	var updated Note
	if err := json.Unmarshal(response.Body.Bytes(), &updated); err != nil {
		t.Fatalf("decode updated note: %v", err)
	}
	if updated.Title != "After" || updated.Content != "This content must persist." {
		t.Fatalf("updated note = %#v; title/content were not persisted", updated)
	}

	getRequest := httptest.NewRequest(http.MethodGet, "/api/notes/"+note.ID, nil)
	getResponse := httptest.NewRecorder()
	handler.ServeHTTP(getResponse, getRequest)
	if getResponse.Code != http.StatusOK {
		t.Fatalf("get after update status = %d; body = %s", getResponse.Code, getResponse.Body.String())
	}
	var loaded Note
	if err := json.Unmarshal(getResponse.Body.Bytes(), &loaded); err != nil {
		t.Fatalf("decode loaded note: %v", err)
	}
	if loaded.Title != "After" || loaded.Content != "This content must persist." {
		t.Fatalf("reloaded note = %#v; persisted values differ", loaded)
	}
}



func TestUpdateNoteRejectsStaleVersion(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "note-version.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()

	handler := New(db, fstest.MapFS{})
	note := createTestNote(t, handler, "Original", nil)

	sendUpdate := func(title, content, expected string) *httptest.ResponseRecorder {
		t.Helper()
		body, err := json.Marshal(map[string]string{
			"title": title, "content": content, "expectedUpdatedAt": expected,
		})
		if err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequest(http.MethodPatch, "/api/notes/"+note.ID, bytes.NewReader(body))
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response
	}

	first := sendUpdate("First version", "First content", note.UpdatedAt)
	if first.Code != http.StatusOK {
		t.Fatalf("first update status = %d; body = %s", first.Code, first.Body.String())
	}
	var updated Note
	if err := json.Unmarshal(first.Body.Bytes(), &updated); err != nil {
		t.Fatalf("decode first update: %v", err)
	}
	if updated.UpdatedAt == note.UpdatedAt {
		t.Fatal("successful update must advance updatedAt so stale versions can be detected")
	}

	stale := sendUpdate("Stale overwrite", "This must not replace the first version", note.UpdatedAt)
	if stale.Code != http.StatusConflict {
		t.Fatalf("stale update status = %d, want %d; body = %s", stale.Code, http.StatusConflict, stale.Body.String())
	}

	getRequest := httptest.NewRequest(http.MethodGet, "/api/notes/"+note.ID, nil)
	getResponse := httptest.NewRecorder()
	handler.ServeHTTP(getResponse, getRequest)
	var persisted Note
	if getResponse.Code != http.StatusOK {
		t.Fatalf("get after conflict status = %d; body = %s", getResponse.Code, getResponse.Body.String())
	}
	if err := json.Unmarshal(getResponse.Body.Bytes(), &persisted); err != nil {
		t.Fatalf("decode persisted note: %v", err)
	}
	if persisted.Title != "First version" || persisted.Content != "First content" {
		t.Fatalf("stale update overwrote saved data: %#v", persisted)
	}

	retry := sendUpdate("Resolved version", "Explicitly saved after refreshing the version", updated.UpdatedAt)
	if retry.Code != http.StatusOK {
		t.Fatalf("update using current version status = %d; body = %s", retry.Code, retry.Body.String())
	}
}

func TestUpdateBranchMovesAndReordersWithoutCycles(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "move-branch.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()

	handler := New(db, fstest.MapFS{})
	parentA := createTestNote(t, handler, "Parent A", nil)
	parentB := createTestNote(t, handler, "Parent B", nil)
	child := createTestNote(t, handler, "Child", &parentA.ID)
	createTestNote(t, handler, "Existing child", &parentB.ID)

	var branchID string
	if err := db.QueryRow(
		`SELECT id FROM branches WHERE parent_id = ? AND child_id = ?`,
		parentA.ID, child.ID,
	).Scan(&branchID); err != nil {
		t.Fatalf("find child branch: %v", err)
	}

	body, err := json.Marshal(map[string]any{"parentId": parentB.ID, "position": 0})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPatch, "/api/branches/"+branchID, bytes.NewReader(body))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("move branch status = %d; body = %s", response.Code, response.Body.String())
	}

	var movedParent string
	var movedPosition int64
	if err := db.QueryRow(`SELECT parent_id, position FROM branches WHERE id = ?`, branchID).Scan(&movedParent, &movedPosition); err != nil {
		t.Fatalf("load moved branch: %v", err)
	}
	if movedParent != parentB.ID || movedPosition != 0 {
		t.Fatalf("moved branch parent/position = %q/%d, want %q/0", movedParent, movedPosition, parentB.ID)
	}

	// Moving Parent B under Child would close Parent B -> Child -> Parent B.
	var parentBRootBranch string
	if err := db.QueryRow(
		`SELECT id FROM branches WHERE parent_id IS NULL AND child_id = ?`,
		parentB.ID,
	).Scan(&parentBRootBranch); err != nil {
		t.Fatalf("find root branch for Parent B: %v", err)
	}
	body, _ = json.Marshal(map[string]any{"parentId": child.ID, "position": 0})
	request = httptest.NewRequest(http.MethodPatch, "/api/branches/"+parentBRootBranch, bytes.NewReader(body))
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusConflict {
		t.Fatalf("cycle move status = %d, want %d; body = %s", response.Code, http.StatusConflict, response.Body.String())
	}
}
