package clients

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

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

func zcodeServers(t *testing.T, path string) (map[string]any, map[string]any) {
	t.Helper()
	doc := readJSON(t, path)
	mcp, ok := doc["mcp"].(map[string]any)
	if !ok {
		t.Fatalf("mcp is not an object in %s", path)
	}
	servers, ok := mcp["servers"].(map[string]any)
	if !ok {
		t.Fatalf("mcp.servers is not an object in %s", path)
	}
	entry, ok := servers["agent-camp"].(map[string]any)
	if !ok {
		t.Fatalf("agent-camp entry missing in %s", path)
	}
	return doc, entry
}

func TestZCodeUserInstallMergesNestedServersAndRepeats(t *testing.T) {
	home := isolatedClientHome(t)
	work := t.TempDir()
	t.Chdir(work)
	zcode := filepath.Join(home, ".zcode")
	original := "# My preferences\n\n- Keep answers short.\n"
	writeFile(t, filepath.Join(zcode, "cli", "config.json"), `{
  "theme": "dark",
  "mcp": {"timeoutMs": 20000, "servers": {"other": {"command": "npx", "args": ["-y", "other-server"], "env": {"TOKEN": "SYNTHETIC"}, "enabled": false}}}
}`)
	writeFile(t, filepath.Join(zcode, "AGENTS.md"), original)
	profile := testProfile(home)
	for i := 0; i < 2; i++ {
		result, err := Install(ZCode, Scope{Root: work}, profile, "")
		if err != nil {
			t.Fatal(err)
		}
		if result.State != "pending-reload" || result.BootstrapMode != "user-rule" {
			t.Fatalf("unexpected result: %+v", result)
		}
		if !strings.Contains(result.Detail, "/reload") || !strings.Contains(result.Detail, "Settings → MCP Servers") {
			t.Fatalf("detail must name the ZCode reload and verification steps: %q", result.Detail)
		}
	}
	doc, entry := zcodeServers(t, filepath.Join(zcode, "cli", "config.json"))
	mcp := doc["mcp"].(map[string]any)
	servers := mcp["servers"].(map[string]any)
	if len(servers) != 2 {
		t.Fatalf("repeat install duplicated entries: %v", servers)
	}
	other := servers["other"].(map[string]any)
	if other["command"] != "npx" || other["enabled"] != false || other["env"].(map[string]any)["TOKEN"] != "SYNTHETIC" {
		t.Fatalf("other MCP server changed: %v", other)
	}
	if mcp["timeoutMs"] != float64(20000) || doc["theme"] != "dark" {
		t.Fatalf("unrelated settings dropped: %v", doc)
	}
	if len(entry) != 2 || entry["command"] != profile.Launcher {
		t.Fatalf("ZCode entry must be exactly command and args: %v", entry)
	}
	if args, _ := entry["args"].([]any); len(args) != 3 || args[0] != "bridge" || args[1] != "--profile" || args[2] != "local" {
		t.Fatalf("unexpected args: %v", entry["args"])
	}
	instructions, err := os.ReadFile(filepath.Join(zcode, "AGENTS.md"))
	if err != nil || !strings.HasPrefix(string(instructions), original) || strings.Count(string(instructions), blockStart) != 1 {
		t.Fatalf("instructions lost or duplicated: %v\n%s", err, instructions)
	}
	if !strings.Contains(string(instructions), "using-agent-camp") || !strings.Contains(string(instructions), "`map()`") {
		t.Fatalf("ZCode instructions must keep the workflow contract and the skill reference: %s", instructions)
	}
	skill, err := os.ReadFile(filepath.Join(zcode, "skills", "using-agent-camp", "SKILL.md"))
	if err != nil || !strings.HasPrefix(string(skill), "---\nname: using-agent-camp\ndescription: ") {
		t.Fatalf("skill not installed where ZCode looks for personal skills: %v\n%s", err, skill)
	}
	if entries, _ := os.ReadDir(work); len(entries) != 0 {
		t.Fatalf("user install wrote in task directory: %v", entries)
	}
}

func TestZCodeConnectReenablesDisabledCampServer(t *testing.T) {
	home := isolatedClientHome(t)
	t.Chdir(t.TempDir())
	config := filepath.Join(home, ".zcode", "cli", "config.json")
	writeFile(t, config, `{"mcp":{"servers":{"agent-camp":{"command":"old","args":[],"enabled":false}}}}`)
	if _, err := Install(ZCode, Scope{}, testProfile(home), ""); err != nil {
		t.Fatal(err)
	}
	_, entry := zcodeServers(t, config)
	if _, ok := entry["enabled"]; ok || entry["command"] == "old" {
		t.Fatalf("connect must write the current entry without the disabled flag: %v", entry)
	}
}

func TestZCodeProjectInstallWritesWorkspaceFiles(t *testing.T) {
	home := isolatedClientHome(t)
	project := t.TempDir()
	writeFile(t, filepath.Join(project, "AGENTS.md"), "# Repository guide\n\nRun the tests before committing.\n")
	result, err := Install(ZCode, Scope{Project: true, Root: project}, testProfile(home), "")
	if err != nil {
		t.Fatal(err)
	}
	if result.BootstrapMode != "project-rule" || !strings.Contains(result.Detail, "trust agent-camp") {
		t.Fatalf("workspace result must mention the trust step: %+v", result)
	}
	_, entry := zcodeServers(t, filepath.Join(project, ".zcode", "config.json"))
	if len(entry) != 2 {
		t.Fatalf("unexpected entry: %v", entry)
	}
	if _, err := os.Stat(filepath.Join(project, ".zcode", "skills", "using-agent-camp", "SKILL.md")); err != nil {
		t.Fatal("workspace skill missing:", err)
	}
	instructions, _ := os.ReadFile(filepath.Join(project, "AGENTS.md"))
	if !strings.HasPrefix(string(instructions), "# Repository guide") || strings.Count(string(instructions), blockStart) != 1 {
		t.Fatalf("workspace instructions lost or duplicated: %s", instructions)
	}
	assertNoWrites(t, filepath.Join(home, ".zcode"))
}

func TestZCodeRefusesToHideAgentsMcpServers(t *testing.T) {
	for name, scope := range map[string]Scope{
		"user":      {},
		"workspace": {Project: true},
	} {
		t.Run(name, func(t *testing.T) {
			home := isolatedClientHome(t)
			project := t.TempDir()
			t.Chdir(project)
			if scope.Project {
				scope.Root = project
			}
			shared := filepath.Join(home, ".agents", "mcp.json")
			if scope.Project {
				shared = filepath.Join(project, ".agents", "mcp.json")
			}
			writeFile(t, shared, `{"mcpServers":{"trail-code":{"command":"trail","args":["serve"]}}}`)
			_, err := Install(ZCode, scope, testProfile(home), "")
			if err == nil || !strings.Contains(err.Error(), "ignores the .agents/mcp.json") {
				t.Fatalf("install would hide shared servers: %v", err)
			}
			assertNoWrites(t, filepath.Join(home, ".zcode"))
			if scope.Project {
				assertNoWrites(t, filepath.Join(project, ".zcode"))
				assertNoWrites(t, filepath.Join(project, "AGENTS.md"))
			}

			// Once the ZCode configuration already holds a server, ZCode ignores
			// the shared file anyway, so Camp changes nothing by writing.
			config := filepath.Join(home, ".zcode", "cli", "config.json")
			if scope.Project {
				config = filepath.Join(project, ".zcode", "config.json")
			}
			writeFile(t, config, `{"mcp":{"servers":{"mine":{"command":"mine","args":[]}}}}`)
			if _, err := Install(ZCode, scope, testProfile(home), ""); err != nil {
				t.Fatalf("install refused although the shared file was already ignored: %v", err)
			}
			if body, err := os.ReadFile(shared); err != nil || !strings.Contains(string(body), "trail-code") {
				t.Fatalf("shared file modified: %v %s", err, body)
			}
		})
	}
}

func TestZCodeEmptyAgentsMcpFileDoesNotBlock(t *testing.T) {
	home := isolatedClientHome(t)
	t.Chdir(t.TempDir())
	writeFile(t, filepath.Join(home, ".agents", "mcp.json"), `{"mcpServers":{}}`)
	if _, err := Install(ZCode, Scope{}, testProfile(home), ""); err != nil {
		t.Fatalf("empty shared file blocked the install: %v", err)
	}
	zcodeServers(t, filepath.Join(home, ".zcode", "cli", "config.json"))
}

func TestZCodeMalformedConfigRefusedUntouched(t *testing.T) {
	for name, body := range map[string]string{
		"invalid JSON":          `{"mcp": {`,
		"not an object":         `["mcp"]`,
		"mcp not object":        `{"mcp": []}`,
		"servers not object":    `{"mcp": {"servers": ["agent-camp"]}}`,
	} {
		t.Run(name, func(t *testing.T) {
			home := isolatedClientHome(t)
			t.Chdir(t.TempDir())
			zcode := filepath.Join(home, ".zcode")
			config := filepath.Join(zcode, "cli", "config.json")
			writeFile(t, config, body)
			if _, err := Install(ZCode, Scope{}, testProfile(home), ""); err == nil {
				t.Fatal("malformed configuration accepted")
			}
			if current, _ := os.ReadFile(config); string(current) != body {
				t.Fatalf("malformed configuration modified: %q", current)
			}
			assertNoWrites(t, config+".camp-backup")
			assertNoWrites(t, filepath.Join(zcode, "AGENTS.md"))
			assertNoWrites(t, filepath.Join(zcode, "skills"))
		})
	}
}

func TestZCodeRefusesDollarInLauncherAndProfile(t *testing.T) {
	home := isolatedClientHome(t)
	t.Chdir(t.TempDir())
	profile := testProfile(home)
	profile.Launcher = filepath.Join(home, "$HOME", "camp")
	if _, err := Install(ZCode, Scope{}, profile, ""); err == nil || !strings.Contains(err.Error(), "without dollar signs") {
		t.Fatalf("launcher with a dollar sign accepted: %v", err)
	}
	profile = testProfile(home)
	profile.Name = "work$env"
	if _, err := Install(ZCode, Scope{}, profile, ""); err == nil || !strings.Contains(err.Error(), "without dollar signs") {
		t.Fatalf("profile name with a dollar sign accepted: %v", err)
	}
	assertNoWrites(t, filepath.Join(home, ".zcode"))
}

func TestZCodePreviewHidesExistingSettingsAndWritesNothing(t *testing.T) {
	const secret = "SYNTHETIC-OTHER-KEY"
	home := isolatedClientHome(t)
	t.Chdir(t.TempDir())
	zcode := filepath.Join(home, ".zcode")
	config := filepath.Join(zcode, "cli", "config.json")
	existing := `{"mcp":{"servers":{"other":{"command":"other","env":{"API_KEY":"` + secret + `"}}}}}`
	writeFile(t, config, existing)
	writeFile(t, filepath.Join(zcode, "AGENTS.md"), "- private rule\n")
	files, result, err := Preview(ZCode, Scope{}, testProfile(home), "")
	if err != nil {
		t.Fatal(err)
	}
	skillEdits := 0
	for _, file := range files {
		if strings.Contains(file.Content, secret) || strings.Contains(file.Content, "private rule") {
			t.Fatalf("preview exposes unrelated content in %s", file.Path)
		}
		if filepath.Base(file.Path) == "SKILL.md" {
			skillEdits++
		}
		if file.Path != config && file.Path != filepath.Join(zcode, "AGENTS.md") {
			if _, err := os.Stat(file.Path); !os.IsNotExist(err) {
				t.Fatal("preview wrote", file.Path)
			}
		}
	}
	if skillEdits != 1 || len(files) != 3 || result.BootstrapMode != "user-rule" {
		t.Fatalf("unexpected preview: %d files, %+v", len(files), result)
	}
	if body, _ := os.ReadFile(config); string(body) != existing {
		t.Fatal("preview modified the existing configuration")
	}
}

func TestZCodeServerEntryFollowsDocumentedShape(t *testing.T) {
	profile := profiles.Profile{Name: "work", ServerURL: "http://127.0.0.1:8090", Launcher: "/opt/camp"}
	entry := zcodeServerEntry(profile)
	if len(entry) != 2 || entry["command"] != "/opt/camp" {
		t.Fatalf("unexpected entry: %v", entry)
	}
	if args, _ := entry["args"].([]string); len(args) != 3 || args[0] != "bridge" || args[1] != "--profile" || args[2] != "work" {
		t.Fatalf("unexpected args: %v", entry["args"])
	}
	if !KnownClient("zcode") {
		t.Fatal("zcode is not a known client")
	}
}
