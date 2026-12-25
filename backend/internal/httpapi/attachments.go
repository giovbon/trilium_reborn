package httpapi

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

const (
	maxAttachmentBytes        int64 = 16 << 20
	maxAttachmentRequestBytes int64 = maxAttachmentBytes + (1 << 20)
	attachmentMultipartMemory       = 1 << 20
)

type Attachment struct {
	ID        string  `json:"id"`
	NoteID    string  `json:"noteId"`
	ParentID  *string `json:"parentId"`
	SHA256    string  `json:"sha256"`
	FileName  string  `json:"fileName"`
	MediaType string  `json:"mediaType"`
	Size      int64   `json:"size"`
	CreatedAt string  `json:"createdAt"`
}

func (s *Server) listAttachments(w http.ResponseWriter, r *http.Request) {
	noteID := r.PathValue("id")
	var exists int
	if err := s.db.QueryRowContext(r.Context(), `SELECT 1 FROM notes WHERE id = ? AND is_deleted = 0`, noteID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "note_not_found", "Note not found")
		} else {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not validate note")
		}
		return
	}
	s.listAttachmentsForParent(w, r, &noteID)
}

// listAttachmentsByParent lists the attachments placed directly under a note
// or at the notebook root when parentId is omitted/empty.
func (s *Server) listAttachmentsByParent(w http.ResponseWriter, r *http.Request) {
	parentID := strings.TrimSpace(r.URL.Query().Get("parentId"))
	var parent *string
	if parentID != "" {
		var exists int
		if err := s.db.QueryRowContext(r.Context(), `SELECT 1 FROM notes WHERE id = ? AND is_deleted = 0`, parentID).Scan(&exists); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				writeError(w, http.StatusNotFound, "note_not_found", "Parent note not found")
			} else {
				writeError(w, http.StatusInternalServerError, "database_error", "Could not validate parent note")
			}
			return
		}
		parent = &parentID
	}
	s.listAttachmentsForParent(w, r, parent)
}

func nullableAttachmentParent(parentID *string) any {
	if parentID == nil {
		return nil
	}
	return *parentID
}

func (s *Server) listAttachmentsForParent(w http.ResponseWriter, r *http.Request, parentID *string) {
	page, err := parsePagination(r, defaultPageSize)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_pagination", err.Error())
		return
	}
	var total int64
	if err := s.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM note_attachments WHERE parent_id IS ? AND is_inline = 0`, nullableAttachmentParent(parentID)).Scan(&total); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not count attachments")
		return
	}
	rows, err := s.db.QueryContext(r.Context(), `
		SELECT a.id, a.note_id, a.parent_id, a.blob_sha256, a.file_name, b.media_type, b.size, a.created_at
		FROM note_attachments a
		JOIN blobs b ON b.sha256 = a.blob_sha256
		WHERE a.parent_id IS ? AND a.is_inline = 0
		ORDER BY a.created_at, a.id
		LIMIT ? OFFSET ?
	`, nullableAttachmentParent(parentID), page.Limit, page.Offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not load attachments")
		return
	}
	defer rows.Close()
	items := make([]Attachment, 0)
	for rows.Next() {
		var item Attachment
		var parent sql.NullString
		if err := rows.Scan(&item.ID, &item.NoteID, &parent, &item.SHA256, &item.FileName, &item.MediaType, &item.Size, &item.CreatedAt); err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not read attachments")
			return
		}
		if parent.Valid {
			value := parent.String
			item.ParentID = &value
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not finish reading attachments")
		return
	}
	writePageHeaders(w, page, total)
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) uploadAttachment(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAttachmentRequestBytes)
	if err := r.ParseMultipartForm(attachmentMultipartMemory); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) || strings.Contains(strings.ToLower(err.Error()), "request body too large") {
			writeError(w, http.StatusRequestEntityTooLarge, "attachment_too_large", "Attachment exceeds the 16 MiB limit")
		} else {
			writeError(w, http.StatusBadRequest, "invalid_multipart", "Expected multipart data with one file field named 'file'")
		}
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	usage := strings.TrimSpace(r.FormValue("usage"))
	if usage != "" && usage != "inline" {
		writeError(w, http.StatusBadRequest, "invalid_attachment_usage", "usage must be inline when provided")
		return
	}
	isInline := usage == "inline"
	files := r.MultipartForm.File["file"]
	if len(files) != 1 {
		writeError(w, http.StatusBadRequest, "invalid_attachment", "Exactly one file field named 'file' is required")
		return
	}
	if files[0].Size > maxAttachmentBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "attachment_too_large", "Attachment exceeds the 16 MiB limit")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_attachment", "Could not read uploaded file")
		return
	}
	defer file.Close()
	fileName, err := safeAttachmentFileName(header.Filename)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_filename", err.Error())
		return
	}

	// Serializes blob installation and last-reference deletion in this process.
	s.blobMu.Lock()
	defer s.blobMu.Unlock()

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not start attachment transaction")
		return
	}
	defer tx.Rollback()
	noteID := r.PathValue("id")
	var exists int
	if err := tx.QueryRowContext(r.Context(), `SELECT 1 FROM notes WHERE id = ? AND is_deleted = 0`, noteID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "note_not_found", "Note not found")
		} else {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not validate note")
		}
		return
	}
	if err := os.MkdirAll(s.blobDir, 0o700); err != nil {
		writeError(w, http.StatusInternalServerError, "blob_storage_error", "Could not create blob storage directory")
		return
	}
	temp, err := os.CreateTemp(s.blobDir, ".upload-*")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "blob_storage_error", "Could not create temporary upload")
		return
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	hash := sha256.New()
	size, err := io.Copy(io.MultiWriter(temp, hash), io.LimitReader(file, maxAttachmentBytes+1))
	if err != nil {
		temp.Close()
		writeError(w, http.StatusInternalServerError, "blob_storage_error", "Could not store uploaded file")
		return
	}
	if size > maxAttachmentBytes {
		temp.Close()
		writeError(w, http.StatusRequestEntityTooLarge, "attachment_too_large", "Attachment exceeds the 16 MiB limit")
		return
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		writeError(w, http.StatusInternalServerError, "blob_storage_error", "Could not sync uploaded file")
		return
	}
	if err := temp.Close(); err != nil {
		writeError(w, http.StatusInternalServerError, "blob_storage_error", "Could not finish uploaded file")
		return
	}

	hashHex := hex.EncodeToString(hash.Sum(nil))
	finalPath := blobStoragePath(s.blobDir, hashHex)
	if finalPath == "" {
		writeError(w, http.StatusInternalServerError, "blob_storage_error", "Invalid content hash")
		return
	}
	if err := os.MkdirAll(filepath.Dir(finalPath), 0o700); err != nil {
		writeError(w, http.StatusInternalServerError, "blob_storage_error", "Could not create blob directory")
		return
	}
	createdBlob, err := installBlobFile(tempPath, finalPath, size)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "blob_storage_error", "Could not install content-addressed blob")
		return
	}
	committed := false
	defer func() {
		if createdBlob && !committed {
			if err := os.Remove(finalPath); err != nil && !errors.Is(err, os.ErrNotExist) {
				slog.Error("remove uncommitted blob", "sha256", hashHex, "error", err)
			}
		}
	}()

	probeFile, err := os.Open(tempPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "blob_storage_error", "Could not inspect uploaded file")
		return
	}
	probe := make([]byte, 512)
	n, _ := probeFile.Read(probe)
	probeFile.Close()
	mediaType := http.DetectContentType(probe[:n])
	if isInline && mediaType != "image/png" && mediaType != "image/jpeg" && mediaType != "image/gif" && mediaType != "image/webp" {
		writeError(w, http.StatusUnsupportedMediaType, "unsupported_inline_image", "Inline images must be PNG, JPEG, GIF or WebP")
		return
	}

	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := tx.ExecContext(r.Context(), `
		INSERT OR IGNORE INTO blobs(sha256, size, media_type, created_at) VALUES(?, ?, ?, ?)
	`, hashHex, size, mediaType, now); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not register blob")
		return
	}
	var storedSize int64
	if err := tx.QueryRowContext(r.Context(), `SELECT size FROM blobs WHERE sha256 = ?`, hashHex).Scan(&storedSize); err != nil || storedSize != size {
		writeError(w, http.StatusInternalServerError, "database_error", "Blob metadata does not match its content hash")
		return
	}
	id, err := newID()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "id_error", "Could not generate attachment ID")
		return
	}
	if _, err := tx.ExecContext(r.Context(), `
		INSERT INTO note_attachments(id, note_id, parent_id, blob_sha256, file_name, created_at, is_inline) VALUES(?, ?, ?, ?, ?, ?, ?)
	`, id, noteID, noteID, hashHex, fileName, now, isInline); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not attach file to note")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not save attachment")
		return
	}
	committed = true
	parentID := noteID
	writeJSON(w, http.StatusCreated, Attachment{
		ID: id, NoteID: noteID, ParentID: &parentID, SHA256: hashHex, FileName: fileName,
		MediaType: mediaType, Size: size, CreatedAt: now,
	})
}

type moveAttachmentRequest struct {
	ParentID json.RawMessage `json:"parentId"`
}

// moveAttachment repositions an attachment in the tree. A note target also
// transfers ownership (note_id); null places it at the notebook root while
// keeping its last owning note as origin metadata.
func (s *Server) moveAttachment(w http.ResponseWriter, r *http.Request) {
	var req moveAttachmentRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if len(req.ParentID) == 0 {
		writeError(w, http.StatusBadRequest, "missing_parent", "parentId is required; use null for the root")
		return
	}
	var newParentID *string
	if strings.TrimSpace(string(req.ParentID)) != "null" {
		var value string
		if err := json.Unmarshal(req.ParentID, &value); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_parent", "parentId must be a string or null")
			return
		}
		if value != "" {
			newParentID = &value
		}
	}

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not start transaction")
		return
	}
	defer tx.Rollback()

	attachmentID := r.PathValue("id")
	var ownerNoteID string
	if err := tx.QueryRowContext(r.Context(), `SELECT note_id FROM note_attachments WHERE id = ?`, attachmentID).Scan(&ownerNoteID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "attachment_not_found", "Attachment not found")
		} else {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not load attachment")
		}
		return
	}

	if newParentID != nil {
		var active int
		if err := tx.QueryRowContext(r.Context(), `SELECT 1 FROM notes WHERE id = ? AND is_deleted = 0`, *newParentID).Scan(&active); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				writeError(w, http.StatusNotFound, "parent_not_found", "Parent note not found")
			} else {
				writeError(w, http.StatusInternalServerError, "database_error", "Could not validate parent note")
			}
			return
		}
		if _, err := tx.ExecContext(r.Context(), `UPDATE note_attachments SET parent_id = ?, note_id = ? WHERE id = ?`, *newParentID, *newParentID, attachmentID); err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not move attachment")
			return
		}
	} else {
		if _, err := tx.ExecContext(r.Context(), `UPDATE note_attachments SET parent_id = NULL WHERE id = ?`, attachmentID); err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not move attachment")
			return
		}
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not save attachment position")
		return
	}

	var item Attachment
	var parent sql.NullString
	err = s.db.QueryRowContext(r.Context(), `
		SELECT a.id, a.note_id, a.parent_id, a.blob_sha256, a.file_name, b.media_type, b.size, a.created_at
		FROM note_attachments a
		JOIN blobs b ON b.sha256 = a.blob_sha256
		WHERE a.id = ?
	`, attachmentID).Scan(
		&item.ID, &item.NoteID, &parent, &item.SHA256, &item.FileName,
		&item.MediaType, &item.Size, &item.CreatedAt,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not reload moved attachment")
		return
	}
	if parent.Valid {
		value := parent.String
		item.ParentID = &value
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) downloadAttachment(w http.ResponseWriter, r *http.Request) {
	var item Attachment
	var parent sql.NullString
	var isInline bool
	err := s.db.QueryRowContext(r.Context(), `
		SELECT a.id, a.note_id, a.parent_id, a.blob_sha256, a.file_name, b.media_type, b.size, a.created_at, a.is_inline
		FROM note_attachments a
		JOIN blobs b ON b.sha256 = a.blob_sha256
		LEFT JOIN notes p ON p.id = a.parent_id
		WHERE a.id = ? AND (a.parent_id IS NULL OR (p.id IS NOT NULL AND p.is_deleted = 0))
	`, r.PathValue("id")).Scan(
		&item.ID, &item.NoteID, &parent, &item.SHA256, &item.FileName,
		&item.MediaType, &item.Size, &item.CreatedAt, &isInline,
	)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "attachment_not_found", "Attachment not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not load attachment")
		return
	}
	if parent.Valid {
		value := parent.String
		item.ParentID = &value
	}
	filePath := blobStoragePath(s.blobDir, item.SHA256)
	if filePath == "" {
		writeError(w, http.StatusInternalServerError, "blob_storage_error", "Invalid blob hash")
		return
	}
	file, err := os.Open(filePath)
	if errors.Is(err, os.ErrNotExist) {
		writeError(w, http.StatusNotFound, "blob_missing", "Stored attachment content is missing")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "blob_storage_error", "Could not open attachment")
		return
	}
	defer file.Close()
	var disposition string
	inline := r.URL.Query().Get("inline") == "1" || r.URL.Query().Get("inline") == "true"
	if (inline && item.MediaType == "application/pdf") || (inline && isInline && strings.HasPrefix(item.MediaType, "image/")) {
		disposition = mime.FormatMediaType("inline", map[string]string{"filename": item.FileName})
		if disposition == "" {
			disposition = "inline"
		}
		// The global middleware blocks framing; PDF previews are same-origin
		// and need to be embeddable in the attachment viewer.
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
	} else {
		disposition = mime.FormatMediaType("attachment", map[string]string{"filename": item.FileName})
		if disposition == "" {
			disposition = "attachment"
		}
	}
	w.Header().Set("Content-Disposition", disposition)
	w.Header().Set("Content-Type", item.MediaType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	modifiedAt, _ := time.Parse(time.RFC3339Nano, item.CreatedAt)
	http.ServeContent(w, r, item.FileName, modifiedAt, file)
}

func (s *Server) deleteAttachment(w http.ResponseWriter, r *http.Request) {
	s.blobMu.Lock()
	defer s.blobMu.Unlock()
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not start attachment transaction")
		return
	}
	defer tx.Rollback()
	attachmentID := r.PathValue("id")
	var hashHex string
	if err := tx.QueryRowContext(r.Context(), `SELECT blob_sha256 FROM note_attachments WHERE id = ?`, attachmentID).Scan(&hashHex); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "attachment_not_found", "Attachment not found")
		} else {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not load attachment")
		}
		return
	}
	if _, err := tx.ExecContext(r.Context(), `DELETE FROM note_attachments WHERE id = ?`, attachmentID); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not remove attachment reference")
		return
	}
	var references int64
	if err := tx.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM note_attachments WHERE blob_sha256 = ?`, hashHex).Scan(&references); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not count blob references")
		return
	}
	if references == 0 {
		if _, err := tx.ExecContext(r.Context(), `DELETE FROM blobs WHERE sha256 = ?`, hashHex); err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not remove unreferenced blob metadata")
			return
		}
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not save attachment removal")
		return
	}
	if references == 0 {
		if filePath := blobStoragePath(s.blobDir, hashHex); filePath != "" {
			if err := os.Remove(filePath); err != nil && !errors.Is(err, os.ErrNotExist) {
				slog.Error("remove unreferenced blob file", "sha256", hashHex, "error", err)
			}
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

func safeAttachmentFileName(name string) (string, error) {
	name = strings.TrimSpace(strings.ReplaceAll(name, "\\", "/"))
	name = path.Base(name)
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == "/" {
		return "", errors.New("File name is required")
	}
	if len(name) > 255 {
		return "", errors.New("File name must not exceed 255 bytes")
	}
	return name, nil
}

func blobStoragePath(root, hashHex string) string {
	if len(hashHex) != sha256.Size*2 {
		return ""
	}
	if _, err := hex.DecodeString(hashHex); err != nil {
		return ""
	}
	return filepath.Join(root, hashHex[:2], hashHex)
}

func installBlobFile(tempPath, destination string, expectedSize int64) (bool, error) {
	target, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		info, statErr := os.Stat(destination)
		if statErr != nil {
			return false, statErr
		}
		if info.IsDir() || info.Size() != expectedSize {
			return false, errors.New("existing blob has unexpected size")
		}
		return false, nil
	}
	if err != nil {
		return false, err
	}
	source, err := os.Open(tempPath)
	if err != nil {
		target.Close()
		os.Remove(destination)
		return false, err
	}
	written, copyErr := io.Copy(target, source)
	source.Close()
	if copyErr != nil || written != expectedSize {
		target.Close()
		os.Remove(destination)
		if copyErr != nil {
			return false, copyErr
		}
		return false, errors.New("blob copy size mismatch")
	}
	if err := target.Sync(); err != nil {
		target.Close()
		os.Remove(destination)
		return false, err
	}
	if err := target.Close(); err != nil {
		os.Remove(destination)
		return false, err
	}
	return true, nil
}
