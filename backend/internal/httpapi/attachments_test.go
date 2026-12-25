package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"example.com/notes-core/backend/internal/database"
)

func uploadAttachmentForTest(t *testing.T, handler http.Handler, noteID, fileName string, content []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", fileName)
	if err != nil {
		t.Fatalf("create multipart file: %v", err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatalf("write multipart file: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close multipart writer: %v", err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/notes/"+noteID+"/attachments", &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func TestAttachmentUploadDownloadDeduplicationAndReferenceCleanup(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(filepath.Join(root, "notes.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()
	blobDir := filepath.Join(root, "blobs")
	handler := NewWithBlobDir(db, nil, blobDir)
	firstNote := createTestNote(t, handler, "First", nil)
	secondNote := createTestNote(t, handler, "Second", nil)
	content := []byte("same content stored once\n")

	firstResponse := uploadAttachmentForTest(t, handler, firstNote.ID, "../reports/summary.txt", content)
	if firstResponse.Code != http.StatusCreated {
		t.Fatalf("first upload status = %d; body = %s", firstResponse.Code, firstResponse.Body.String())
	}
	var first Attachment
	if err := json.Unmarshal(firstResponse.Body.Bytes(), &first); err != nil {
		t.Fatalf("decode first attachment: %v", err)
	}
	if first.FileName != "summary.txt" {
		t.Fatalf("sanitized filename = %q, want summary.txt", first.FileName)
	}

	secondResponse := uploadAttachmentForTest(t, handler, secondNote.ID, "copy.txt", content)
	if secondResponse.Code != http.StatusCreated {
		t.Fatalf("second upload status = %d; body = %s", secondResponse.Code, secondResponse.Body.String())
	}
	var second Attachment
	if err := json.Unmarshal(secondResponse.Body.Bytes(), &second); err != nil {
		t.Fatalf("decode second attachment: %v", err)
	}
	expectedHash := sha256.Sum256(content)
	if first.SHA256 != hex.EncodeToString(expectedHash[:]) || second.SHA256 != first.SHA256 {
		t.Fatalf("content hashes = %q and %q; wanted %x", first.SHA256, second.SHA256, expectedHash)
	}
	if first.Size != int64(len(content)) || second.Size != first.Size {
		t.Fatalf("attachment sizes = %d and %d, want %d", first.Size, second.Size, len(content))
	}

	var blobCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM blobs`).Scan(&blobCount); err != nil {
		t.Fatalf("count blobs: %v", err)
	}
	if blobCount != 1 {
		t.Fatalf("blob rows = %d, want one shared row", blobCount)
	}
	blobPath := blobStoragePath(blobDir, first.SHA256)
	if _, err := os.Stat(blobPath); err != nil {
		t.Fatalf("shared blob file does not exist: %v", err)
	}

	listRequest := httptest.NewRequest(http.MethodGet, "/api/notes/"+firstNote.ID+"/attachments", nil)
	listResponse := httptest.NewRecorder()
	handler.ServeHTTP(listResponse, listRequest)
	if listResponse.Code != http.StatusOK {
		t.Fatalf("list attachments status = %d; body = %s", listResponse.Code, listResponse.Body.String())
	}
	var listed []Attachment
	if err := json.Unmarshal(listResponse.Body.Bytes(), &listed); err != nil {
		t.Fatalf("decode attachment list: %v", err)
	}
	if len(listed) != 1 || listed[0].ID != first.ID {
		t.Fatalf("listed attachments = %#v, want first attachment", listed)
	}

	downloadRequest := httptest.NewRequest(http.MethodGet, "/api/attachments/"+first.ID+"/download", nil)
	downloadResponse := httptest.NewRecorder()
	handler.ServeHTTP(downloadResponse, downloadRequest)
	if downloadResponse.Code != http.StatusOK {
		t.Fatalf("download status = %d; body = %s", downloadResponse.Code, downloadResponse.Body.String())
	}
	downloaded, err := io.ReadAll(downloadResponse.Body)
	if err != nil {
		t.Fatalf("read downloaded blob: %v", err)
	}
	if !bytes.Equal(downloaded, content) {
		t.Fatalf("downloaded data = %q, want %q", downloaded, content)
	}
	if downloadResponse.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("download must set nosniff")
	}
	if downloadResponse.Header().Get("Content-Disposition") == "" {
		t.Fatal("download must force attachment disposition")
	}

	deleteRequest := httptest.NewRequest(http.MethodDelete, "/api/attachments/"+first.ID, nil)
	deleteResponse := httptest.NewRecorder()
	handler.ServeHTTP(deleteResponse, deleteRequest)
	if deleteResponse.Code != http.StatusNoContent {
		t.Fatalf("delete first reference status = %d; body = %s", deleteResponse.Code, deleteResponse.Body.String())
	}
	if _, err := os.Stat(blobPath); err != nil {
		t.Fatalf("blob removed while second note still references it: %v", err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM blobs`).Scan(&blobCount); err != nil || blobCount != 1 {
		t.Fatalf("blob metadata count after first delete = %d, err = %v; want 1", blobCount, err)
	}

	deleteRequest = httptest.NewRequest(http.MethodDelete, "/api/attachments/"+second.ID, nil)
	deleteResponse = httptest.NewRecorder()
	handler.ServeHTTP(deleteResponse, deleteRequest)
	if deleteResponse.Code != http.StatusNoContent {
		t.Fatalf("delete final reference status = %d; body = %s", deleteResponse.Code, deleteResponse.Body.String())
	}
	if _, err := os.Stat(blobPath); !os.IsNotExist(err) {
		t.Fatalf("blob file should be deleted after final reference, stat error = %v", err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM blobs`).Scan(&blobCount); err != nil || blobCount != 0 {
		t.Fatalf("blob metadata count after final delete = %d, err = %v; want 0", blobCount, err)
	}
}

func decodeAttachmentList(t *testing.T, response *httptest.ResponseRecorder) []Attachment {
	t.Helper()
	if response.Code != http.StatusOK {
		t.Fatalf("list attachments status = %d; body = %s", response.Code, response.Body.String())
	}
	var items []Attachment
	if err := json.Unmarshal(response.Body.Bytes(), &items); err != nil {
		t.Fatalf("decode attachment list: %v", err)
	}
	return items
}

func TestAttachmentMoveBetweenNotesAndRoot(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(filepath.Join(root, "notes.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()
	handler := NewWithBlobDir(db, nil, filepath.Join(root, "blobs"))
	first := createTestNote(t, handler, "First", nil)
	second := createTestNote(t, handler, "Second", nil)
	uploaded := uploadAttachmentForTest(t, handler, first.ID, "report.txt", []byte("movable"))
	if uploaded.Code != http.StatusCreated {
		t.Fatalf("upload status = %d; body = %s", uploaded.Code, uploaded.Body.String())
	}
	var item Attachment
	if err := json.Unmarshal(uploaded.Body.Bytes(), &item); err != nil {
		t.Fatal(err)
	}
	if item.ParentID == nil || *item.ParentID != first.ID {
		t.Fatalf("uploaded parentId = %v, want %q", item.ParentID, first.ID)
	}

	move := func(parentID any) *httptest.ResponseRecorder {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"parentId": parentID})
		request := httptest.NewRequest(http.MethodPatch, "/api/attachments/"+item.ID, bytes.NewReader(body))
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response
	}
	listed := func(target string) []Attachment {
		t.Helper()
		request := httptest.NewRequest(http.MethodGet, target, nil)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return decodeAttachmentList(t, response)
	}

	moved := move(second.ID)
	if moved.Code != http.StatusOK {
		t.Fatalf("move attachment status = %d; body = %s", moved.Code, moved.Body.String())
	}
	var movedItem Attachment
	if err := json.Unmarshal(moved.Body.Bytes(), &movedItem); err != nil {
		t.Fatal(err)
	}
	if movedItem.ParentID == nil || *movedItem.ParentID != second.ID || movedItem.NoteID != second.ID {
		t.Fatalf("moved attachment = %#v, want parent and owner %q", movedItem, second.ID)
	}
	if got := listed("/api/notes/" + first.ID + "/attachments"); len(got) != 0 {
		t.Fatalf("old parent still lists moved attachment: %#v", got)
	}
	if got := listed("/api/notes/" + second.ID + "/attachments"); len(got) != 1 || got[0].ID != item.ID {
		t.Fatalf("new parent attachments = %#v, want moved attachment", got)
	}
	if got := listed("/api/attachments?parentId=" + second.ID); len(got) != 1 || got[0].ID != item.ID {
		t.Fatalf("parent query attachments = %#v, want moved attachment", got)
	}
	if got := listed("/api/attachments"); len(got) != 0 {
		t.Fatalf("root attachments = %#v, want none", got)
	}

	movedToRoot := move(nil)
	if movedToRoot.Code != http.StatusOK {
		t.Fatalf("move to root status = %d; body = %s", movedToRoot.Code, movedToRoot.Body.String())
	}
	if err := json.Unmarshal(movedToRoot.Body.Bytes(), &movedItem); err != nil {
		t.Fatal(err)
	}
	if movedItem.ParentID != nil {
		t.Fatalf("root parentId = %v, want nil", *movedItem.ParentID)
	}
	if got := listed("/api/attachments"); len(got) != 1 || got[0].ID != item.ID {
		t.Fatalf("root attachments after move = %#v, want moved attachment", got)
	}
	if got := listed("/api/notes/" + second.ID + "/attachments"); len(got) != 0 {
		t.Fatalf("note attachments after move to root = %#v, want none", got)
	}

	// A root attachment remains downloadable even after its former owner note
	// goes to the trash; only its current parent controls visibility.
	deleteRequest := httptest.NewRequest(http.MethodDelete, "/api/notes/"+second.ID, nil)
	deleteResponse := httptest.NewRecorder()
	handler.ServeHTTP(deleteResponse, deleteRequest)
	if deleteResponse.Code != http.StatusNoContent {
		t.Fatalf("delete note status = %d; body = %s", deleteResponse.Code, deleteResponse.Body.String())
	}
	download := httptest.NewRecorder()
	handler.ServeHTTP(download, httptest.NewRequest(http.MethodGet, "/api/attachments/"+item.ID+"/download", nil))
	if download.Code != http.StatusOK {
		t.Fatalf("root attachment download status = %d; body = %s", download.Code, download.Body.String())
	}

	if got := move("missing-note"); got.Code != http.StatusNotFound {
		t.Fatalf("move to unknown note status = %d, want 404; body = %s", got.Code, got.Body.String())
	}
	if got := move(first.ID); got.Code != http.StatusOK {
		t.Fatalf("move back to note status = %d; body = %s", got.Code, got.Body.String())
	}
}

func TestAttachmentUploadRejectsOversizeAndUnknownNote(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(filepath.Join(root, "notes.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()
	handler := NewWithBlobDir(db, nil, filepath.Join(root, "blobs"))
	note := createTestNote(t, handler, "Existing", nil)

	unknown := uploadAttachmentForTest(t, handler, "missing-note", "file.txt", []byte("hello"))
	if unknown.Code != http.StatusNotFound {
		t.Fatalf("unknown note upload status = %d, want 404; body = %s", unknown.Code, unknown.Body.String())
	}

	oversizeContent := bytes.Repeat([]byte("x"), int(maxAttachmentBytes+1))
	oversize := uploadAttachmentForTest(t, handler, note.ID, "large.bin", oversizeContent)
	if oversize.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize upload status = %d, want 413; body = %s", oversize.Code, oversize.Body.String())
	}
	var blobCount, attachmentCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM blobs`).Scan(&blobCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM note_attachments`).Scan(&attachmentCount); err != nil {
		t.Fatal(err)
	}
	if blobCount != 0 || attachmentCount != 0 {
		t.Fatalf("oversize/unknown uploads created rows: blobs=%d attachments=%d", blobCount, attachmentCount)
	}
}

func TestAttachmentListAndDownloadHideDeletedNotes(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(filepath.Join(root, "notes.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()
	handler := NewWithBlobDir(db, nil, filepath.Join(root, "blobs"))
	note := createTestNote(t, handler, "Temporary", nil)
	uploaded := uploadAttachmentForTest(t, handler, note.ID, "note.txt", []byte("private"))
	if uploaded.Code != http.StatusCreated {
		t.Fatalf("upload status = %d; body = %s", uploaded.Code, uploaded.Body.String())
	}
	var item Attachment
	if err := json.Unmarshal(uploaded.Body.Bytes(), &item); err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(http.MethodDelete, "/api/notes/"+note.ID, nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusNoContent {
		t.Fatalf("soft delete note status = %d; body = %s", response.Code, response.Body.String())
	}

	for _, target := range []string{"/api/notes/" + note.ID + "/attachments", "/api/attachments/" + item.ID + "/download"} {
		request = httptest.NewRequest(http.MethodGet, target, nil)
		response = httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusNotFound {
			t.Errorf("GET %s status = %d, want 404", target, response.Code)
		}
	}
	var retained int
	if err := db.QueryRow(`SELECT COUNT(*) FROM note_attachments WHERE id = ?`, item.ID).Scan(&retained); err != nil || retained != 1 {
		t.Fatalf("retained attachment count = %d, err = %v; want 1", retained, err)
	}
}


func uploadInlineImageForTest(t *testing.T, handler http.Handler, noteID, fileName string, content []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", fileName)
	if err != nil { t.Fatalf("create multipart file: %v", err) }
	if _, err := part.Write(content); err != nil { t.Fatalf("write multipart file: %v", err) }
	if err := writer.WriteField("usage", "inline"); err != nil { t.Fatalf("write usage: %v", err) }
	if err := writer.Close(); err != nil { t.Fatalf("close multipart writer: %v", err) }
	request := httptest.NewRequest(http.MethodPost, "/api/notes/"+noteID+"/attachments", &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response := httptest.NewRecorder(); handler.ServeHTTP(response, request); return response
}

func TestInlineImageIsStoredButNotListedAsRegularAttachment(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(filepath.Join(root, "notes.db"))
	if err != nil { t.Fatalf("open database: %v", err) }
	defer db.Close()
	handler := NewWithBlobDir(db, nil, filepath.Join(root, "blobs"))
	note := createTestNote(t, handler, "Image note", nil)
	png := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 0}
	upload := uploadInlineImageForTest(t, handler, note.ID, "diagram.png", png)
	if upload.Code != http.StatusCreated { t.Fatalf("inline upload status=%d body=%s", upload.Code, upload.Body.String()) }
	var item Attachment
	if err := json.Unmarshal(upload.Body.Bytes(), &item); err != nil { t.Fatal(err) }
	listReq := httptest.NewRequest(http.MethodGet, "/api/notes/"+note.ID+"/attachments", nil)
	listRes := httptest.NewRecorder(); handler.ServeHTTP(listRes, listReq)
	listed := decodeAttachmentList(t, listRes)
	if len(listed) != 0 { t.Fatalf("inline image leaked into regular attachments: %#v", listed) }
	req := httptest.NewRequest(http.MethodGet, "/api/attachments/"+item.ID+"/download?inline=1", nil)
	res := httptest.NewRecorder(); handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK { t.Fatalf("inline image download status=%d body=%s", res.Code, res.Body.String()) }
	if !strings.HasPrefix(res.Header().Get("Content-Disposition"), "inline") { t.Fatalf("disposition=%q, want inline", res.Header().Get("Content-Disposition")) }
	if res.Header().Get("Content-Type") != "image/png" { t.Fatalf("content type=%q", res.Header().Get("Content-Type")) }
}


func TestInlineImageGarbageCollectionKeepsReferencedAndRemovesUnused(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(filepath.Join(root, "notes.db"))
	if err != nil { t.Fatalf("open database: %v", err) }
	defer db.Close()
	blobDir := filepath.Join(root, "blobs")
	handler := NewWithBlobDir(db, nil, blobDir)
	note := createTestNote(t, handler, "Image note", nil)
	upload := func(name string, marker byte) Attachment {
		content := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, marker}
		response := uploadInlineImageForTest(t, handler, note.ID, name, content)
		if response.Code != http.StatusCreated { t.Fatalf("upload %s: status=%d body=%s", name, response.Code, response.Body.String()) }
		var item Attachment
		if err := json.Unmarshal(response.Body.Bytes(), &item); err != nil { t.Fatal(err) }
		return item
	}
	used := upload("used.png", 1)
	unused := upload("unused.png", 2)
	document := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"image","attrs":{"attachmentId":"` + used.ID + `","alt":"used.png"}}]}]}`
	if _, err := db.Exec(`UPDATE notes SET document_json = ? WHERE id = ?`, document, note.ID); err != nil { t.Fatal(err) }
	removed, err := cleanupUnreferencedInlineImages(context.Background(), db, blobDir, time.Now().Add(time.Hour))
	if err != nil { t.Fatalf("cleanup: %v", err) }
	if removed != 1 { t.Fatalf("removed=%d, want 1", removed) }
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM note_attachments WHERE id = ?`, used.ID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("referenced image count=%d err=%v, want 1", count, err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM note_attachments WHERE id = ?`, unused.ID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("unused image count=%d err=%v, want 0", count, err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM blobs WHERE sha256 = ?`, unused.SHA256).Scan(&count); err != nil || count != 0 {
		t.Fatalf("unused blob metadata count=%d err=%v, want 0", count, err)
	}
}

func TestInlineImageGarbageCollectionFailsClosedOnInvalidDocument(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "notes.db"))
	if err != nil { t.Fatal(err) }
	defer db.Close()
	blobDir := filepath.Join(t.TempDir(), "blobs")
	handler := NewWithBlobDir(db, nil, blobDir)
	note := createTestNote(t, handler, "Malformed", nil)
	upload := uploadInlineImageForTest(t, handler, note.ID, "image.png", []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 3})
	if upload.Code != http.StatusCreated { t.Fatalf("upload status=%d", upload.Code) }
	if _, err := db.Exec(`UPDATE notes SET document_json = ? WHERE id = ?`, "{invalid", note.ID); err != nil { t.Fatal(err) }
	removed, err := cleanupUnreferencedInlineImages(context.Background(), db, blobDir, time.Now().Add(time.Hour))
	if err == nil { t.Fatal("expected malformed document to stop cleanup") }
	if removed != 0 { t.Fatalf("removed=%d, want 0", removed) }
}
