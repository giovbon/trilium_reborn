package httpapi

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	pathpkg "path"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const maxRequestBodyBytes = 8 << 20

type Server struct {
	db      *sql.DB
	static  fs.FS
	mux     *http.ServeMux
	blobDir string
	blobMu  sync.Mutex
	auth    *authManager
}

func New(db *sql.DB, static fs.FS) http.Handler {
	return NewWithBlobDir(db, static, filepath.Join("data", "blobs"))
}

// NewWithBlobDir configures the filesystem directory used for content-addressed
// attachment data. Keep this directory together with the SQLite database in backups.
func NewWithBlobDir(db *sql.DB, static fs.FS, blobDir string) http.Handler {
	return newServerHandler(db, static, blobDir, nil)
}

// NewWithBlobDirAndAuth enables single-password sessions when password is not
// empty. An empty password keeps the local-only development mode unauthenticated.
func NewWithBlobDirAndAuth(db *sql.DB, static fs.FS, blobDir, password string) (http.Handler, error) {
	var auth *authManager
	if password != "" {
		var err error
		auth, err = newAuthManager(password)
		if err != nil {
			return nil, err
		}
	}
	return newServerHandler(db, static, blobDir, auth), nil
}

func newServerHandler(db *sql.DB, static fs.FS, blobDir string, auth *authManager) http.Handler {
	if strings.TrimSpace(blobDir) == "" {
		blobDir = filepath.Join("data", "blobs")
	}
	s := &Server{db: db, static: static, mux: http.NewServeMux(), blobDir: blobDir, auth: auth}
	s.routes()
	go s.runInlineImageCleanupLoop()
	var handler http.Handler = s.mux
	if auth != nil {
		handler = auth.middleware(handler)
	}
	return observability(securityHeaders(handler))
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /api/health", s.health)
	s.mux.HandleFunc("GET /api/auth/status", s.authStatus)
	s.mux.HandleFunc("POST /api/auth/login", s.authLogin)
	s.mux.HandleFunc("POST /api/auth/logout", s.authLogout)
	s.mux.HandleFunc("GET /api/tree", s.tree)
	s.mux.HandleFunc("GET /api/trash", s.listTrash)
	s.mux.HandleFunc("GET /api/notes/{id}", s.getNote)
	s.mux.HandleFunc("GET /api/notes/{id}/view", s.getNoteView)
	s.mux.HandleFunc("PUT /api/notes/{id}/view", s.setNoteView)
	s.mux.HandleFunc("POST /api/notes", s.createNote)
	s.mux.HandleFunc("PATCH /api/notes/{id}", s.updateNote)
	s.mux.HandleFunc("DELETE /api/notes/{id}", s.deleteNote)
	s.mux.HandleFunc("POST /api/notes/{id}/restore", s.restoreNote)
	s.mux.HandleFunc("POST /api/branches", s.createBranch)
	s.mux.HandleFunc("PATCH /api/branches/{id}", s.updateBranch)
	s.mux.HandleFunc("DELETE /api/branches/{id}", s.deleteBranch)
	s.mux.HandleFunc("GET /api/notes/{id}/backlinks", s.backlinks)
	s.mux.HandleFunc("GET /api/notes/{id}/attributes", s.listAttributes)
	s.mux.HandleFunc("GET /api/notes/{id}/inherited-attributes", s.listInheritedAttributes)
	s.mux.HandleFunc("GET /api/notes/{id}/attachments", s.listAttachments)
	s.mux.HandleFunc("POST /api/notes/{id}/attachments", s.uploadAttachment)
	s.mux.HandleFunc("GET /api/attachments", s.listAttachmentsByParent)
	s.mux.HandleFunc("PATCH /api/attachments/{id}", s.moveAttachment)
	s.mux.HandleFunc("GET /api/backup", s.downloadBackup)
	s.mux.HandleFunc("GET /api/export", s.downloadExport)
	s.mux.HandleFunc("GET /api/attachments/{id}/download", s.downloadAttachment)
	s.mux.HandleFunc("DELETE /api/attachments/{id}", s.deleteAttachment)
	s.mux.HandleFunc("POST /api/notes/{id}/attributes", s.createAttribute)
	s.mux.HandleFunc("DELETE /api/attributes/{id}", s.deleteAttribute)
	s.mux.HandleFunc("GET /api/search", s.search)
	s.mux.HandleFunc("GET /api/notes/suggest", s.suggestNotes)
	s.mux.HandleFunc("/", s.serveFrontend)
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	if err := s.db.PingContext(r.Context()); err != nil {
		writeError(w, http.StatusServiceUnavailable, "database_unavailable", "Database is unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

func (s *Server) serveFrontend(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeError(w, http.StatusNotFound, "not_found", "API endpoint not found")
		return
	}
	assetPath := strings.TrimPrefix(r.URL.Path, "/")
	if assetPath == "" {
		assetPath = "index.html"
	}
	data, err := fs.ReadFile(s.static, assetPath)
	if err != nil {
		// Client-side routes fall back to the SPA entry point.
		assetPath = "index.html"
		data, err = fs.ReadFile(s.static, assetPath)
		if err != nil {
			writeError(w, http.StatusNotFound, "frontend_not_built", "Frontend assets not found; run npm run build in frontend/")
			return
		}
	}
	ext := pathpkg.Ext(assetPath)
	contentType := mime.TypeByExtension(ext)
	switch ext {
	case ".js", ".mjs":
		contentType = "text/javascript; charset=utf-8"
	case ".css":
		contentType = "text/css; charset=utf-8"
	case ".html":
		contentType = "text/html; charset=utf-8"
	case ".json":
		contentType = "application/json; charset=utf-8"
	case ".svg":
		contentType = "image/svg+xml"
	}
	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	http.ServeContent(w, r, assetPath, time.Time{}, bytes.NewReader(data))
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "request_too_large", "Request body exceeds the 8 MiB limit")
		} else {
			writeError(w, http.StatusBadRequest, "invalid_json", "Invalid JSON request body")
		}
		return false
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "request_too_large", "Request body exceeds the 8 MiB limit")
		} else {
			writeError(w, http.StatusBadRequest, "invalid_json", "Request body must contain exactly one JSON value")
		}
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		slog.Error("write JSON response", "error", err, "request_id", w.Header().Get("X-Request-ID"))
	}
}

type apiError struct {
	Error struct {
		Code      string `json:"code"`
		Message   string `json:"message"`
		RequestID string `json:"requestId,omitempty"`
	} `json:"error"`
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("X-Error-Code", code)
	payload := apiError{}
	payload.Error.Code = code
	payload.Error.Message = message
	payload.Error.RequestID = w.Header().Get("X-Request-ID")
	writeJSON(w, status, payload)
}
