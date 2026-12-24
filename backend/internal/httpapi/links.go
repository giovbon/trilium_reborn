package httpapi

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

// updateLinksToNote rewrites the visible text of every internalLink mark that
// points to noteID, so links stored in other documents follow title changes.
func (s *Server) updateLinksToNote(ctx context.Context, tx *sql.Tx, noteID, title string) error {
	rows, err := tx.QueryContext(ctx, `
		SELECT id, document_json FROM notes
		WHERE document_json IS NOT NULL
		AND EXISTS (
			SELECT 1 FROM json_tree(notes.document_json) j
			WHERE j.type = 'object'
			AND json_extract(CASE WHEN j.type = 'object' THEN j.value ELSE '{}' END, '$.type') = 'internalLink'
			AND json_extract(CASE WHEN j.type = 'object' THEN j.value ELSE '{}' END, '$.attrs.noteId') = ?
		)
	`, noteID)
	if err != nil {
		return err
	}

	type linkedNote struct {
		id       string
		document string
	}
	var candidates []linkedNote
	for rows.Next() {
		var item linkedNote
		if err := rows.Scan(&item.id, &item.document); err != nil {
			rows.Close()
			return err
		}
		candidates = append(candidates, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}

	updatedAt := time.Now().UTC().Format(time.RFC3339Nano)
	for _, candidate := range candidates {
		rewritten, changed, err := rewriteInternalLinks(json.RawMessage(candidate.document), noteID, title)
		if err != nil {
			return err
		}
		if !changed {
			continue
		}
		validated, projection, err := validateAndProjectDocument(rewritten)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE notes SET content = ?, document_json = ?, updated_at = ? WHERE id = ?
		`, projection, string(validated), updatedAt, candidate.id); err != nil {
			return err
		}
	}
	return nil
}

func rewriteInternalLinks(raw json.RawMessage, noteID, title string) (json.RawMessage, bool, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var root any
	if err := decoder.Decode(&root); err != nil {
		return raw, false, err
	}
	changed, err := rewriteInternalLinkNode(root, noteID, title)
	if err != nil || !changed {
		return raw, changed, err
	}
	rewritten, err := json.Marshal(root)
	if err != nil {
		return raw, false, err
	}
	return rewritten, true, nil
}

func rewriteInternalLinkNode(value any, noteID, title string) (bool, error) {
	switch node := value.(type) {
	case map[string]any:
		changed := false
		if nodeType, _ := node["type"].(string); nodeType == "text" {
			if marks, ok := node["marks"].([]any); ok && hasInternalLinkMark(marks, noteID) {
				if text, _ := node["text"].(string); text != title {
					node["text"] = title
					changed = true
				}
			}
		}
		if children, ok := node["content"].([]any); ok {
			for _, child := range children {
				childChanged, err := rewriteInternalLinkNode(child, noteID, title)
				if err != nil {
					return changed, err
				}
				if childChanged {
					changed = true
				}
			}
		}
		return changed, nil
	case []any:
		changed := false
		for _, child := range node {
			childChanged, err := rewriteInternalLinkNode(child, noteID, title)
			if err != nil {
				return changed, err
			}
			if childChanged {
				changed = true
			}
		}
		return changed, nil
	default:
		return false, nil
	}
}

func hasInternalLinkMark(marks []any, noteID string) bool {
	for _, rawMark := range marks {
		mark, ok := rawMark.(map[string]any)
		if !ok || mark["type"] != "internalLink" {
			continue
		}
		attrs, ok := mark["attrs"].(map[string]any)
		if !ok {
			continue
		}
		if id, _ := attrs["noteId"].(string); id == noteID {
			return true
		}
	}
	return false
}
