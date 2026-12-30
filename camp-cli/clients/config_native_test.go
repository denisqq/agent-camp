package clients

import (
	"bytes"
	"encoding/json"
	"go.yaml.in/yaml/v3"
	"os"
	"path/filepath"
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

// nativeContainer returns the top-level MCP container key of a native client.
func nativeContainer(key string) string {
	switch key {
	case "hermes":
		return "mcp_servers"
	case "gemini":
		return "mcpServers"
	default:
		return "mcp"
	}
}

// nativeOwnEntry renders an entry Camp could have written: the given launcher
// with bridge arguments for the given profile, in the client's own shape.
func nativeOwnEntry(key, launcher, profile string) map[string]any {
	if key == "opencode" || key == "opencode-v2" {
		return map[string]any{"type": "local", "command": []any{launcher, "bridge", "--profile", profile}}
	}
	return map[string]any{"command": launcher, "args": []any{"bridge", "--profile", profile}}
}

func nativeConfigPath(key, home string) string {
	switch key {
	case "gemini":
		return filepath.Join(home, ".gemini", "settings.json")
	case "opencode", "opencode-v2":
		return filepath.Join(home, ".config", "opencode", "opencode.jsonc")
	default:
		return filepath.Join(home, ".hermes", "config.yaml")
	}
}

// writeNativeConfig writes a configuration holding only the given own entry.
func writeNativeConfig(t *testing.T, key, home string, entry map[string]any) string {
	t.Helper()
	path := nativeConfigPath(key, home)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	var body []byte
	if key == "hermes" {
		doc := map[string]any{"mcp_servers": map[string]any{"agent-camp": entry}}
		var err error
		body, err = yaml.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(home, ".hermes"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, ".hermes", "SOUL.md"), []byte("# identity\n\n- synthetic.\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	} else if key == "opencode-v2" {
		body = []byte("{\n  \"mcp\": {\"servers\": {\"agent-camp\": " + jsonMarshal(t, entry) + "}}\n}\n")
	} else {
		body = []byte("{\n  \"// keep\": true,\n  \"" + nativeContainer(key) + "\": {\"agent-camp\": " + jsonMarshal(t, entry) + "}\n}\n")
	}
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func jsonMarshal(t *testing.T, value any) string {
	t.Helper()
	body, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func clearNativeEnv(t *testing.T) {
	t.Helper()
	for _, variable := range []string{"XDG_CONFIG_HOME", "GEMINI_CLI_HOME", "OPENCODE_CONFIG", "OPENCODE_CONFIG_DIR", "OPENCODE_CONFIG_CONTENT", "HERMES_HOME", "CAMP_CLIENT_CONFIG_DIR"} {
		t.Setenv(variable, "")
	}
}

// hujson rewrites the buffer it parsed once the value is patched or
// formatted; the installer keeps that buffer as its "before" image, so the
// merge must leave the caller's bytes alone.
func TestNativeMergeLeavesCallerBufferUntouched(t *testing.T) {
	for _, key := range []string{"gemini", "opencode", "opencode-v2", "hermes"} {
		t.Run(key, func(t *testing.T) {
			home := isolatedClientHome(t)
			clearNativeEnv(t)
			launcher := filepath.Join(home, "camp")
			var input []byte
			if key == "hermes" {
				input = []byte("mcp_servers:\n  agent-camp:\n    command: " + launcher + "\n    args: [\"bridge\", \"--profile\", \"old\"]\n")
			} else if key == "opencode-v2" {
				input = []byte("{\n  // keep\n  \"mcp\": {\"servers\": {\"agent-camp\": " + jsonMarshal(t, nativeOwnEntry(key, launcher, "old")) + "}}\n}\n")
			} else {
				input = []byte("{\n  // keep\n  \"" + nativeContainer(key) + "\": {\"agent-camp\": " + jsonMarshal(t, nativeOwnEntry(key, launcher, "old")) + "}\n}\n")
			}
			before := string(input)
			if _, err := mergeNativeServer(input, Client{key}, "agent-camp", testProfile(home)); err != nil {
				t.Fatal(err)
			}
			if string(input) != before {
				t.Fatalf("merge rewrote the caller's buffer:\n%s", input)
			}
		})
	}
}

// A reconnect replaces Camp's own entry (same launcher, another profile)
// instead of failing with "changed during installation; rerun".
func TestNativeReconnectReplacesExistingEntry(t *testing.T) {
	for _, key := range []string{"gemini", "opencode", "opencode-v2", "hermes"} {
		t.Run(key, func(t *testing.T) {
			home := isolatedClientHome(t)
			clearNativeEnv(t)
			work := t.TempDir()
			t.Chdir(work)
			launcher := filepath.Join(home, "camp")
			writeFile(t, launcher, "synthetic-launcher")
			path := writeNativeConfig(t, key, home, nativeOwnEntry(key, launcher, "old"))
			profile := testProfile(home)
			for i := 0; i < 2; i++ {
				if _, err := Install(Client{key}, Scope{Root: work}, profile, ""); err != nil {
					t.Fatalf("reconnect %d: %v", i, err)
				}
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(raw), "/old") || strings.Count(string(raw), "agent-camp") != 1 {
				t.Fatalf("stale entry kept or duplicated:\n%s", raw)
			}
			if key == "hermes" {
				var doc struct {
					MCPServers map[string]struct {
						Command string   `yaml:"command"`
						Args    []string `yaml:"args"`
					} `yaml:"mcp_servers"`
				}
				if err := yaml.Unmarshal(raw, &doc); err != nil {
					t.Fatal(err)
				}
				entry, ok := doc.MCPServers["agent-camp"]
				if !ok || entry.Command != launcher || !reflect.DeepEqual(entry.Args, []string{"bridge", "--profile", "local"}) {
					t.Fatalf("hermes entry not updated: %+v", doc.MCPServers)
				}
				return
			}
			doc, err := nativeDocument(raw)
			if err != nil {
				t.Fatal(err)
			}
			servers, ok := doc[nativeContainer(key)].(map[string]any)
			if !ok {
				t.Fatalf("%s is not an object", nativeContainer(key))
			}
			if key == "opencode-v2" {
				if servers, ok = servers["servers"].(map[string]any); !ok {
					t.Fatal("mcp.servers is not an object")
				}
			}
			entry, ok := servers["agent-camp"].(map[string]any)
			if !ok {
				t.Fatal("agent-camp entry missing")
			}
			if key == "opencode" || key == "opencode-v2" {
				if !reflect.DeepEqual(entry["command"], []any{launcher, "bridge", "--profile", "local"}) {
					t.Fatalf("command array not updated: %v", entry["command"])
				}
			} else if entry["command"] != launcher || !reflect.DeepEqual(entry["args"], []any{"bridge", "--profile", "local"}) {
				t.Fatalf("entry not updated: %v", entry)
			}
		})
	}
}
