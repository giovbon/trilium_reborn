package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"example.com/notes-core/backend/internal/database"
)

func TestRenamingNoteUpdatesInternalLinkLabels(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "links-rename.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := NewWithBlobDir(db, nil, filepath.Join(t.TempDir(), "blobs"))

	target := createTestNote(t, handler, "Destino antigo", nil)
	other := createTestNote(t, handler, "Outro destino", nil)
	document := map[string]any{
		"type": "doc",
		"content": []any{
			map[string]any{
				"type": "paragraph",
				"content": []any{
					map[string]any{"type": "text", "text": "Veja "},
					map[string]any{
						"type":  "text",
						"text":  "Destino antigo",
						"marks": []any{map[string]any{"type": "internalLink", "attrs": map[string]any{"noteId": target.ID}}},
					},
					map[string]any{"type": "text", "text": " e "},
					map[string]any{
						"type":  "text",
						"text":  "Outro destino",
						"marks": []any{map[string]any{"type": "internalLink", "attrs": map[string]any{"noteId": other.ID}}},
					},
				},
			},
			map[string]any{
				"type": "paragraph",
				"content": []any{
					map[string]any{
						"type":  "text",
						"text":  "Destino antigo",
						"marks": []any{map[string]any{"type": "internalLink", "attrs": map[string]any{"noteId": target.ID}}},
					},
				},
			},
		},
	}
	response := doJSONRequest(t, handler, http.MethodPost, "/api/notes", map[string]any{
		"title":    "Fonte",
		"type":     "text",
		"document": document,
	})
	if response.Code != http.StatusCreated {
		t.Fatalf("create source status = %d; body = %s", response.Code, response.Body.String())
	}
	var source Note
	if err := json.Unmarshal(response.Body.Bytes(), &source); err != nil {
		t.Fatal(err)
	}

	response = doJSONRequest(t, handler, http.MethodPatch, "/api/notes/"+target.ID, map[string]any{
		"title":             "Destino novo",
		"expectedUpdatedAt": target.UpdatedAt,
	})
	if response.Code != http.StatusOK {
		t.Fatalf("rename target status = %d; body = %s", response.Code, response.Body.String())
	}

	response = doJSONRequest(t, handler, http.MethodGet, "/api/notes/"+source.ID, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("get source status = %d; body = %s", response.Code, response.Body.String())
	}
	var updated Note
	if err := json.Unmarshal(response.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(updated.Content, "Destino novo") || strings.Contains(updated.Content, "Destino antigo") {
		t.Fatalf("projected content = %q, want updated link label", updated.Content)
	}
	var decoded struct {
		Content []struct {
			Content []struct {
				Type  string `json:"type"`
				Text  string `json:"text"`
				Marks []struct {
					Type  string         `json:"type"`
					Attrs map[string]any `json:"attrs"`
				} `json:"marks"`
			} `json:"content"`
		} `json:"content"`
	}
	if err := json.Unmarshal(updated.Document, &decoded); err != nil {
		t.Fatal(err)
	}
	if got := decoded.Content[0].Content[1].Text; got != "Destino novo" {
		t.Fatalf("first link text = %q, want Destino novo", got)
	}
	if got := decoded.Content[0].Content[3].Text; got != "Outro destino" {
		t.Fatalf("unrelated link text = %q, want Outro destino", got)
	}
	if got := decoded.Content[1].Content[0].Text; got != "Destino novo" {
		t.Fatalf("second link text = %q, want Destino novo", got)
	}
}

func TestPDFAttachmentCanBePreviewedInline(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(filepath.Join(root, "notes.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := NewWithBlobDir(db, nil, filepath.Join(root, "blobs"))
	note := createTestNote(t, handler, "Documento", nil)
	content := []byte("%PDF-1.4\n1 0 obj\n<<>>\nendobj\ntrailer\n<<>>\n%%EOF\n")
	uploaded := uploadAttachmentForTest(t, handler, note.ID, "arquivo.pdf", content)
	if uploaded.Code != http.StatusCreated {
		t.Fatalf("upload PDF status = %d; body = %s", uploaded.Code, uploaded.Body.String())
	}
	var item Attachment
	if err := json.Unmarshal(uploaded.Body.Bytes(), &item); err != nil {
		t.Fatal(err)
	}
	if item.MediaType != "application/pdf" {
		t.Fatalf("PDF media type = %q, want application/pdf", item.MediaType)
	}

	download := httptest.NewRecorder()
	handler.ServeHTTP(download, httptest.NewRequest(http.MethodGet, "/api/attachments/"+item.ID+"/download", nil))
	if download.Code != http.StatusOK {
		t.Fatalf("download status = %d; body = %s", download.Code, download.Body.String())
	}
	if !strings.HasPrefix(download.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("download disposition = %q, want attachment", download.Header().Get("Content-Disposition"))
	}

	preview := httptest.NewRecorder()
	handler.ServeHTTP(preview, httptest.NewRequest(http.MethodGet, "/api/attachments/"+item.ID+"/download?inline=1", nil))
	if preview.Code != http.StatusOK {
		t.Fatalf("preview status = %d; body = %s", preview.Code, preview.Body.String())
	}
	if !strings.HasPrefix(preview.Header().Get("Content-Disposition"), "inline") {
		t.Fatalf("preview disposition = %q, want inline", preview.Header().Get("Content-Disposition"))
	}
	if preview.Header().Get("X-Frame-Options") != "SAMEORIGIN" {
		t.Fatalf("preview X-Frame-Options = %q, want SAMEORIGIN", preview.Header().Get("X-Frame-Options"))
	}
	if preview.Body.String() != string(content) {
		t.Fatal("preview body does not match uploaded PDF")
	}
}
