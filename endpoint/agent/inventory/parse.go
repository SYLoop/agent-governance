package inventory

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/pelletier/go-toml/v2"

	contract "github.com/yansigit/agent-governance/contracts/inventory"
)

const maxConfigBytes = 2 << 20

type parsedServer struct {
	name      string
	transport string
	command   string
	disabled  bool
	err       string
}

func parseJSONServers(data []byte, jsonc bool) (map[string]any, error) {
	if jsonc {
		data = stripJSONC(data)
	}
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var root any
	if err := dec.Decode(&root); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, fmt.Errorf("trailing data")
	}
	obj, ok := root.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("config root is not an object")
	}
	return obj, nil
}

func mcpServersFromRoot(root map[string]any) ([]parsedServer, error) {
	raw, ok := root["mcpServers"]
	if !ok {
		return nil, nil
	}
	return parseServerMap(raw)
}

func parseServerMap(raw any) ([]parsedServer, error) {
	obj, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("mcpServers is not an object")
	}
	names := sortedKeys(obj)
	out := make([]parsedServer, 0, len(names))
	for _, name := range names {
		out = append(out, serverFromValue(name, obj[name]))
	}
	return out, nil
}

func serverFromValue(name string, raw any) parsedServer {
	obj, ok := raw.(map[string]any)
	if !ok {
		return parsedServer{name: name, err: fmt.Sprintf("server %q is not an object", name)}
	}
	transport, command, disabled, err := interpretServer(obj)
	if err != nil {
		return parsedServer{name: name, err: fmt.Sprintf("server %q: %s", name, err.Error())}
	}
	return parsedServer{name: name, transport: transport, command: command, disabled: disabled}
}

func interpretServer(obj map[string]any) (transport, commandOrURL string, disabled bool, err error) {
	typeStr, _ := obj["type"].(string)
	endpoint := firstString(obj, "url", "serverUrl")
	command, args, commandErr := commandFields(obj)
	if commandErr != nil {
		return "", "", false, commandErr
	}
	disabled = disabledFlag(obj)

	switch strings.ToLower(typeStr) {
	case "http", "sse", "streamable-http", "remote":
		if endpoint == "" {
			return "", "", false, fmt.Errorf("remote server has no url")
		}
		return contract.TransportHTTP, SanitizeURL(endpoint), disabled, nil
	case "stdio", "local", "":
		if command == "" && endpoint != "" {
			return contract.TransportHTTP, SanitizeURL(endpoint), disabled, nil
		}
		if command == "" {
			return "", "", false, fmt.Errorf("server has no command or url")
		}
		return contract.TransportStdio, FormatCommand(command, args), disabled, nil
	default:
		return "", "", false, fmt.Errorf("unknown transport %q", typeStr)
	}
}

func commandFields(obj map[string]any) (string, []string, error) {
	raw, ok := obj["command"]
	if !ok || raw == nil {
		return "", nil, nil
	}
	switch typed := raw.(type) {
	case string:
		args, err := stringSlice(obj["args"])
		if err != nil {
			return "", nil, err
		}
		return typed, args, nil
	case []any:
		if len(typed) == 0 {
			return "", nil, fmt.Errorf("command is empty")
		}
		parts := make([]string, len(typed))
		for i, item := range typed {
			text, ok := item.(string)
			if !ok {
				return "", nil, fmt.Errorf("command entry %d is not a string", i)
			}
			parts[i] = text
		}
		return parts[0], parts[1:], nil
	default:
		return "", nil, fmt.Errorf("command is not a string or array")
	}
}

func stringSlice(raw any) ([]string, error) {
	if raw == nil {
		return nil, nil
	}
	switch typed := raw.(type) {
	case []string:
		return append([]string(nil), typed...), nil
	case []any:
		out := make([]string, len(typed))
		for i, item := range typed {
			text, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("arg %d is not a string", i)
			}
			out[i] = text
		}
		return out, nil
	default:
		return nil, fmt.Errorf("args is not an array")
	}
}

func disabledFlag(obj map[string]any) bool {
	if value, ok := obj["disabled"].(bool); ok && value {
		return true
	}
	if value, ok := obj["enabled"].(bool); ok && !value {
		return true
	}
	return false
}

func firstString(obj map[string]any, keys ...string) string {
	for _, key := range keys {
		if text, ok := obj[key].(string); ok && text != "" {
			return text
		}
	}
	return ""
}

func parseOpenCode(data []byte) ([]parsedServer, error) {
	root, err := parseJSONServers(data, true)
	if err != nil {
		return nil, err
	}
	raw, ok := root["mcp"]
	if !ok {
		return nil, nil
	}
	mcp, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("mcp is not an object")
	}
	var out []parsedServer
	if serversRaw, ok := mcp["servers"]; ok {
		if servers, isMap := serversRaw.(map[string]any); isMap && !looksLikeServer(servers) {
			for _, name := range sortedKeys(servers) {
				out = append(out, serverFromValue(name, servers[name]))
			}
		} else if looksLikeServer(serversRaw) {
			out = append(out, serverFromValue("servers", serversRaw))
		} else if serversRaw != nil {
			return nil, fmt.Errorf("mcp.servers is not an object")
		}
	}
	for _, name := range sortedKeys(mcp) {
		if name == "servers" || name == "timeout" {
			continue
		}
		if looksLikeServer(mcp[name]) {
			out = append(out, serverFromValue(name, mcp[name]))
		}
	}
	return out, nil
}

func looksLikeServer(raw any) bool {
	obj, ok := raw.(map[string]any)
	if !ok {
		return false
	}
	if _, ok := obj["type"].(string); ok {
		return true
	}
	if _, ok := obj["command"]; ok {
		return true
	}
	if _, ok := obj["url"].(string); ok {
		return true
	}
	if _, ok := obj["serverUrl"].(string); ok {
		return true
	}
	return false
}

func parseTOMLServers(data []byte) (map[string]parsedServer, []string, error) {
	var root map[string]any
	if err := toml.Unmarshal(data, &root); err != nil {
		return nil, nil, err
	}
	disabled := stringList(root["disabled_mcp_servers"])
	raw, ok := root["mcp_servers"]
	if !ok {
		return map[string]parsedServer{}, disabled, nil
	}
	tables, ok := raw.(map[string]any)
	if !ok {
		return nil, nil, fmt.Errorf("mcp_servers is not a table")
	}
	out := make(map[string]parsedServer, len(tables))
	for name, value := range tables {
		obj, ok := value.(map[string]any)
		if !ok {
			out[name] = parsedServer{name: name, err: fmt.Sprintf("server %q is not a table", name)}
			continue
		}
		transport, command, off, err := interpretServer(normalizeTOML(obj))
		if err != nil {
			out[name] = parsedServer{name: name, err: fmt.Sprintf("server %q: %s", name, err.Error())}
			continue
		}
		out[name] = parsedServer{name: name, transport: transport, command: command, disabled: off}
	}
	return out, disabled, nil
}

// normalizeTOML converts go-toml's map[string]interface{} values into the
// map[string]any / []any shapes interpretServer expects.
func normalizeTOML(obj map[string]any) map[string]any {
	out := make(map[string]any, len(obj))
	for key, value := range obj {
		out[key] = normalizeTOMLValue(value)
	}
	return out
}

func normalizeTOMLValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		return normalizeTOML(typed)
	case []any:
		items := make([]any, len(typed))
		for i, item := range typed {
			items[i] = normalizeTOMLValue(item)
		}
		return items
	default:
		return value
	}
}

func stringList(raw any) []string {
	switch typed := raw.(type) {
	case []string:
		return append([]string(nil), typed...)
	case []any:
		var out []string
		for _, item := range typed {
			text, ok := item.(string)
			if ok {
				out = append(out, text)
			}
		}
		return out
	default:
		return nil
	}
}

func sortedKeys(obj map[string]any) []string {
	names := make([]string, 0, len(obj))
	for name := range obj {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
