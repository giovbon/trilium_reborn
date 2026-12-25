package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

const (
	currentDocumentVersion = 1
	maxDocumentNodes       = 10_000
	maxDocumentDepth       = 32
)

type documentValidationState struct {
	nodes    int
	text     strings.Builder
	lastByte byte
}

func validateAndProjectDocument(raw json.RawMessage) (json.RawMessage, string, error) {
	if len(raw) == 0 || len(raw) > maxNoteContentBytes {
		return nil, "", fmt.Errorf("document must be between 1 byte and %d bytes", maxNoteContentBytes)
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, raw); err != nil {
		return nil, "", fmt.Errorf("document must be valid JSON: %w", err)
	}
	state := &documentValidationState{}
	if err := validateDocumentNode(compact.Bytes(), "root", 1, state); err != nil {
		return nil, "", err
	}
	projection := strings.TrimRight(state.text.String(), "\n")
	if len(projection) > maxNoteContentBytes {
		return nil, "", fmt.Errorf("plain-text projection exceeds the %d-byte limit", maxNoteContentBytes)
	}
	return json.RawMessage(compact.Bytes()), projection, nil
}

func validateDocumentNode(raw []byte, context string, depth int, state *documentValidationState) error {
	if depth > maxDocumentDepth {
		return fmt.Errorf("document nesting exceeds %d levels", maxDocumentDepth)
	}
	state.nodes++
	if state.nodes > maxDocumentNodes {
		return fmt.Errorf("document contains more than %d nodes", maxDocumentNodes)
	}
	object := make(map[string]json.RawMessage)
	if err := json.Unmarshal(raw, &object); err != nil || object == nil {
		return fmt.Errorf("document node must be a JSON object")
	}
	var nodeType string
	if err := json.Unmarshal(object["type"], &nodeType); err != nil || nodeType == "" {
		return fmt.Errorf("document node requires a string type")
	}

	allowed := []string{"type"}
	switch nodeType {
	case "doc", "paragraph", "bulletList", "listItem", "blockquote":
		allowed = append(allowed, "content")
	case "heading", "orderedList", "codeBlock", "image":
		allowed = append(allowed, "attrs", "content")
	case "text":
		allowed = append(allowed, "text", "marks")
	case "hardBreak", "horizontalRule":
	default:
		return fmt.Errorf("unsupported document node type %q", nodeType)
	}
	if err := rejectDocumentKeys(object, allowed...); err != nil {
		return fmt.Errorf("invalid %s node: %w", nodeType, err)
	}

	switch nodeType {
	case "doc":
		if context != "root" {
			return fmt.Errorf("doc node is only valid at the document root")
		}
		children, err := documentChildren(object, true)
		if err != nil {
			return err
		}
		if len(children) == 0 {
			return fmt.Errorf("document must contain at least one block")
		}
		for _, child := range children {
			if err := validateDocumentNode(child, "block", depth+1, state); err != nil {
				return err
			}
		}
	case "paragraph", "heading":
		if context != "block" {
			return fmt.Errorf("%s node is only valid in a block position", nodeType)
		}
		if nodeType == "heading" {
			if err := validateDocumentAttrs(object, nodeType); err != nil {
				return err
			}
		}
		children, err := documentChildren(object, false)
		if err != nil {
			return err
		}
		for _, child := range children {
			if err := validateDocumentNode(child, "inline", depth+1, state); err != nil {
				return err
			}
		}
		appendDocumentNewline(state)
	case "codeBlock":
		if context != "block" {
			return fmt.Errorf("codeBlock node is only valid in a block position")
		}
		if err := validateDocumentAttrs(object, nodeType); err != nil {
			return err
		}
		children, err := documentChildren(object, false)
		if err != nil {
			return err
		}
		for _, child := range children {
			if err := validateDocumentNode(child, "codeInline", depth+1, state); err != nil {
				return err
			}
		}
		appendDocumentNewline(state)
	case "bulletList", "orderedList":
		if context != "block" {
			return fmt.Errorf("%s node is only valid in a block position", nodeType)
		}
		if nodeType == "orderedList" {
			if err := validateDocumentAttrs(object, nodeType); err != nil {
				return err
			}
		}
		children, err := documentChildren(object, true)
		if err != nil {
			return err
		}
		for _, child := range children {
			if err := validateDocumentNode(child, "listItem", depth+1, state); err != nil {
				return err
			}
		}
		appendDocumentNewline(state)
	case "listItem":
		if context != "listItem" {
			return fmt.Errorf("listItem node must be inside a list")
		}
		children, err := documentChildren(object, true)
		if err != nil {
			return err
		}
		var firstChild map[string]json.RawMessage
		if err := json.Unmarshal(children[0], &firstChild); err != nil {
			return fmt.Errorf("listItem must begin with a paragraph")
		}
		var firstType string
		if err := json.Unmarshal(firstChild["type"], &firstType); err != nil || firstType != "paragraph" {
			return fmt.Errorf("listItem must begin with a paragraph")
		}
		for _, child := range children {
			if err := validateDocumentNode(child, "block", depth+1, state); err != nil {
				return err
			}
		}
		appendDocumentNewline(state)
	case "blockquote":
		if context != "block" {
			return fmt.Errorf("blockquote node is only valid in a block position")
		}
		children, err := documentChildren(object, true)
		if err != nil {
			return err
		}
		for _, child := range children {
			if err := validateDocumentNode(child, "block", depth+1, state); err != nil {
				return err
			}
		}
		appendDocumentNewline(state)
	case "horizontalRule":
		if context != "block" {
			return fmt.Errorf("horizontalRule node is only valid in a block position")
		}
		appendDocumentNewline(state)
	case "text":
		if context != "inline" && context != "codeInline" {
			return fmt.Errorf("text node is only valid in inline content")
		}
		var value string
		if err := json.Unmarshal(object["text"], &value); err != nil || value == "" {
			return fmt.Errorf("text node requires non-empty text")
		}
		if context == "codeInline" && len(object["marks"]) > 0 {
			return fmt.Errorf("codeBlock text cannot contain marks")
		}
		if context != "codeInline" {
			if err := validateDocumentMarks(object["marks"]); err != nil {
				return err
			}
		}
		state.text.WriteString(value)
		state.lastByte = value[len(value)-1]
	case "image":
		if context != "inline" { return fmt.Errorf("image node is only valid in inline content") }
		if err := validateDocumentAttrs(object, nodeType); err != nil { return err }
		attrs := make(map[string]json.RawMessage)
		_ = json.Unmarshal(object["attrs"], &attrs)
		if rawAlt, ok := attrs["alt"]; ok {
			var alt string
			if err := json.Unmarshal(rawAlt, &alt); err != nil || len(alt) > 500 { return fmt.Errorf("image alt must be a string of at most 500 bytes") }
			state.text.WriteString(alt)
			if alt != "" { state.lastByte = alt[len(alt)-1] }
		}
	case "hardBreak":
		if context != "inline" {
			return fmt.Errorf("hardBreak node is only valid in inline content")
		}
		state.text.WriteByte('\n')
		state.lastByte = '\n'
	}
	return nil
}

func documentChildren(object map[string]json.RawMessage, required bool) ([]json.RawMessage, error) {
	raw, exists := object["content"]
	if !exists {
		if required {
			return nil, fmt.Errorf("node requires a content array")
		}
		return nil, nil
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, fmt.Errorf("content must be an array, not null")
	}
	var children []json.RawMessage
	if err := json.Unmarshal(raw, &children); err != nil || children == nil {
		return nil, fmt.Errorf("content must be an array")
	}
	if required && len(children) == 0 {
		return nil, fmt.Errorf("node must contain at least one child")
	}
	return children, nil
}

func validateDocumentAttrs(object map[string]json.RawMessage, nodeType string) error {
	raw, exists := object["attrs"]
	if !exists {
		return nil
	}
	attrs := make(map[string]json.RawMessage)
	if err := json.Unmarshal(raw, &attrs); err != nil || attrs == nil {
		return fmt.Errorf("%s attrs must be an object", nodeType)
	}
	switch nodeType {
	case "heading":
		if err := rejectDocumentKeys(attrs, "level"); err != nil {
			return err
		}
		if levelRaw, ok := attrs["level"]; ok {
			var level int
			if err := json.Unmarshal(levelRaw, &level); err != nil || level < 1 || level > 6 {
				return fmt.Errorf("heading level must be an integer from 1 to 6")
			}
		}
	case "orderedList":
		if err := rejectDocumentKeys(attrs, "start"); err != nil {
			return err
		}
		if startRaw, ok := attrs["start"]; ok {
			var start int
			if err := json.Unmarshal(startRaw, &start); err != nil || start < 1 {
				return fmt.Errorf("orderedList start must be a positive integer")
			}
		}
	case "image":
		if err := rejectDocumentKeys(attrs, "attachmentId", "alt", "title"); err != nil { return err }
		var attachmentID string
		if err := json.Unmarshal(attrs["attachmentId"], &attachmentID); err != nil || attachmentID == "" || len(attachmentID) > 128 { return fmt.Errorf("image requires a valid attachmentId") }
		for _, key := range []string{"alt", "title"} {
			if raw, ok := attrs[key]; ok && !bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
				var value string
				if err := json.Unmarshal(raw, &value); err != nil || len(value) > 500 { return fmt.Errorf("image %s must be a string of at most 500 bytes", key) }
			}
		}
	case "codeBlock":
		if err := rejectDocumentKeys(attrs, "language"); err != nil {
			return err
		}
		if languageRaw, ok := attrs["language"]; ok {
			var language string
			if err := json.Unmarshal(languageRaw, &language); err != nil || len(language) > 40 {
				return fmt.Errorf("codeBlock language must be a string of at most 40 bytes")
			}
		}
	}
	return nil
}

func validateDocumentMarks(raw json.RawMessage) error {
	if len(raw) == 0 {
		return nil
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return fmt.Errorf("marks must be an array, not null")
	}
	var marks []json.RawMessage
	if err := json.Unmarshal(raw, &marks); err != nil || marks == nil {
		return fmt.Errorf("marks must be an array")
	}
	seen := make(map[string]struct{}, len(marks))
	for _, rawMark := range marks {
		mark := make(map[string]json.RawMessage)
		if err := json.Unmarshal(rawMark, &mark); err != nil || mark == nil {
			return fmt.Errorf("mark must be a JSON object")
		}

		var markType string
		if err := json.Unmarshal(mark["type"], &markType); err != nil || markType == "" {
			return fmt.Errorf("mark requires a string type")
		}
		switch markType {
		case "bold", "italic", "strike", "code":
			if err := rejectDocumentKeys(mark, "type"); err != nil {
				return err
			}
		case "internalLink":
			if err := rejectDocumentKeys(mark, "type", "attrs"); err != nil {
				return err
			}
			var attrs map[string]json.RawMessage
			if err := json.Unmarshal(mark["attrs"], &attrs); err != nil || attrs == nil {
				return fmt.Errorf("internalLink requires attrs")
			}
			if err := rejectDocumentKeys(attrs, "noteId"); err != nil {
				return err
			}
			var id string
			if err := json.Unmarshal(attrs["noteId"], &id); err != nil || !validNoteID(id) {
				return fmt.Errorf("invalid internalLink noteId")
			}
		default:
			return fmt.Errorf("unsupported document mark %q", markType)
		}
		if _, exists := seen[markType]; exists {
			return fmt.Errorf("duplicate document mark %q", markType)
		}
		seen[markType] = struct{}{}
	}
	if _, hasCode := seen["code"]; hasCode && len(seen) > 1 {
		return fmt.Errorf("code mark cannot be combined with other marks")
	}
	return nil
}

func rejectDocumentKeys(object map[string]json.RawMessage, allowed ...string) error {
	allow := make(map[string]struct{}, len(allowed))
	for _, key := range allowed {
		allow[key] = struct{}{}
	}
	for key := range object {
		if _, ok := allow[key]; !ok {
			return fmt.Errorf("unsupported field %q", key)
		}
	}
	return nil
}

func appendDocumentNewline(state *documentValidationState) {
	if state.lastByte != '\n' {
		state.text.WriteByte('\n')
		state.lastByte = '\n'
	}
}
