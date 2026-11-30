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
	value, err := hujson.Parse(old)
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
	if client.Key == "hermes" {
		return mergeHermesServer(old, name, profile)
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
	patch, _ := json.Marshal([]any{map[string]any{"op": "add", "path": pointer + "/" + name, "value": server}})
	if err = value.Patch(patch); err != nil {
		return nil, err
	}
	value.Format()
	return value.Pack(), nil
}

func mergeHermesServer(old []byte, name string, profile profiles.Profile) ([]byte, error) {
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
