package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"example.com/notes-core/backend/internal/database"
)

const validTestDocument = `{
	"type":"doc",
	"content":[
		{"type":"heading","attrs":{"level":2},"content":[
			{"type":"text","text":"Structured title","marks":[{"type":"bold"}]}
		]},
		{"type":"paragraph","content":[
			{"type":"text","text":"Searchable documentword content"}
		]},
		{"type":"bulletList","content":[
			{"type":"listItem","content":[
				{"type":"paragraph","content":[{"type":"text","text":"First item"}]}
			]}
		]},
		{"type":"codeBlock","attrs":{"language":"go"},"content":[
			{"type":"text","text":"fmt.Println(\"hello\")"}
		]}
	]
}`

func TestValidateAndProjectDocument(t *testing.T) {
	document, projection, err := validateAndProjectDocument([]byte(validTestDocument))
	if err != nil {
		t.Fatalf("validate document: %v", err)
	}
	if !json.Valid(document) {
		t.Fatalf("returned document is not valid JSON: %s", document)
	}
	want := "Structured title\nSearchable documentword content\nFirst item\nfmt.Println(\"hello\")"
	if projection != want {
		t.Fatalf("projection = %q, want %q", projection, want)
	}
}

func TestValidateAndProjectDocumentRejectsUnsupportedStructure(t *testing.T) {
	tests := []struct {
		name string
		json string
	}{
		{name: "unsupported node", json: `{"type":"doc","content":[{"type":"script"}]}`},
		{name: "invalid heading level", json: `{"type":"doc","content":[{"type":"heading","attrs":{"level":7}}]}`},
		{name: "unknown attribute", json: `{"type":"doc","content":[{"type":"heading","attrs":{"level":2,"style":"red"}}]}`},
		{name: "unsupported mark", json: `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"x","marks":[{"type":"javascript"}]}]}]}`},
		{name: "wrong hierarchy", json: `{"type":"doc","content":[{"type":"listItem","content":[{"type":"paragraph"}]}]}`},
		{name: "list item must start with paragraph", json: `{"type":"doc","content":[{"type":"bulletList","content":[{"type":"listItem","content":[{"type":"codeBlock","content":[{"type":"text","text":"code"}]}]}]}]}`},
		{name: "code mark cannot be combined", json: `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"x","marks":[{"type":"code"},{"type":"bold"}]}]}]}`},
		{name: "missing root content", json: `{"type":"doc"}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, _, err := validateAndProjectDocument([]byte(test.json)); err == nil {
				t.Fatal("expected invalid document to be rejected")
			}
		})
	}
}

func TestRichDocumentAPIStorageSearchAndPlainTextCompatibility(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "rich-document.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()

	handler := New(db, fstest.MapFS{})
	body := []byte(`{"title":"Rich note","type":"text","document":` + validTestDocument + `,"parentId":null}`)
	request := httptest.NewRequest(http.MethodPost, "/api/notes", bytes.NewReader(body))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("create rich note status = %d; body = %s", response.Code, response.Body.String())
	}

	var note Note
	if err := json.Unmarshal(response.Body.Bytes(), &note); err != nil {
		t.Fatalf("decode rich note: %v", err)
	}
	if note.DocumentVersion != currentDocumentVersion || len(note.Document) == 0 {
		t.Fatalf("rich note document/version missing: version=%d document=%s", note.DocumentVersion, note.Document)
	}
	if !strings.Contains(note.Content, "Searchable documentword") {
		t.Fatalf("plain-text projection missing searchable content: %q", note.Content)
	}

	searchRequest := httptest.NewRequest(http.MethodGet, "/api/search?q=documentword", nil)
	searchResponse := httptest.NewRecorder()
	handler.ServeHTTP(searchResponse, searchRequest)
	if searchResponse.Code != http.StatusOK || !strings.Contains(searchResponse.Body.String(), note.ID) {
		t.Fatalf("FTS did not find rich document projection: status=%d body=%s", searchResponse.Code, searchResponse.Body.String())
	}

	updatedDocument := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Updated richword"}]}]}`
	updateBody := []byte(`{"document":` + updatedDocument + `, "expectedUpdatedAt":` + quoteJSON(note.UpdatedAt) + `}`)
	updateRequest := httptest.NewRequest(http.MethodPatch, "/api/notes/"+note.ID, bytes.NewReader(updateBody))
	updateResponse := httptest.NewRecorder()
	handler.ServeHTTP(updateResponse, updateRequest)
	if updateResponse.Code != http.StatusOK {
		t.Fatalf("update rich document status = %d; body = %s", updateResponse.Code, updateResponse.Body.String())
	}
	var updated Note
	if err := json.Unmarshal(updateResponse.Body.Bytes(), &updated); err != nil {
		t.Fatalf("decode updated rich note: %v", err)
	}
	if len(updated.Document) == 0 || updated.Content != "Updated richword" {
		t.Fatalf("updated note lost document/projection: %#v", updated)
	}

	// The existing text API remains supported and explicitly converts the note
	// back to plain text, clearing only its optional rich-document payload.
	plainBody := []byte(`{"content":"Legacy editor update","expectedUpdatedAt":` + quoteJSON(updated.UpdatedAt) + `}`)
	plainRequest := httptest.NewRequest(http.MethodPatch, "/api/notes/"+note.ID, bytes.NewReader(plainBody))
	plainResponse := httptest.NewRecorder()
	handler.ServeHTTP(plainResponse, plainRequest)
	if plainResponse.Code != http.StatusOK {
		t.Fatalf("plain-text compatibility update status = %d; body = %s", plainResponse.Code, plainResponse.Body.String())
	}
	var plain Note
	if err := json.Unmarshal(plainResponse.Body.Bytes(), &plain); err != nil {
		t.Fatalf("decode plain note: %v", err)
	}
	if len(plain.Document) != 0 || plain.Content != "Legacy editor update" {
		t.Fatalf("plain update did not clear rich document: %#v", plain)
	}
}

func TestRichDocumentAPIRejectsAmbiguousOrInvalidPayloads(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "invalid-rich-document.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()

	handler := New(db, fstest.MapFS{})
	tests := []struct {
		name string
		body string
	}{
		{
			name: "both formats supplied",
			body: `{"content":"legacy","document":{"type":"doc","content":[{"type":"paragraph"}]}}`,
		},
		{
			name: "unsupported node",
			body: `{"document":{"type":"doc","content":[{"type":"script"}]}}`,
		},
		{
			name: "null document",
			body: `{"document":null}`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/api/notes", strings.NewReader(test.body))
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d; body = %s", response.Code, http.StatusBadRequest, response.Body.String())
			}
		})
	}
}

func quoteJSON(value string) string {
	encoded, _ := json.Marshal(value)
	return string(encoded)
}


func TestValidateAndProjectDocumentWithInlineImage(t *testing.T) {
	input := []byte(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Before "},{"type":"image","attrs":{"attachmentId":"attachment-123","alt":"diagram.png"}},{"type":"text","text":" after"}]}]}`)
	_, projection, err := validateAndProjectDocument(input)
	if err != nil { t.Fatalf("validate inline image document: %v", err) }
	if projection != "Before diagram.png after" { t.Fatalf("projection = %q", projection) }
}
