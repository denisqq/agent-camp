package clients

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/denisqq/agent-camp/installer/profiles"
	"go.yaml.in/yaml/v3"
)

// matrixPath describes one configuration path that lives in #18.
type matrixPath struct {
	key       string
	client    Client
	project   bool   // Claude Code project scope: the file lives in the task directory
	array     bool   // OpenCode: command is an array
	codex     bool   // Codex: TOML table
	yaml      bool   // Hermes: YAML mapping
	container string // JSON container key
	nested    bool   // OpenCode v2: mcp.servers
}

var matrixPathList = []matrixPath{
	{key: "claude-code", client: ClaudeCode, project: true, container: "mcpServers"},
	{key: "cursor", client: Cursor, container: "mcpServers"},
	{key: "codex", client: Codex, codex: true},
	{key: "zcode", client: ZCode, container: "mcp", nested: true},
	{key: "windsurf", client: Windsurf, container: "mcpServers"},
	{key: "cline", client: Cline, container: "mcpServers"},
	{key: "gemini", client: Gemini, container: "mcpServers"},
	{key: "opencode", client: OpenCode, array: true, container: "mcp"},
	{key: "opencode-v2", client: OpenCodeV2, array: true, container: "mcp", nested: true},
	{key: "hermes", client: Hermes, yaml: true},
}

func bridgeList(profile string) []string { return []string{"bridge", "--profile", profile} }

func (p matrixPath) configPath(home, work string) string {
	switch p.key {
	case "claude-code":
		return filepath.Join(work, ".mcp.json")
	case "cursor":
		return filepath.Join(home, ".cursor", "mcp.json")
	case "codex":
		return filepath.Join(home, ".codex", "config.toml")
	case "zcode":
		return filepath.Join(home, ".zcode", "cli", "config.json")
	case "windsurf":
		return filepath.Join(home, ".codeium", "windsurf", "mcp_config.json")
	case "cline":
		return clineConfigPath(home)
	case "gemini":
		return filepath.Join(home, ".gemini", "settings.json")
	case "opencode", "opencode-v2":
		return filepath.Join(home, ".config", "opencode", "opencode.jsonc")
	default:
		return filepath.Join(home, ".hermes", "config.yaml")
	}
}

// ancillary lists what a refusal must leave unwritten besides the file itself.
func (p matrixPath) ancillary(home, work string) []string {
	out := []string{p.configPath(home, work) + ".camp-backup"}
	switch p.key {
	case "claude-code":
		out = append(out, filepath.Join(work, ".claude"))
	case "cursor":
		base := filepath.Join(home, ".cursor")
		out = append(out, filepath.Join(base, "hooks.json"), filepath.Join(base, "hooks"), filepath.Join(base, "rules"), filepath.Join(base, "skills"))
	case "codex":
		out = append(out, filepath.Join(home, ".codex", "AGENTS.md"), filepath.Join(home, ".agents"))
	case "zcode":
		out = append(out, filepath.Join(home, ".zcode", "AGENTS.md"), filepath.Join(home, ".zcode", "skills"))
	case "windsurf":
		root := filepath.Join(home, ".codeium", "windsurf")
		out = append(out, filepath.Join(root, "memories", "global_rules.md"), filepath.Join(root, "skills"))
	case "cline":
		out = append(out, filepath.Join(home, ".cline", "rules"), filepath.Join(home, ".cline", "skills"))
	case "gemini":
		out = append(out, filepath.Join(home, ".gemini", "GEMINI.md"), filepath.Join(home, ".gemini", "skills"))
	case "opencode", "opencode-v2":
		out = append(out, filepath.Join(home, ".config", "opencode", "AGENTS.md"), filepath.Join(home, ".config", "opencode", "skills"))
	case "hermes":
		out = append(out, filepath.Join(home, ".hermes", "skills"))
	}
	return out
}

// render produces the Camp-shaped entry text for the path; extra is a map of
// surplus keys (JSON/YAML) or one extra TOML line (Codex).
func (p matrixPath) render(command string, args []string, extra any) string {
	if p.codex {
		line, _ := extra.(string)
		quoted := make([]string, 0, len(args))
		for _, item := range args {
			quoted = append(quoted, "\""+item+"\"")
		}
		return "[mcp_servers.agent-camp]\ncommand = \"" + command + "\"\nargs = [" + strings.Join(quoted, ", ") + "]\n" + line
	}
	entry := map[string]any{}
	if extras, ok := extra.(map[string]any); ok {
		for key, value := range extras {
			entry[key] = value
		}
	}
	if p.array {
		entry["type"] = "local"
		entry["command"] = append([]any{command}, toAny(args)...)
	} else {
		if !p.yaml && p.key != "cline" && p.key != "gemini" && p.key != "zcode" && p.key != "windsurf" {
			entry["type"] = "stdio"
		}
		entry["command"] = command
		entry["args"] = toAny(args)
	}
	if p.yaml {
		body, err := yaml.Marshal(entry)
		if err != nil {
			panic(err)
		}
		return "    " + strings.ReplaceAll(strings.TrimSpace(string(body)), "\n", "\n    ")
	}
	body, err := json.Marshal(entry)
	if err != nil {
		panic(err)
	}
	return string(body)
}

func (p matrixPath) wrap(entry string) string {
	if p.codex {
		return "model = \"x\"\n" + entry
	}
	if p.yaml {
		return "model: example\nmcp_servers:\n  agent-camp:\n" + entry + "\n"
	}
	if p.nested {
		return "{\n  \"theme\": \"dark\",\n  \"mcp\": {\"servers\": {\"other\": {\"command\": \"other\"}, \"agent-camp\": " + entry + "}}\n}\n"
	}
	return "{\n  \"theme\": \"dark\",\n  \"" + p.container + "\": {\"other\": {\"command\": \"other\"}, \"agent-camp\": " + entry + "}\n}\n"
}

func (p matrixPath) write(t *testing.T, home, work string, entry string) (config, original string) {
	t.Helper()
	config = p.configPath(home, work)
	original = p.wrap(entry)
	writeFile(t, config, original)
	if p.yaml {
		writeFile(t, filepath.Join(home, ".hermes", "SOUL.md"), "# identity\n\n- synthetic.\n")
	}
	return config, original
}

func (p matrixPath) install(home, work string, profile profiles.Profile) (InstallResult, error) {
	if p.project {
		return Install(p.client, Scope{Project: true, Root: work}, profile, "")
	}
	return Install(p.client, Scope{Root: work}, profile, "")
}

// read returns the command path and arguments of the agent-camp entry in a
// normalized form, plus the raw file.
func (p matrixPath) read(t *testing.T, home, work string) (command string, args []string, raw string) {
	t.Helper()
	raw = readRaw(t, p.configPath(home, work))
	switch {
	case p.codex:
		inTable := false
		for _, line := range strings.Split(raw, "\n") {
			trim := strings.TrimSpace(line)
			if strings.HasPrefix(trim, "[") {
				inTable = trim == "[mcp_servers.agent-camp]"
				continue
			}
			if !inTable {
				continue
			}
			switch {
			case strings.HasPrefix(trim, "command = "):
				command = strings.Trim(strings.TrimSpace(strings.TrimPrefix(trim, "command = ")), `"`)
			case strings.HasPrefix(trim, "args = "):
				for _, part := range strings.Split(strings.Trim(strings.TrimSpace(strings.TrimPrefix(trim, "args = ")), "[]"), ",") {
					if item := strings.Trim(strings.TrimSpace(part), `"`); item != "" {
						args = append(args, item)
					}
				}
			}
		}
		if strings.Count(raw, "[mcp_servers.agent-camp]") != 1 {
			t.Fatalf("table missing or duplicated in %s:\n%s", p.configPath(home, work), raw)
		}
		return command, args, raw
	case p.yaml:
		var doc struct {
			MCPServers map[string]map[string]any `yaml:"mcp_servers"`
		}
		if err := yaml.Unmarshal([]byte(raw), &doc); err != nil {
			t.Fatal(err)
		}
		entry, ok := doc.MCPServers["agent-camp"]
		if !ok {
			t.Fatalf("agent-camp entry missing in %s:\n%s", p.configPath(home, work), raw)
		}
		// The key set is checked too, not only the command.
		if len(entry) > 2 {
			t.Fatalf("unexpected keys in hermes entry: %v", entry)
		}
		command, _ = entry["command"].(string)
		if items, ok := entry["args"].([]any); ok {
			args = anyStrings(items)
		}
		return command, args, raw
	default:
		doc, err := nativeDocument([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		servers, ok := doc[p.container].(map[string]any)
		if !ok {
			t.Fatalf("%s is not an object in %s:\n%s", p.container, p.configPath(home, work), raw)
		}
		if p.nested {
			if servers, ok = servers["servers"].(map[string]any); !ok {
				t.Fatalf("servers is not an object in %s", p.configPath(home, work))
			}
		}
		entry, ok := servers["agent-camp"].(map[string]any)
		if !ok {
			t.Fatalf("agent-camp entry missing in %s:\n%s", p.configPath(home, work), raw)
		}
		command, args := normalizeEntry(entry)
		return command, args, raw
	}
}

func normalizeEntry(entry map[string]any) (string, []string) {
	if items, ok := entry["command"].([]any); ok {
		command, _ := items[0].(string)
		return command, anyStrings(items[1:])
	}
	command, _ := entry["command"].(string)
	args, _ := entry["args"].([]any)
	return command, anyStrings(args)
}

func toAny(items []string) []any {
	out := make([]any, 0, len(items))
	for _, item := range items {
		out = append(out, item)
	}
	return out
}

func anyStrings(items []any) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		out = append(out, item.(string))
	}
	return out
}

func readRaw(t *testing.T, path string) string {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

// launcherFile creates the synthetic current launcher and returns its path.
func launcherFile(t *testing.T, home string) string {
	t.Helper()
	path := filepath.Join(home, "camp")
	writeFile(t, path, "synthetic-launcher-v1")
	return path
}

// registerLauncher records a profile whose launcher is the given path. The
// credential reference points at nothing: ownership never reads credentials.
func registerLauncher(t *testing.T, launcher string) {
	t.Helper()
	store := profiles.Store{Dir: profiles.DefaultDir()}
	profile := profiles.Profile{Name: "old", ServerURL: "http://127.0.0.1:8090", CredentialRef: "synthetic-missing-reference", Launcher: launcher}
	if err := store.Save(profile); err != nil {
		t.Fatal(err)
	}
}

type matrixCase struct {
	name     string
	command  func(t *testing.T, home, launcher string) string // nil: the current launcher
	args     []string                                         // nil: bridge --profile local
	extra    any                                              // surplus content
	register func(t *testing.T, home, launcher string)        // registers the fixture's command path first
	refused  bool
	detail   []string // substrings expected in Detail when accepted
	only     string   // restrict to one path key
}

func TestOwnershipMatrix(t *testing.T) {
	cases := []matrixCase{
		{name: "wrong arguments", args: []string{"serve", "x"}, refused: true},
		{name: "extra settings", extra: "env", refused: true},
		{name: "foreign command with bridge arguments", command: func(t *testing.T, home, _ string) string {
			path := filepath.Join(home, "wrapper.sh")
			writeFile(t, path, "#!/bin/sh\n")
			return path
		}, refused: true},
		{name: "unregistered old path", command: func(*testing.T, string, string) string { return "/opt/old-camp" }, refused: true},
		{name: "directory as command", command: func(t *testing.T, home, _ string) string {
			path := filepath.Join(home, "dir-camp")
			if err := os.MkdirAll(path, 0o755); err != nil {
				t.Fatal(err)
			}
			return path
		}, refused: true},
		{name: "symlink as command", command: func(t *testing.T, home, launcher string) string {
			path := filepath.Join(home, "link-camp")
			if err := os.Symlink(launcher, path); err != nil {
				t.Fatal(err)
			}
			return path
		}, refused: true},
		{name: "same launcher in place"},
		{name: "registered other launcher", command: func(t *testing.T, home, _ string) string {
			path := filepath.Join(home, "old", "camp")
			writeFile(t, path, "synthetic-launcher-v0")
			return path
		}, args: bridgeList("old"), register: func(t *testing.T, home, _ string) {
			registerLauncher(t, filepath.Join(home, "old", "camp"))
		}, detail: []string{`profile "old"`}},
		{name: "moved launcher same bytes", command: func(t *testing.T, home, _ string) string {
			path := filepath.Join(home, "moved", "camp")
			writeFile(t, path, "synthetic-launcher-v1")
			return path
		}, detail: []string{"launcher path"}},
		{name: "moved and upgraded launcher", command: func(t *testing.T, home, _ string) string {
			path := filepath.Join(home, "moved", "camp")
			writeFile(t, path, "synthetic-launcher-v2")
			return path
		}, refused: true},
		{name: "moved and upgraded launcher, registered", command: func(t *testing.T, home, _ string) string {
			path := filepath.Join(home, "moved", "camp")
			writeFile(t, path, "synthetic-launcher-v2")
			return path
		}, register: func(t *testing.T, home, _ string) {
			registerLauncher(t, filepath.Join(home, "moved", "camp"))
		}, detail: []string{"launcher path"}},
	}
	for _, path := range matrixPathList {
		for _, test := range cases {
			if test.only != "" && test.only != path.key {
				continue
			}
			t.Run(path.key+"/"+test.name, func(t *testing.T) {
				clearNativeEnv(t)
				home := isolatedClientHome(t)
				work := t.TempDir()
				t.Chdir(work)
				launcher := launcherFile(t, home)
				command := launcher
				if test.command != nil {
					command = test.command(t, home, launcher)
				}
				args := test.args
				if args == nil {
					args = bridgeList("local")
				}
				extra := test.extra
				if extra == "env" {
					if path.codex {
						extra = "tools = [\"read\"]\n"
					} else {
						extra = map[string]any{"env": map[string]any{"TOKEN": "x"}}
					}
				}
				config, original := path.write(t, home, work, path.render(command, args, extra))
				if test.register != nil {
					test.register(t, home, launcher)
				}
				result, err := path.install(home, work, testProfile(home))
				if test.refused {
					if err == nil || !strings.Contains(err.Error(), "already exists") || !(strings.Contains(err.Error(), "different definition") || strings.Contains(err.Error(), "different arguments") || strings.Contains(err.Error(), "Camp's earlier entry")) {
						t.Fatalf("foreign entry accepted: %v", err)
					}
					assertUntouched(t, config, original)
					for _, ancillary := range path.ancillary(home, work) {
						assertNoWrites(t, ancillary)
					}
					return
				}
				if err != nil {
					t.Fatalf("camp-owned entry not replaced: %v", err)
				}
				gotCommand, gotArgs, raw := path.read(t, home, work)
				if gotCommand != launcher || !reflectEqual(gotArgs, bridgeList("local")) {
					t.Fatalf("entry not updated (command %q, args %v):\n%s", gotCommand, gotArgs, raw)
				}
				if path.codex && !strings.Contains(raw, "env_vars = [") {
					t.Fatalf("older table shape not upgraded with env_vars:\n%s", raw)
				}
				for _, want := range test.detail {
					if !strings.Contains(result.Detail, want) {
						t.Fatalf("detail %q missing %q", result.Detail, want)
					}
				}
			})
		}
	}
}

func reflectEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// A Camp-shaped entry whose command cannot be proven (for example the
// launcher of an npm-installed Camp that moved to a new version directory)
// is refused with a message that names the entry as Camp's earlier one, so
// the user knows to remove it instead of hunting a foreign server.
func TestUnprovenCampShapedEntryNamesTheCommand(t *testing.T) {
	for _, key := range []string{"claude-code", "codex", "gemini", "opencode", "opencode-v2", "hermes", "zcode", "windsurf", "cline"} {
		t.Run(key, func(t *testing.T) {
			clearNativeEnv(t)
			home := isolatedClientHome(t)
			work := t.TempDir()
			t.Chdir(work)
			launcherFile(t, home)
			path := matrixPathFor(key)
			config, original := path.write(t, home, work, path.render(filepath.Join(home, "0.4.2", "camp"), bridgeList("local"), nil))
			_, err := path.install(home, work, testProfile(home))
			if err == nil || !strings.Contains(err.Error(), "Camp's earlier entry") || !strings.Contains(err.Error(), filepath.Join(home, "0.4.2", "camp")) {
				t.Fatalf("unproven Camp-shaped entry not named as Camp's earlier entry: %v", err)
			}
			assertUntouched(t, config, original)
			for _, ancillary := range path.ancillary(home, work) {
				assertNoWrites(t, ancillary)
			}
		})
	}
	// A clearly foreign shape keeps the general refusal.
	clearNativeEnv(t)
	home := isolatedClientHome(t)
	work := t.TempDir()
	t.Chdir(work)
	launcherFile(t, home)
	path := matrixPathFor("claude-code")
	path.write(t, home, work, path.render(launcherFor(home), bridgeList("local"), map[string]any{"env": map[string]any{"TOKEN": "x"}}))
	if _, err := path.install(home, work, testProfile(home)); err == nil || !strings.Contains(err.Error(), "different definition") || strings.Contains(err.Error(), "Camp's earlier entry") {
		t.Fatalf("foreign shape must keep the general refusal: %v", err)
	}
}

func launcherFor(home string) string { return filepath.Join(home, "camp") }

// The registered-launcher proof reads profile metadata only: a profile whose
// credential reference points at nothing still proves the launcher path.
func TestRegisteredLaunchersDoNotReadCredentials(t *testing.T) {
	clearNativeEnv(t)
	home := isolatedClientHome(t)
	work := t.TempDir()
	t.Chdir(work)
	launcherFile(t, home)
	old := filepath.Join(home, "old", "camp")
	writeFile(t, old, "synthetic-launcher-v0")
	registerLauncher(t, old)
	store := profiles.Store{Dir: profiles.DefaultDir()}
	saved, err := store.Load("old")
	if err != nil || saved.CredentialRef != "synthetic-missing-reference" {
		t.Fatalf("fixture profile not saved as intended: %+v %v", saved, err)
	}
	path := matrixPathList[0]
	path.write(t, home, work, path.render(old, bridgeList("old"), nil))
	if _, err := path.install(home, work, testProfile(home)); err != nil {
		t.Fatalf("registered launcher not proven without credentials: %v", err)
	}
}

// Ownership of the MCP entry never extends to the skill file (R9b).
func TestOwnedEntryDoesNotOwnTheSkillFile(t *testing.T) {
	clearNativeEnv(t)
	home := isolatedClientHome(t)
	work := t.TempDir()
	t.Chdir(work)
	launcher := launcherFile(t, home)
	path := matrixPathList[0]
	config, original := path.write(t, home, work, path.render(launcher, bridgeList("local"), nil))
	skill := filepath.Join(work, ".claude", "skills", "using-agent-camp", "SKILL.md")
	writeFile(t, skill, "# Someone else's skill\n")
	if _, err := path.install(home, work, testProfile(home)); err == nil || !strings.Contains(err.Error(), "unowned skill file") {
		t.Fatalf("foreign skill accepted beside an owned entry: %v", err)
	}
	assertUntouched(t, config, original)
	assertNoWrites(t, filepath.Join(work, ".claude", "settings.json"))
}
