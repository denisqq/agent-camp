package clients

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/denisqq/agent-camp/camp-cli/guide"
	"github.com/denisqq/agent-camp/installer/profiles"
)

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func assertNoWrites(t *testing.T, root string) {
	t.Helper()
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("unexpected write under %s", root)
	}
}

func assertEmptyDir(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("unexpected write under %s: %v", dir, entries)
	}
}

func campEntry(t *testing.T, path string) (map[string]any, map[string]any) {
	t.Helper()
	doc := readJSON(t, path)
	servers, ok := doc["mcpServers"].(map[string]any)
	if !ok {
		t.Fatalf("mcpServers is not an object in %s", path)
	}
	entry, ok := servers["agent-camp"].(map[string]any)
	if !ok {
		t.Fatalf("agent-camp entry missing in %s", path)
	}
	return doc, entry
}

func TestCopilotUserInstallMergesExistingConfigAndRepeats(t *testing.T) {
	home := isolatedClientHome(t)
	t.Setenv("COPILOT_HOME", "")
	work := t.TempDir()
	t.Chdir(work)
	copilot := filepath.Join(home, ".copilot")
	existing := `{"mcpServers":{"other":{"type":"stdio","command":"other","args":["x"]}},"chat":{"agent":{"mode":"auto"}}}`
	writeFile(t, filepath.Join(copilot, "mcp-config.json"), existing)
	profile := testProfile(home)
	for i := 0; i < 2; i++ {
		result, err := Install(Copilot, Scope{Root: work}, profile, "")
		if err != nil {
			t.Fatal(err)
		}
		if result.State != "pending-reload" || result.BootstrapMode != "user-rule" {
			t.Fatalf("unexpected result: %+v", result)
		}
		if !strings.Contains(result.Detail, "Start a new Copilot chat session") {
			t.Fatalf("missing reload guidance: %s", result.Detail)
		}
	}
	doc, entry := campEntry(t, filepath.Join(copilot, "mcp-config.json"))
	servers := doc["mcpServers"].(map[string]any)
	if len(servers) != 2 {
		t.Fatalf("repeat install duplicated entries: %v", servers)
	}
	if _, ok := servers["other"]; !ok {
		t.Fatal("other MCP server dropped")
	}
	if doc["chat"].(map[string]any)["agent"].(map[string]any)["mode"] != "auto" {
		t.Fatal("unrelated top-level settings dropped")
	}
	if entry["type"] != "stdio" || entry["command"] != profile.Launcher {
		t.Fatalf("unexpected entry: %v", entry)
	}
	if args, _ := entry["args"].([]any); len(args) != 3 || args[0] != "bridge" || args[1] != "--profile" || args[2] != "local" {
		t.Fatalf("unexpected args: %v", entry["args"])
	}
	skill, err := os.ReadFile(filepath.Join(copilot, "skills", guide.Name, "SKILL.md"))
	if err != nil || string(skill) != guide.Markdown {
		t.Fatalf("skill not installed: %v", err)
	}
	instructions, err := os.ReadFile(filepath.Join(copilot, "copilot-instructions.md"))
	if err != nil || strings.Count(string(instructions), blockStart) != 1 || !strings.Contains(string(instructions), "`map()`") {
		t.Fatalf("instructions not installed once: %v\n%s", err, instructions)
	}
	if entries, _ := os.ReadDir(work); len(entries) != 0 {
		t.Fatalf("user install wrote in task directory: %v", entries)
	}
}

func TestCopilotCustomHomeSelectsProfile(t *testing.T) {
	home := isolatedClientHome(t)
	custom := t.TempDir()
	t.Setenv("COPILOT_HOME", custom)
	if _, err := Install(Copilot, Scope{Root: t.TempDir()}, testProfile(home), ""); err != nil {
		t.Fatal(err)
	}
	campEntry(t, filepath.Join(custom, "mcp-config.json"))
	assertNoWrites(t, filepath.Join(home, ".copilot"))

	t.Setenv("COPILOT_HOME", "relative/copilot")
	if _, err := Install(Copilot, Scope{Root: t.TempDir()}, testProfile(home), ""); err == nil || !strings.Contains(err.Error(), "COPILOT_HOME must be absolute") {
		t.Fatalf("relative COPILOT_HOME accepted: %v", err)
	}
	assertNoWrites(t, filepath.Join(home, ".copilot"))
}

func TestCopilotProjectInstallUsesWorkspaceFiles(t *testing.T) {
	home := isolatedClientHome(t)
	copilot := t.TempDir()
	t.Setenv("COPILOT_HOME", copilot)
	dir := t.TempDir()
	original := "# Project guidance\n\nKeep existing instructions.\n"
	writeFile(t, filepath.Join(dir, ".mcp.json"), `{"mcpServers":{"other":{"type":"stdio","command":"other"}},"inputs":[]}`)
	writeFile(t, filepath.Join(dir, ".github", "copilot-instructions.md"), original)
	for i := 0; i < 2; i++ {
		result, err := Install(Copilot, Scope{Project: true, Root: dir}, testProfile(home), "")
		if err != nil {
			t.Fatal(err)
		}
		if result.BootstrapMode != "project-rule" || !strings.Contains(result.Detail, "approve workspace MCP servers") {
			t.Fatalf("unexpected result: %+v", result)
		}
	}
	doc, entry := campEntry(t, filepath.Join(dir, ".mcp.json"))
	servers := doc["mcpServers"].(map[string]any)
	if len(servers) != 2 {
		t.Fatalf("unexpected servers: %v", servers)
	}
	if _, ok := entry["cwd"]; ok {
		t.Fatalf("workspace entry must not set cwd: %v", entry)
	}
	if inputs, _ := doc["inputs"].([]any); len(inputs) != 0 {
		t.Fatalf("unrelated settings changed: %v", doc)
	}
	if _, err := os.Stat(filepath.Join(dir, ".github", "skills", guide.Name, "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(filepath.Join(dir, ".github", "copilot-instructions.md"))
	if err != nil || !strings.HasPrefix(string(body), original) || strings.Count(string(body), blockStart) != 1 {
		t.Fatalf("instructions lost or duplicated: %v\n%s", err, body)
	}
	for _, forbidden := range []string{".vscode", ".codex", ".claude"} {
		assertNoWrites(t, filepath.Join(dir, forbidden))
	}
	assertEmptyDir(t, copilot)
	assertNoWrites(t, filepath.Join(home, ".copilot"))
}

func TestCopilotProjectReusesExistingAgentsFile(t *testing.T) {
	home := isolatedClientHome(t)
	t.Setenv("COPILOT_HOME", home)
	profile := testProfile(home)
	existing := "# Repo guidance\n\nKeep me.\n"
	writeFile(t, filepath.Join(home, "AGENTS.md"), existing)
	if _, err := Install(Copilot, Scope{Project: true, Root: home}, profile, ""); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(filepath.Join(home, "AGENTS.md"))
	if err != nil || !strings.HasPrefix(string(body), existing) || strings.Count(string(body), blockStart) != 1 {
		t.Fatalf("existing AGENTS.md lost or duplicated: %v\n%s", err, body)
	}
	assertNoWrites(t, filepath.Join(home, ".github", "copilot-instructions.md"))
	if _, err := os.Stat(filepath.Join(home, ".github", "skills", guide.Name, "SKILL.md")); err != nil {
		t.Fatal(err)
	}

	// An empty AGENTS.md is not a competing copy; the documented Copilot file is created.
	empty := t.TempDir()
	writeFile(t, filepath.Join(empty, "AGENTS.md"), "  \n")
	if _, err := Install(Copilot, Scope{Project: true, Root: empty}, profile, ""); err != nil {
		t.Fatal(err)
	}
	if body, _ := os.ReadFile(filepath.Join(empty, "AGENTS.md")); string(body) != "  \n" {
		t.Fatal("empty AGENTS.md modified")
	}
	if _, err := os.Stat(filepath.Join(empty, ".github", "copilot-instructions.md")); err != nil {
		t.Fatal(err)
	}
}

func TestCopilotMalformedConfigLeftUntouched(t *testing.T) {
	for _, scope := range []Scope{{}, {Project: true}} {
		home := isolatedClientHome(t)
		copilot := t.TempDir()
		t.Setenv("COPILOT_HOME", copilot)
		dir := t.TempDir()
		config := filepath.Join(copilot, "mcp-config.json")
		skills := filepath.Join(copilot, "skills")
		if scope.Project {
			scope.Root = dir
			config = filepath.Join(dir, ".mcp.json")
			skills = filepath.Join(dir, ".github")
		} else {
			t.Chdir(dir)
		}
		assertNoWrites(t, filepath.Join(home, ".copilot"))
		writeFile(t, config, `{"mcpServers": [`)
		if _, err := Install(Copilot, scope, testProfile(home), ""); err == nil || !strings.Contains(err.Error(), "invalid JSON") {
			t.Fatalf("malformed config accepted: %v", err)
		}
		if body, _ := os.ReadFile(config); string(body) != `{"mcpServers": [` {
			t.Fatal("malformed config modified")
		}
		if _, err := os.Stat(config + ".camp-backup"); !os.IsNotExist(err) {
			t.Fatal("backup written for a refused install")
		}
		assertNoWrites(t, skills)
	}
}

func TestCopilotRefusesInterpolatedLauncher(t *testing.T) {
	home := isolatedClientHome(t)
	copilot := t.TempDir()
	t.Setenv("COPILOT_HOME", copilot)
	work := t.TempDir()
	profile := testProfile(home)
	profile.Launcher = filepath.Join(home, "${HOME}", "camp")
	for _, scope := range []Scope{{}, {Project: true, Root: work}} {
		t.Chdir(work)
		if _, err := Install(Copilot, scope, profile, ""); err == nil || !strings.Contains(err.Error(), "expands ${...} expressions") {
			t.Fatalf("interpolated launcher accepted: %v", err)
		}
	}
	assertEmptyDir(t, copilot)
	assertNoWrites(t, filepath.Join(home, ".copilot"))
	assertNoWrites(t, filepath.Join(work, ".mcp.json"))
}

func TestWindsurfUserInstallMergesRulesAndRepeats(t *testing.T) {
	home := isolatedClientHome(t)
	work := t.TempDir()
	t.Chdir(work)
	windsurf := filepath.Join(home, ".codeium", "windsurf")
	original := "# My rules\n\n- Use bun, not npm\n"
	writeFile(t, filepath.Join(windsurf, "mcp_config.json"), `{"mcpServers":{"other":{"command":"other","args":["x"]}},"other":{"setting":true}}`)
	writeFile(t, filepath.Join(windsurf, "memories", "global_rules.md"), original)
	profile := testProfile(home)
	for i := 0; i < 2; i++ {
		result, err := Install(Windsurf, Scope{Root: work}, profile, "")
		if err != nil {
			t.Fatal(err)
		}
		if result.State != "pending-reload" || result.BootstrapMode != "user-rule" || !strings.Contains(result.Detail, "Restart Windsurf") {
			t.Fatalf("unexpected result: %+v", result)
		}
	}
	doc, entry := campEntry(t, filepath.Join(windsurf, "mcp_config.json"))
	servers := doc["mcpServers"].(map[string]any)
	if len(servers) != 2 {
		t.Fatalf("repeat install duplicated entries: %v", servers)
	}
	if _, ok := servers["other"]; !ok {
		t.Fatal("other MCP server dropped")
	}
	if doc["other"].(map[string]any)["setting"] != true {
		t.Fatal("unrelated top-level settings dropped")
	}
	if _, ok := entry["type"]; ok {
		t.Fatalf("Windsurf entry must follow its documented shape without type: %v", entry)
	}
	if entry["command"] != profile.Launcher {
		t.Fatalf("unexpected command: %v", entry)
	}
	if args, _ := entry["args"].([]any); len(args) != 3 || args[0] != "bridge" || args[1] != "--profile" || args[2] != "local" {
		t.Fatalf("unexpected args: %v", entry["args"])
	}
	rules, err := os.ReadFile(filepath.Join(windsurf, "memories", "global_rules.md"))
	if err != nil || !strings.HasPrefix(string(rules), original) || strings.Count(string(rules), blockStart) != 1 {
		t.Fatalf("rules lost or duplicated: %v\n%s", err, rules)
	}
	if strings.Contains(string(rules), "using-agent-camp") || !strings.Contains(string(rules), "`map()`") {
		t.Fatalf("Windsurf rule must not reference an uninstalled skill: %s", rules)
	}
	if utf8.RuneCount(rules) > windsurfGlobalRulesLimit {
		t.Fatalf("rules exceed the Windsurf limit: %d", utf8.RuneCount(rules))
	}
	assertNoWrites(t, filepath.Join(windsurf, "skills"))
	if entries, _ := os.ReadDir(work); len(entries) != 0 {
		t.Fatalf("user install wrote in task directory: %v", entries)
	}
}

func TestWindsurfProjectScopeRefusedBeforeWrites(t *testing.T) {
	home := isolatedClientHome(t)
	dir := t.TempDir()
	if _, err := Install(Windsurf, Scope{Project: true, Root: dir}, testProfile(home), ""); err == nil || !strings.Contains(err.Error(), "--project is unsupported") {
		t.Fatalf("project scope accepted: %v", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("refused install wrote files: %v", entries)
	}
	assertNoWrites(t, filepath.Join(home, ".codeium"))
}

func TestWindsurfRefusesDollarInLauncherAndProfile(t *testing.T) {
	home := isolatedClientHome(t)
	t.Chdir(t.TempDir())
	profile := testProfile(home)
	profile.Launcher = filepath.Join(home, "$HOME", "camp")
	if _, err := Install(Windsurf, Scope{}, profile, ""); err == nil || !strings.Contains(err.Error(), "expands $... expressions") {
		t.Fatalf("interpolated launcher accepted: %v", err)
	}
	profile = testProfile(home)
	profile.Name = "work$env"
	if _, err := Install(Windsurf, Scope{}, profile, ""); err == nil || !strings.Contains(err.Error(), "expands $... expressions") {
		t.Fatalf("interpolated profile name accepted: %v", err)
	}
	assertNoWrites(t, filepath.Join(home, ".codeium"))
}

func mustMerge(t *testing.T, old, body []byte) []byte {
	t.Helper()
	merged, err := mergeManagedBlock(old, body)
	if err != nil {
		t.Fatal(err)
	}
	return merged
}

func TestWindsurfGlobalRulesLimit(t *testing.T) {
	boot, err := windsurfBootstrap()
	if err != nil {
		t.Fatal(err)
	}
	// A one-line file merges to "\n" + block + "\n", which exposes the block size.
	blockSize := utf8.RuneCount(mustMerge(t, []byte("\n"), boot)) - 2
	home := isolatedClientHome(t)
	t.Chdir(t.TempDir())
	rules := filepath.Join(home, ".codeium", "windsurf", "memories", "global_rules.md")
	fitting := strings.Repeat("x", windsurfGlobalRulesLimit-blockSize-2) + "\n"
	writeFile(t, rules, fitting)
	if _, err := Install(Windsurf, Scope{}, testProfile(home), ""); err != nil {
		t.Fatalf("fitting rules refused: %v", err)
	}
	body, _ := os.ReadFile(rules)
	if got := utf8.RuneCount(body); got != windsurfGlobalRulesLimit {
		t.Fatalf("limit arithmetic drifted: %d characters", got)
	}

	overflowing := strings.Repeat("x", windsurfGlobalRulesLimit-blockSize-1) + "\n"
	writeFile(t, rules, overflowing)
	if _, err := Install(Windsurf, Scope{}, testProfile(home), ""); err == nil || !strings.Contains(err.Error(), "limits global_rules.md to 6000 characters") {
		t.Fatalf("overflowing rules accepted: %v", err)
	}
	if body, _ := os.ReadFile(rules); string(body) != overflowing {
		t.Fatal("overflowing rules modified")
	}
}

func TestWindsurfBootstrapDropsSkillReference(t *testing.T) {
	boot, err := windsurfBootstrap()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(boot), "using-agent-camp") {
		t.Fatal("Windsurf bootstrap still references the uninstalled skill")
	}
	if !strings.Contains(string(boot), "Follow continuation cursors") {
		t.Fatal("Windsurf bootstrap lost the workflow contract")
	}
}

func TestTier1PreviewHidesExistingSettingsAndWritesNothing(t *testing.T) {
	const secret = "SYNTHETIC-OTHER-KEY"
	for _, client := range []Client{Copilot, Windsurf} {
		t.Run(client.Key, func(t *testing.T) {
			home := isolatedClientHome(t)
			t.Setenv("COPILOT_HOME", home)
			config := filepath.Join(home, ".copilot", "mcp-config.json")
			if client == Windsurf {
				config = filepath.Join(home, ".codeium", "windsurf", "mcp_config.json")
			}
			existing := `{"mcpServers":{"other":{"command":"other","env":{"API_KEY":"` + secret + `"}}}}`
			writeFile(t, config, existing)
			files, result, err := Preview(client, Scope{}, testProfile(home), "")
			if err != nil {
				t.Fatal(err)
			}
			skillEdits := 0
			for _, file := range files {
				if strings.Contains(file.Content, secret) {
					t.Fatalf("preview exposes unrelated credential in %s", file.Path)
				}
				if filepath.Base(file.Path) == "SKILL.md" {
					skillEdits++
				}
				if file.Path != config {
					if _, err := os.Stat(file.Path); !os.IsNotExist(err) {
						t.Fatal("preview wrote", file.Path)
					}
				}
			}
			if (client == Windsurf && skillEdits != 0) || (client == Copilot && skillEdits != 1) {
				t.Fatalf("unexpected skill edits for %s: %d", client.Key, skillEdits)
			}
			if len(files) < 2 || result.BootstrapMode != "user-rule" {
				t.Fatalf("unexpected preview: %+v", result)
			}
			if body, _ := os.ReadFile(config); string(body) != existing {
				t.Fatal("preview modified the existing configuration")
			}
		})
	}
}

func TestTier1ClientsAreConnectable(t *testing.T) {
	for _, key := range []string{Copilot.Key, Windsurf.Key} {
		if !KnownClient(key) {
			t.Fatalf("%s is not a known client", key)
		}
	}
	profile := profiles.Profile{Name: "work", ServerURL: "http://127.0.0.1:8090", Launcher: "/opt/camp"}
	for _, client := range []Client{Copilot, Windsurf} {
		if _, ok := mcpServerEntry(client, profile)["args"].([]string); !ok {
			t.Fatalf("%s entry lacks string args", client.Key)
		}
	}
	if _, ok := mcpServerEntry(Windsurf, profile)["type"]; ok {
		t.Fatal("Windsurf entry must omit type")
	}
	if mcpServerEntry(Copilot, profile)["type"] != "stdio" {
		t.Fatal("Copilot entry must declare stdio")
	}
}
