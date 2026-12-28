package clients

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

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
		if result.State != "pending-reload" || result.BootstrapMode != "user-rule" {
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

func TestWindsurfPreviewHidesExistingSettingsAndWritesNothing(t *testing.T) {
	const secret = "SYNTHETIC-OTHER-KEY"
	client := Windsurf
	{
		t.Run(client.Key, func(t *testing.T) {
			home := isolatedClientHome(t)
			config := filepath.Join(home, ".codeium", "windsurf", "mcp_config.json")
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
			if skillEdits != 0 {
				t.Fatalf("Windsurf must not install a skill: %d", skillEdits)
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

func TestWindsurfServerEntryFollowsDocumentedShape(t *testing.T) {
	profile := profiles.Profile{Name: "work", ServerURL: "http://127.0.0.1:8090", Launcher: "/opt/camp"}
	entry := windsurfServerEntry(profile)
	if _, ok := entry["type"]; ok {
		t.Fatal("Windsurf entry must omit type")
	}
	if entry["command"] != "/opt/camp" {
		t.Fatalf("unexpected command: %v", entry)
	}
	if args, _ := entry["args"].([]string); len(args) != 3 || args[0] != "bridge" || args[1] != "--profile" || args[2] != "work" {
		t.Fatalf("unexpected args: %v", entry["args"])
	}
	if !KnownClient("windsurf") {
		t.Fatal("windsurf is not a known client")
	}
}
