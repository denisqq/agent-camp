package clients

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/denisqq/agent-camp/installer/profiles"
	"github.com/tailscale/hujson"
	"go.yaml.in/yaml/v3"
)

func nativeJSON(old []byte) (hujson.Value, error) {
	if len(bytes.TrimSpace(old)) == 0 {
		old = []byte("{}")
	}
	// hujson rewrites the parsed buffer in place when the value is later
	// patched or formatted. The installer keeps that buffer as its "before"
	// image and compares it with the file on disk before writing, so the merge
	// must never hand hujson the installer's copy.
	value, err := hujson.Parse(bytes.Clone(old))
	if err != nil {
		return value, fmt.Errorf("invalid JSONC: %w", err)
	}
	if _, ok := value.Value.(*hujson.Object); !ok {
		return value, fmt.Errorf("expected configuration object")
	}
	var validate func(*hujson.Value) error
	validate = func(v *hujson.Value) error {
		switch x := v.Value.(type) {
		case *hujson.Object:
			seen := map[string]bool{}
			for i := range x.Members {
				member := &x.Members[i]
				name := member.Name.Value.(hujson.Literal).String()
				if seen[name] {
					return fmt.Errorf("duplicate configuration key %q", name)
				}
				seen[name] = true
				if err := validate(&member.Value); err != nil {
					return err
				}
			}
		case *hujson.Array:
			for i := range x.Elements {
				if err := validate(&x.Elements[i]); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return value, validate(&value)
}

func mergeNativeServer(old []byte, client Client, name string, profile profiles.Profile) ([]byte, error) {
	return mergeNativeServerInfo(old, client, name, profile, nil, nil)
}

// mergeNativeServerInfo also proves the ownership of an existing entry and
// reports what a reconnect changed through note.
func mergeNativeServerInfo(old []byte, client Client, name string, profile profiles.Profile, launchers []string, note *string) ([]byte, error) {
	if client.Key == "hermes" {
		return mergeHermesServerInfo(old, name, profile, launchers, note)
	}
	if client == Windsurf && old != nil && len(bytes.TrimSpace(old)) == 0 {
		return nil, fmt.Errorf("empty Windsurf configuration, expected a JSON object")
	}
	if client == ZCode && old != nil && !json.Valid(old) {
		return nil, fmt.Errorf("ZCode requires strict JSON")
	}
	value, err := nativeJSON(old)
	if err != nil {
		return nil, err
	}
	var doc map[string]any
	standard := value.Clone()
	standard.Standardize()
	if err = json.Unmarshal(standard.Pack(), &doc); err != nil {
		return nil, err
	}
	var keys []string
	var server any = map[string]any{"command": profile.Launcher, "args": []string{"bridge", "--profile", profile.Name}}
	switch client.Key {
	case "windsurf":
		keys = []string{"mcpServers"}
		server = windsurfServerEntry(profile)
	case "zcode":
		keys = []string{"mcp", "servers"}
		server = zcodeServerEntry(profile)
	case "gemini":
		if strings.Contains(profile.Launcher, "$") {
			return nil, fmt.Errorf("Gemini expands dollar expressions in launcher paths; use a launcher path without dollar signs")
		}
		keys = []string{"mcpServers"}
	case "opencode", "opencode-v2":
		keys = []string{"mcp"}
		mcp, err := objectField(doc, "mcp")
		if err != nil {
			return nil, err
		}
		if client.Key == "opencode" {
			if _, exists := mcp["servers"]; exists {
				return nil, fmt.Errorf("v2 MCP configuration requires opencode-v2")
			}
		} else {
			for key := range mcp {
				if key != "servers" && key != "timeout" {
					return nil, fmt.Errorf("v1 MCP configuration requires opencode")
				}
			}
			keys = append(keys, "servers")
		}
		server = map[string]any{"type": "local", "command": []string{profile.Launcher, "bridge", "--profile", profile.Name}}
	default:
		return nil, fmt.Errorf("unknown native client %q", client.Key)
	}
	// JSON Patch updates only the selected members, retaining comments elsewhere.
	current := doc
	pointer := ""
	for _, key := range keys {
		next, err := objectField(current, key)
		if err != nil {
			return nil, err
		}
		pointer += "/" + key
		if _, exists := current[key]; !exists {
			patch, _ := json.Marshal([]any{map[string]any{"op": "add", "path": pointer, "value": map[string]any{}}})
			if err = value.Patch(patch); err != nil {
				return nil, err
			}
		}
		current = next
	}
	shape := nativeEntryShape(client)
	if existing, exists := current[name]; exists {
		if client == Windsurf {
			return reconnectWindsurf(value, old, name, existing, profile, launchers, note)
		}
		info, err := campOwnedEntry(name, existing, shape, profile, launchers)
		if err != nil {
			return nil, err
		}
		if entry, ok := server.(map[string]any); ok {
			server = carryDisabled(entry, shape, info)
		}
		if note != nil {
			*note = ownershipNote(info, shape, profile)
		}
	}
	patch, _ := json.Marshal([]any{map[string]any{"op": "add", "path": pointer + "/" + name, "value": server}})
	if err = value.Patch(patch); err != nil {
		return nil, err
	}
	if client == Windsurf {
		return value.Pack(), nil
	}
	// ZCode accepts strict JSON. Preserve the spelling and whitespace of
	// unrelated settings, including numbers outside float64 precision.
	if client == ZCode {
		out := value.Pack()
		if !json.Valid(out) {
			return nil, fmt.Errorf("cannot write a strict JSON configuration for ZCode")
		}
		return out, nil
	}
	value.Format()
	return value.Pack(), nil
}

func mergeHermesServer(old []byte, name string, profile profiles.Profile) ([]byte, error) {
	return mergeHermesServerInfo(old, name, profile, nil, nil)
}

// mergeHermesServerInfo also proves the ownership of an existing entry and
// reports what a reconnect changed through note.
func mergeHermesServerInfo(old []byte, name string, profile profiles.Profile, launchers []string, note *string) ([]byte, error) {
	if len(bytes.TrimSpace(old)) == 0 {
		old = []byte("{}")
	}
	var doc yaml.Node
	decoder := yaml.NewDecoder(bytes.NewReader(old))
	if err := decoder.Decode(&doc); err != nil {
		return nil, err
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); err != io.EOF {
		return nil, fmt.Errorf("expected one YAML document")
	}
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("expected YAML configuration mapping")
	}
	var validate func(*yaml.Node) error
	validate = func(n *yaml.Node) error {
		if n.Kind == yaml.AliasNode {
			return fmt.Errorf("YAML aliases require manual configuration")
		}
		if n.Kind == yaml.MappingNode {
			seen := map[string]bool{}
			for i := 0; i < len(n.Content); i += 2 {
				k := n.Content[i]
				if k.Tag != "!!str" || k.Value == "<<" || seen[k.Value] {
					return fmt.Errorf("ambiguous YAML configuration key %q", k.Value)
				}
				seen[k.Value] = true
			}
		}
		for _, child := range n.Content {
			if err := validate(child); err != nil {
				return err
			}
		}
		return nil
	}
	if err := validate(&doc); err != nil {
		return nil, err
	}
	root := doc.Content[0]
	var servers *yaml.Node
	for i := 0; i < len(root.Content); i += 2 {
		if root.Content[i].Value == "mcp_servers" {
			servers = root.Content[i+1]
		}
	}
	if servers == nil {
		servers = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "mcp_servers"}, servers)
	}
	if servers.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("mcp_servers must be a mapping")
	}
	var entry yaml.Node
	if err := entry.Encode(map[string]any{"command": profile.Launcher, "args": []string{"bridge", "--profile", profile.Name}}); err != nil {
		return nil, err
	}
	found := false
	for i := 0; i < len(servers.Content); i += 2 {
		if servers.Content[i].Value == name {
			existing, ok := yamlMapping(servers.Content[i+1])
			if !ok {
				return nil, foreignServerError(name)
			}
			info, err := campOwnedEntry(name, existing, hermesEntryShape(), profile, launchers)
			if err != nil {
				return nil, err
			}
			if note != nil {
				*note = ownershipNote(info, hermesEntryShape(), profile)
			}
			servers.Content[i+1] = &entry
			found = true
			break
		}
	}
	if !found {
		servers.Content = append(servers.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: name}, &entry)
	}
	var out bytes.Buffer
	encoder := yaml.NewEncoder(&out)
	encoder.SetIndent(2)
	if err := encoder.Encode(&doc); err != nil {
		return nil, err
	}
	if err := encoder.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// yamlMapping converts a YAML mapping of scalars and scalar sequences to the
// decoded form campOwnedEntry inspects; any other node is not Camp's shape.
func yamlMapping(node *yaml.Node) (map[string]any, bool) {
	// Tags matter: the shape holds strings only, so an integer, boolean,
	// timestamp or custom-tagged node is not Camp's entry, and neither is a
	// custom-tagged mapping or a non-string key (R9).
	if node == nil || node.Kind != yaml.MappingNode || len(node.Content)%2 != 0 || (node.Tag != "" && node.Tag != "!!map") {
		return nil, false
	}
	out := map[string]any{}
	for i := 0; i < len(node.Content); i += 2 {
		keyNode, value := node.Content[i], node.Content[i+1]
		if keyNode.Kind != yaml.ScalarNode || keyNode.Tag != "!!str" {
			return nil, false
		}
		key := keyNode.Value
		switch value.Kind {
		case yaml.ScalarNode:
			if value.Tag != "!!str" {
				return nil, false
			}
			out[key] = value.Value
		case yaml.SequenceNode:
			if value.Tag != "!!seq" {
				return nil, false
			}
			items := make([]any, 0, len(value.Content))
			for _, item := range value.Content {
				if item.Kind != yaml.ScalarNode || item.Tag != "!!str" {
					return nil, false
				}
				items = append(items, item.Value)
			}
			out[key] = items
		default:
			return nil, false
		}
	}
	return out, true
}
