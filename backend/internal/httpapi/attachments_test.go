package httpapi

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"example.com/notes-core/backend/internal/database"
)

func uploadAttachmentForTest(t *testing.T, handler http.Handler, noteID, fileName string, content []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", fileName)
	if err != nil { t.Fatalf("create multipart file: %v", err) }
	if _, err := part.Write(content); err != nil { t.Fatalf("write multipart file: %v", err) }
	if err := writer.Close(); err != nil { t.Fatalf("close multipart writer: %v", err) }
	request := httptest.NewRequest(http.MethodPost, "/api/notes/"+noteID+"/attachments", &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func TestAttachmentUploadDownloadDeduplicationAndReferenceCleanup(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(filepath.Join(root, "notes.db"))
	if err != nil { t.Fatalf("open database: %v", err) }
	defer db.Close()
	blobDir := filepath.Join(root, "blobs")
	handler := NewWithBlobDir(db, nil, blobDir)
	firstNote := createTestNote(t, handler, "First", nil)
	secondNote := createTestNote(t, handler, "Second", nil)
	content := []byte("same content stored once\n")

	firstResponse := uploadAttachmentForTest(t, handler, firstNote.ID, "../reports/summary.txt", content)
	if firstResponse.Code != http.StatusCreated { t.Fatalf("first upload status = %d; body = %s", firstResponse.Code, firstResponse.Body.String()) }
	var first Attachment
	if err := json.Unmarshal(firstResponse.Body.Bytes(), &first); err != nil { t.Fatalf("decode first attachment: %v", err) }
	if first.FileName != "summary.txt" { t.Fatalf("sanitized filename = %q, want summary.txt", first.FileName) }

	secondResponse := uploadAttachmentForTest(t, handler, secondNote.ID, "copy.txt", content)
	if secondResponse.Code != http.StatusCreated { t.Fatalf("second upload status = %d; body = %s", secondResponse.Code, secondResponse.Body.String()) }
	var second Attachment
	if err := json.Unmarshal(secondResponse.Body.Bytes(), &second); err != nil { t.Fatalf("decode second attachment: %v", err) }
	expectedHash := sha256.Sum256(content)
	if first.SHA256 != hex.EncodeToString(expectedHash[:]) || second.SHA256 != first.SHA256 {
		t.Fatalf("content hashes = %q and %q; wanted %x", first.SHA256, second.SHA256, expectedHash)
	}
	if first.Size != int64(len(content)) || second.Size != first.Size { t.Fatalf("attachment sizes = %d and %d, want %d", first.Size, second.Size, len(content)) }

	var blobCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM blobs`).Scan(&blobCount); err != nil { t.Fatalf("count blobs: %v", err) }
	if blobCount != 1 { t.Fatalf("blob rows = %d, want one shared row", blobCount) }
	blobPath := blobStoragePath(blobDir, first.SHA256)
	if _, err := os.Stat(blobPath); err != nil { t.Fatalf("shared blob file does not exist: %v", err) }

	listRequest := httptest.NewRequest(http.MethodGet, "/api/notes/"+firstNote.ID+"/attachments", nil)
	listResponse := httptest.NewRecorder()
	handler.ServeHTTP(listResponse, listRequest)
	if listResponse.Code != http.StatusOK { t.Fatalf("list attachments status = %d; body = %s", listResponse.Code, listResponse.Body.String()) }
	var listed []Attachment
	if err := json.Unmarshal(listResponse.Body.Bytes(), &listed); err != nil { t.Fatalf("decode attachment list: %v", err) }
	if len(listed) != 1 || listed[0].ID != first.ID { t.Fatalf("listed attachments = %#v, want first attachment", listed) }

	downloadRequest := httptest.NewRequest(http.MethodGet, "/api/attachments/"+first.ID+"/download", nil)
	downloadResponse := httptest.NewRecorder()
	handler.ServeHTTP(downloadResponse, downloadRequest)
	if downloadResponse.Code != http.StatusOK { t.Fatalf("download status = %d; body = %s", downloadResponse.Code, downloadResponse.Body.String()) }
	downloaded, err := io.ReadAll(downloadResponse.Body)
	if err != nil { t.Fatalf("read downloaded blob: %v", err) }
	if !bytes.Equal(downloaded, content) { t.Fatalf("downloaded data = %q, want %q", downloaded, content) }
	if downloadResponse.Header().Get("X-Content-Type-Options") != "nosniff" { t.Fatal("download must set nosniff") }
	if downloadResponse.Header().Get("Content-Disposition") == "" { t.Fatal("download must force attachment disposition") }

	deleteRequest := httptest.NewRequest(http.MethodDelete, "/api/attachments/"+first.ID, nil)
	deleteResponse := httptest.NewRecorder()
	handler.ServeHTTP(deleteResponse, deleteRequest)
	if deleteResponse.Code != http.StatusNoContent { t.Fatalf("delete first reference status = %d; body = %s", deleteResponse.Code, deleteResponse.Body.String()) }
	if _, err := os.Stat(blobPath); err != nil { t.Fatalf("blob removed while second note still references it: %v", err) }
	if err := db.QueryRow(`SELECT COUNT(*) FROM blobs`).Scan(&blobCount); err != nil || blobCount != 1 {
		t.Fatalf("blob metadata count after first delete = %d, err = %v; want 1", blobCount, err)
	}

	deleteRequest = httptest.NewRequest(http.MethodDelete, "/api/attachments/"+second.ID, nil)
	deleteResponse = httptest.NewRecorder()
	handler.ServeHTTP(deleteResponse, deleteRequest)
	if deleteResponse.Code != http.StatusNoContent { t.Fatalf("delete final reference status = %d; body = %s", deleteResponse.Code, deleteResponse.Body.String()) }
	if _, err := os.Stat(blobPath); !os.IsNotExist(err) { t.Fatalf("blob file should be deleted after final reference, stat error = %v", err) }
	if err := db.QueryRow(`SELECT COUNT(*) FROM blobs`).Scan(&blobCount); err != nil || blobCount != 0 {
		t.Fatalf("blob metadata count after final delete = %d, err = %v; want 0", blobCount, err)
	}
}

func TestAttachmentUploadRejectsOversizeAndUnknownNote(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(filepath.Join(root, "notes.db"))
	if err != nil { t.Fatalf("open database: %v", err) }
	defer db.Close()
	handler := NewWithBlobDir(db, nil, filepath.Join(root, "blobs"))
	note := createTestNote(t, handler, "Existing", nil)

	unknown := uploadAttachmentForTest(t, handler, "missing-note", "file.txt", []byte("hello"))
	if unknown.Code != http.StatusNotFound { t.Fatalf("unknown note upload status = %d, want 404; body = %s", unknown.Code, unknown.Body.String()) }

	oversizeContent := bytes.Repeat([]byte("x"), int(maxAttachmentBytes+1))
	oversize := uploadAttachmentForTest(t, handler, note.ID, "large.bin", oversizeContent)
	if oversize.Code != http.StatusRequestEntityTooLarge { t.Fatalf("oversize upload status = %d, want 413; body = %s", oversize.Code, oversize.Body.String()) }
	var blobCount, attachmentCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM blobs`).Scan(&blobCount); err != nil { t.Fatal(err) }
	if err := db.QueryRow(`SELECT COUNT(*) FROM note_attachments`).Scan(&attachmentCount); err != nil { t.Fatal(err) }
	if blobCount != 0 || attachmentCount != 0 { t.Fatalf("oversize/unknown uploads created rows: blobs=%d attachments=%d", blobCount, attachmentCount) }
}

func TestAttachmentListAndDownloadHideDeletedNotes(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(filepath.Join(root, "notes.db"))
	if err != nil { t.Fatalf("open database: %v", err) }
	defer db.Close()
	handler := NewWithBlobDir(db, nil, filepath.Join(root, "blobs"))
	note := createTestNote(t, handler, "Temporary", nil)
	uploaded := uploadAttachmentForTest(t, handler, note.ID, "note.txt", []byte("private"))
	if uploaded.Code != http.StatusCreated { t.Fatalf("upload status = %d; body = %s", uploaded.Code, uploaded.Body.String()) }
	var item Attachment
	if err := json.Unmarshal(uploaded.Body.Bytes(), &item); err != nil { t.Fatal(err) }

	request := httptest.NewRequest(http.MethodDelete, "/api/notes/"+note.ID, nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusNoContent { t.Fatalf("soft delete note status = %d; body = %s", response.Code, response.Body.String()) }

	for _, target := range []string{"/api/notes/" + note.ID + "/attachments", "/api/attachments/" + item.ID + "/download"} {
		request = httptest.NewRequest(http.MethodGet, target, nil)
		response = httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusNotFound { t.Errorf("GET %s status = %d, want 404", target, response.Code) }
	}
	var retained int
	if err := db.QueryRow(`SELECT COUNT(*) FROM note_attachments WHERE id = ?`, item.ID).Scan(&retained); err != nil || retained != 1 {
		t.Fatalf("retained attachment count = %d, err = %v; want 1", retained, err)
	}
}
