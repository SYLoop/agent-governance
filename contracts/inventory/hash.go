package inventory

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
)

// Tool is one MCP tool definition. The hash covers name, description, and
// inputSchema only. Other MCP fields are ignored so they do not look like a
// toolset change.
type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"inputSchema,omitempty"`
}

// HashTools is the SHA-256 hex digest of a tool list.
//
// Tools are ordered by name. Object keys inside each input schema are sorted.
// Array order is preserved. A missing schema is JSON null. The digest does not
// depend on tool order or object-key order in the schema. An empty list hashes
// the empty document (the SHA-256 of zero bytes).
func HashTools(tools []Tool) (string, error) {
	ordered := make([]Tool, len(tools))
	copy(ordered, tools)
	sort.SliceStable(ordered, func(i, j int) bool {
		return ordered[i].Name < ordered[j].Name
	})

	var doc bytes.Buffer
	for _, tool := range ordered {
		if tool.Name == "" {
			return "", fmt.Errorf("tool name is empty")
		}
		schema, err := canonicalSchema(tool.InputSchema)
		if err != nil {
			return "", fmt.Errorf("tool %s schema: %w", tool.Name, err)
		}
		doc.WriteString(tool.Name)
		doc.WriteByte('\n')
		doc.WriteString(tool.Description)
		doc.WriteByte('\n')
		doc.WriteString(schema)
		doc.WriteByte('\n')
	}
	sum := sha256.Sum256(doc.Bytes())
	return hex.EncodeToString(sum[:]), nil
}

func canonicalSchema(raw json.RawMessage) (string, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return "null", nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return "", err
	}
	if dec.More() {
		return "", fmt.Errorf("trailing data")
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(normalizeJSON(v)); err != nil {
		return "", err
	}
	out := bytes.TrimRight(buf.Bytes(), "\n")
	return string(out), nil
}

func normalizeJSON(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for key, val := range t {
			out[key] = normalizeJSON(val)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, val := range t {
			out[i] = normalizeJSON(val)
		}
		return out
	default:
		return v
	}
}
