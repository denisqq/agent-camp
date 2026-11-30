package clients

import (
	"bytes"
	"go.yaml.in/yaml/v3"
	"reflect"
	"strings"
	"testing"
)

func TestNativeConfigPreservesForeignSettings(t *testing.T) {
	for _, key := range []string{"hermes", "gemini", "opencode", "opencode-v2"} {
		t.Run(key, func(t *testing.T) {
			old := []byte("{\n// retain comment\n\"theme\": \"dark\",\n}")
			if key == "hermes" {
				old = []byte("# retain comment\nmodel: example\nmcp_servers:\n  other:\n    command: other\n")
			}
			profile := testProfile(t.TempDir())
			first, err := mergeNativeServer(old, Client{key}, "agent-camp", profile)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(first), "retain comment") || !strings.Contains(string(first), "agent-camp") {
				t.Fatal(string(first))
			}
			second, err := mergeNativeServer(first, Client{key}, "agent-camp", profile)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(first, second) {
				t.Fatal("repeat install changed native configuration")
			}
			var doc map[string]any
			if key == "hermes" {
				if err := yaml.Unmarshal(second, &doc); err != nil {
					t.Fatal(err)
				}
			} else {
				var err error
				doc, err = nativeDocument(second)
				if err != nil {
					t.Fatal(err)
				}
			}
			container := "mcpServers"
			if key == "hermes" {
				container = "mcp_servers"
			}
			if key == "opencode" || key == "opencode-v2" {
				container = "mcp"
			}
			servers := doc[container].(map[string]any)
			if key == "opencode-v2" {
				servers = servers["servers"].(map[string]any)
			}
			entry := servers["agent-camp"].(map[string]any)
			if key == "opencode" || key == "opencode-v2" {
				if !reflect.DeepEqual(entry["command"], []any{profile.Launcher, "bridge", "--profile", "local"}) {
					t.Fatal(entry)
				}
			} else {
				if entry["command"] != profile.Launcher || !reflect.DeepEqual(entry["args"], []any{"bridge", "--profile", "local"}) {
					t.Fatal(entry)
				}
			}
			if strings.Count(string(second), "agent-camp") != 1 {
				t.Fatal(string(second))
			}
			if key == "hermes" && (!strings.Contains(string(second), "example") || !strings.Contains(string(second), "other")) {
				t.Fatal(string(second))
			}
		})
	}
}

func TestNativeConfigRejectsAmbiguity(t *testing.T) {
	for _, tc := range []struct{ key, body string }{
		{"hermes", "mcp_servers: {}\nmcp_servers: {}\n"},
		{"hermes", "base: &base {}\nmcp_servers: *base\n"},
		{"gemini", `{"mcpServers":{},"mcpServers":{}}`},
		{"gemini", `{"mcpServers":[]}`},
		{"opencode", `{"mcp":{"servers":{}}}`},
		{"opencode-v2", `{"mcp":{"other":{"type":"local","command":["other"]}}}`},
	} {
		if _, err := mergeNativeServer([]byte(tc.body), Client{tc.key}, "agent-camp", testProfile(t.TempDir())); err == nil {
			t.Fatalf("accepted %s: %s", tc.key, tc.body)
		}
	}
}

func TestNativeRejectsInterpolatedLauncher(t *testing.T) {
	p := testProfile(t.TempDir())
	p.Launcher += "/$HOME/camp"
	if _, err := mergeNativeServer(nil, Client{"gemini"}, "agent-camp", p); err == nil {
		t.Fatal("accepted interpolated launcher")
	}
}
