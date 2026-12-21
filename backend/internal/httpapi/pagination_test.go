package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"example.com/notes-core/backend/internal/database"
)

func TestCollectionEndpointsPaginateAndReportTotals(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "pagination.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()

	handler := New(db, fstest.MapFS{})
	notes := []Note{
		createTestNote(t, handler, "Pagination target one", nil),
		createTestNote(t, handler, "Pagination target two", nil),
		createTestNote(t, handler, "Pagination target three", nil),
	}

	assertPage := func(path string, wantTotal string) {
		t.Helper()
		request := httptest.NewRequest(http.MethodGet, path, nil)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d; body = %s", path, response.Code, response.Body.String())
		}
		if got := response.Header().Get("X-Total-Count"); got != wantTotal {
			t.Fatalf("GET %s X-Total-Count = %q, want %q", path, got, wantTotal)
		}
		if response.Header().Get("X-Limit") != "1" || response.Header().Get("X-Offset") != "1" {
			t.Fatalf("GET %s pagination headers = limit %q offset %q", path, response.Header().Get("X-Limit"), response.Header().Get("X-Offset"))
		}
		if response.Header().Get("X-Has-More") != "true" {
			t.Fatalf("GET %s X-Has-More = %q, want true", path, response.Header().Get("X-Has-More"))
		}
	}

	assertPage("/api/tree?limit=1&offset=1", "3")
	assertPage("/api/search?q=pagination&limit=1&offset=1", "3")

	for index := 0; index < 3; index++ {
		body, _ := json.Marshal(map[string]any{
			"kind": "label", "name": fmt.Sprintf("label-%d", index),
			"value": "", "isInheritable": false,
		})
		request := httptest.NewRequest(http.MethodPost, "/api/notes/"+notes[0].ID+"/attributes", bytes.NewReader(body))
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusCreated {
			t.Fatalf("create attribute status = %d; body = %s", response.Code, response.Body.String())
		}
	}
	assertPage("/api/notes/"+notes[0].ID+"/attributes?limit=1&offset=1", "3")

	for _, note := range notes {
		request := httptest.NewRequest(http.MethodDelete, "/api/notes/"+note.ID, nil)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusNoContent {
			t.Fatalf("delete note %q status = %d; body = %s", note.ID, response.Code, response.Body.String())
		}
	}
	assertPage("/api/trash?limit=1&offset=1", "3")


}

func TestPaginationRejectsInvalidAndExcessiveLimits(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "pagination-limits.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()

	handler := New(db, fstest.MapFS{})
	for _, target := range []string{"/api/tree?limit=0", "/api/search?q=test&limit=501", "/api/trash?offset=-1"} {
		request := httptest.NewRequest(http.MethodGet, target, nil)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusBadRequest {
			t.Fatalf("GET %s status = %d, want %d; body = %s", target, response.Code, http.StatusBadRequest, response.Body.String())
		}
		if response.Header().Get("X-Request-ID") == "" {
			t.Fatalf("GET %s did not include X-Request-ID", target)
		}
		var payload apiError
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("decode error response for %s: %v", target, err)
		}
		if payload.Error.Code != "invalid_pagination" || payload.Error.RequestID != response.Header().Get("X-Request-ID") {
			t.Fatalf("GET %s error payload = %#v", target, payload.Error)
		}
	}
}

func TestJSONBodyErrorsAreConsistentAndBounded(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "request-limits.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()

	handler := New(db, fstest.MapFS{})
	tests := []struct {
		name       string
		body       string
		wantStatus int
		wantCode   string
	}{
		{
			name:       "trailing JSON value",
			body:       `{"title":"one"} {"title":"two"}`,
			wantStatus: http.StatusBadRequest,
			wantCode:   "invalid_json",
		},
		{
			name:       "oversized body",
			body:       strings.Repeat(" ", maxRequestBodyBytes+1),
			wantStatus: http.StatusRequestEntityTooLarge,
			wantCode:   "request_too_large",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/api/notes", strings.NewReader(test.body))
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != test.wantStatus {
				t.Fatalf("status = %d, want %d; body = %s", response.Code, test.wantStatus, response.Body.String())
			}
			var payload apiError
			if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
				t.Fatalf("decode error: %v", err)
			}
			if payload.Error.Code != test.wantCode {
				t.Fatalf("error code = %q, want %q", payload.Error.Code, test.wantCode)
			}
			if payload.Error.RequestID == "" || payload.Error.RequestID != response.Header().Get("X-Request-ID") {
				t.Fatalf("request ID missing or inconsistent: body=%q header=%q", payload.Error.RequestID, response.Header().Get("X-Request-ID"))
			}
		})
	}
}
