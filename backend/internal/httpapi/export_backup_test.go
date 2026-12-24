package httpapi

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"example.com/notes-core/backend/internal/database"
)

func readArchiveEntry(t *testing.T, archive *zip.Reader, name string) []byte {
	t.Helper()
	for _, file := range archive.File {
		if file.Name != name {
			continue
		}
		reader, err := file.Open()
		if err != nil {
			t.Fatalf("open archive entry %q: %v", name, err)
		}
		defer reader.Close()
		content, err := io.ReadAll(reader)
		if err != nil {
			t.Fatalf("read archive entry %q: %v", name, err)
		}
		return content
	}
	t.Fatalf("archive entry %q not found", name)
	return nil
}

func getArchiveForTest(t *testing.T, handler http.Handler, endpoint string) (*zip.Reader, *httptest.ResponseRecorder) {
	t.Helper()
	request := httptest.NewRequest(http.MethodGet, endpoint, nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("GET %s status = %d; body = %s", endpoint, response.Code, response.Body.String())
	}
	if response.Header().Get("Content-Type") != "application/zip" {
		t.Fatalf("GET %s content type = %q, want application/zip", endpoint, response.Header().Get("Content-Type"))
	}
	archive, err := zip.NewReader(bytes.NewReader(response.Body.Bytes()), int64(response.Body.Len()))
	if err != nil {
		t.Fatalf("open ZIP from %s: %v", endpoint, err)
	}
	return archive, response
}

func TestBackupArchiveContainsRestorableDatabaseAndBlobs(t *testing.T) {
	root := t.TempDir()
	dbPath := filepath.Join(root, "notes.db")
	db, err := database.Open(dbPath)
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()

	blobDir := filepath.Join(root, "blobs")
	handler := NewWithBlobDir(db, nil, blobDir)
	note := createTestNote(t, handler, "Backup me", nil)
	content := []byte("backup attachment content")
	uploaded := uploadAttachmentForTest(t, handler, note.ID, "backup.txt", content)
	if uploaded.Code != http.StatusCreated {
		t.Fatalf("upload status = %d; body = %s", uploaded.Code, uploaded.Body.String())
	}
	var attachment Attachment
	if err := json.Unmarshal(uploaded.Body.Bytes(), &attachment); err != nil {
		t.Fatalf("decode attachment: %v", err)
	}

	archive, response := getArchiveForTest(t, handler, "/api/backup")
	if response.Header().Get("Content-Disposition") == "" {
		t.Fatal("backup response must set Content-Disposition")
	}
	manifestBytes := readArchiveEntry(t, archive, "manifest.json")
	var manifest archiveManifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		t.Fatalf("decode backup manifest: %v", err)
	}
	if manifest.Format != "notes-core-backup" || manifest.Version != 1 || manifest.DatabaseFile != "database.sqlite" {
		t.Fatalf("unexpected backup manifest: %#v", manifest)
	}
	if len(manifest.Files) != 2 {
		t.Fatalf("backup manifest file count = %d, want database + one blob", len(manifest.Files))
	}

	databaseBytes := readArchiveEntry(t, archive, "database.sqlite")
	restoredPath := filepath.Join(t.TempDir(), "restored.sqlite")
	if err := os.WriteFile(restoredPath, databaseBytes, 0o600); err != nil {
		t.Fatalf("write restored SQLite snapshot: %v", err)
	}
	restoredDB, err := database.Open(restoredPath)
	if err != nil {
		t.Fatalf("open restored snapshot: %v", err)
	}
	defer restoredDB.Close()

	var restoredTitle string
	if err := restoredDB.QueryRow(`SELECT title FROM notes WHERE id = ?`, note.ID).Scan(&restoredTitle); err != nil {
		t.Fatalf("read note from restored snapshot: %v", err)
	}
	if restoredTitle != "Backup me" {
		t.Fatalf("restored title = %q, want Backup me", restoredTitle)
	}
	var restoredReferences int
	if err := restoredDB.QueryRow(`SELECT COUNT(*) FROM note_attachments WHERE id = ?`, attachment.ID).Scan(&restoredReferences); err != nil {
		t.Fatalf("read attachment reference from restored snapshot: %v", err)
	}
	if restoredReferences != 1 {
		t.Fatalf("restored attachment references = %d, want 1", restoredReferences)
	}

	blobPath := "blobs/" + attachment.SHA256[:2] + "/" + attachment.SHA256
	blobBytes := readArchiveEntry(t, archive, blobPath)
	if !bytes.Equal(blobBytes, content) {
		t.Fatalf("restored blob = %q, want %q", blobBytes, content)
	}
}

func TestPortableExportIncludesTrashHierarchyAttributesAndAttachments(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(filepath.Join(root, "notes.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()

	blobDir := filepath.Join(root, "blobs")
	handler := NewWithBlobDir(db, nil, blobDir)
	parent := createTestNote(t, handler, "Parent", nil)
	child := createTestNote(t, handler, "Deleted child", &parent.ID)
	createInheritedTestAttribute(t, handler, parent.ID, "label", "project", "export", true)

	uploaded := uploadAttachmentForTest(t, handler, child.ID, "data.txt", []byte("portable data"))
	if uploaded.Code != http.StatusCreated {
		t.Fatalf("upload status = %d; body = %s", uploaded.Code, uploaded.Body.String())
	}
	var attachment Attachment
	if err := json.Unmarshal(uploaded.Body.Bytes(), &attachment); err != nil {
		t.Fatalf("decode attachment: %v", err)
	}

	deleteRequest := httptest.NewRequest(http.MethodDelete, "/api/notes/"+child.ID, nil)
	deleteResponse := httptest.NewRecorder()
	handler.ServeHTTP(deleteResponse, deleteRequest)
	if deleteResponse.Code != http.StatusNoContent {
		t.Fatalf("soft-delete note status = %d; body = %s", deleteResponse.Code, deleteResponse.Body.String())
	}

	archive, _ := getArchiveForTest(t, handler, "/api/export")
	manifestBytes := readArchiveEntry(t, archive, "manifest.json")
	var manifest archiveManifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		t.Fatalf("decode export manifest: %v", err)
	}
	if manifest.Format != "notes-core-export" || manifest.Version != 1 || manifest.DataFile != "export.json" {
		t.Fatalf("unexpected export manifest: %#v", manifest)
	}

	exportBytes := readArchiveEntry(t, archive, "export.json")
	var exported portableExport
	if err := json.Unmarshal(exportBytes, &exported); err != nil {
		t.Fatalf("decode portable export: %v", err)
	}
	if exported.Format != "notes-core-export" || exported.Version != 1 {
		t.Fatalf("unexpected portable export header: %#v", exported)
	}

	noteByID := make(map[string]portableNote)
	for _, note := range exported.Notes {
		noteByID[note.ID] = note
	}
	if len(noteByID) != 2 {
		t.Fatalf("exported notes = %d, want 2", len(noteByID))
	}
	if noteByID[child.ID].Title != "Deleted child" || !noteByID[child.ID].IsDeleted {
		t.Fatalf("deleted note was not preserved in export: %#v", noteByID[child.ID])
	}

	foundParentEdge := false
	for _, branch := range exported.Branches {
		if branch.ParentID != nil && *branch.ParentID == parent.ID && branch.ChildID == child.ID {
			foundParentEdge = true
		}
	}
	if !foundParentEdge {
		t.Fatal("export did not preserve the parent-child branch")
	}
	if len(exported.Attributes) != 1 || exported.Attributes[0].Name != "project" || !exported.Attributes[0].IsInheritable {
		t.Fatalf("exported attributes = %#v", exported.Attributes)
	}
	if len(exported.Attachments) != 1 || exported.Attachments[0].ID != attachment.ID {
		t.Fatalf("exported attachments = %#v", exported.Attachments)
	}
	if len(exported.Blobs) != 1 || exported.Blobs[0].SHA256 != attachment.SHA256 {
		t.Fatalf("exported blob metadata = %#v", exported.Blobs)
	}

	blobPath := "blobs/" + attachment.SHA256[:2] + "/" + attachment.SHA256
	if got := readArchiveEntry(t, archive, blobPath); string(got) != "portable data" {
		t.Fatalf("exported blob data = %q", got)
	}
}

func TestArchiveFailsWhenReferencedBlobIsMissing(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(filepath.Join(root, "notes.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()

	blobDir := filepath.Join(root, "blobs")
	handler := NewWithBlobDir(db, nil, blobDir)
	note := createTestNote(t, handler, "Missing blob", nil)
	uploaded := uploadAttachmentForTest(t, handler, note.ID, "missing.bin", []byte("content"))
	if uploaded.Code != http.StatusCreated {
		t.Fatalf("upload status = %d; body = %s", uploaded.Code, uploaded.Body.String())
	}
	var attachment Attachment
	if err := json.Unmarshal(uploaded.Body.Bytes(), &attachment); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(blobStoragePath(blobDir, attachment.SHA256)); err != nil {
		t.Fatalf("remove blob for test: %v", err)
	}

	request := httptest.NewRequest(http.MethodGet, "/api/backup", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("backup with missing blob status = %d, want 500; body = %s", response.Code, response.Body.String())
	}
	if !bytes.Contains(response.Body.Bytes(), []byte("archive_failed")) {
		t.Fatalf("missing blob response does not explain archive failure: %s", response.Body.String())
	}
}
