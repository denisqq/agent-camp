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

// isolatedKiroHome starts without a Kiro directory; Kiro documents no
// environment variable that relocates ~/.kiro/, so none needs clearing.
func isolatedKiroHome(t *testing.T) string {
	t.Helper()
	return isolatedClientHome(t)
}

func kiroConfigPath(root string) string {
	return filepath.Join(root, ".kiro", "settings", "mcp.json")
}

func kiroServers(t *testing.T, path string) (map[string]any, map[string]any) {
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
	return servers, entry
}

// assertKiroFiles checks the three Camp-owned artifacts under root/.kiro and
// that the user's own steering file beside them is untouched.
func assertKiroFiles(t *testing.T, root, ownSteering string) {
	t.Helper()
	kiro := filepath.Join(root, ".kiro")
	_, entry := kiroServers(t, kiroConfigPath(root))
	if len(entry) != 2 || entry["command"] == "" || entry["command"] == "old" {
		t.Fatalf("Kiro entry must be exactly the current command and args (no type, no autoApprove): %v", entry)
	}
	if _, ok := entry["autoApprove"]; ok {
		t.Fatalf("connect must never write autoApprove: %v", entry)
	}
	if args, _ := entry["args"].([]any); len(args) != 3 || args[0] != "bridge" || args[1] != "--profile" || args[2] != "local" {
		t.Fatalf("unexpected args: %v", entry["args"])
	}
	steering, err := os.ReadFile(filepath.Join(kiro, "steering", "agent-camp.md"))
	if err != nil || strings.Count(string(steering), blockStart) != 1 || !strings.Contains(string(steering), "`map()`") {
		t.Fatalf("Camp steering missing or duplicated: %v\n%s", err, steering)
	}
	if ownSteering != "" {
		if body, _ := os.ReadFile(filepath.Join(kiro, "steering", "codestyle.md")); string(body) != ownSteering {
			t.Fatalf("user steering changed: %q", body)
		}
	}
	skill, err := os.ReadFile(filepath.Join(kiro, "skills", "using-agent-camp", "SKILL.md"))
	if err != nil || !strings.HasPrefix(string(skill), "---\nname: using-agent-camp\ndescription: ") {
		t.Fatalf("skill not installed with Kiro's required frontmatter: %v\n%s", err, skill)
	}
}

func TestKiroUserInstallMergesServersAndRepeats(t *testing.T) {
	home := isolatedKiroHome(t)
	work := t.TempDir()
	t.Chdir(work)
	kiro := filepath.Join(home, ".kiro")
	writeFile(t, kiroConfigPath(home), `{
  "mcpServers": {
    "other": {"command": "npx", "args": ["-y", "other-server"], "env": {"TOKEN": "${OTHER_TOKEN}"}, "autoApprove": ["other_tool"], "disabled": false, "requestTimeout": 60000}
  },
  "otherSetting": true
}`)
	writeFile(t, filepath.Join(kiro, "steering", "codestyle.md"), "---\ninclusion: always\n---\n\n- My own steering.\n")
	profile := testProfile(home)
	for i := 0; i < 2; i++ {
		result, err := Install(Kiro, Scope{Root: work}, profile, "")
		if err != nil {
			t.Fatal(err)
		}
		if result.State != "pending-reload" || result.BootstrapMode != "user-rule" {
			t.Fatalf("unexpected result: %+v", result)
		}
		if !strings.Contains(result.Detail, "mcp.json") || !strings.Contains(result.Detail, "autoApprove") || !strings.Contains(result.Detail, "new Kiro session") {
			t.Fatalf("detail must name the Kiro reload and approval facts: %q", result.Detail)
		}
	}
	doc := readJSON(t, kiroConfigPath(home))
	servers := doc["mcpServers"].(map[string]any)
	if len(servers) != 2 || doc["otherSetting"] != true {
		t.Fatalf("repeat install duplicated entries or dropped settings: %v", doc)
	}
	other := servers["other"].(map[string]any)
	if other["command"] != "npx" || other["disabled"] != false || other["env"].(map[string]any)["TOKEN"] != "${OTHER_TOKEN}" || other["requestTimeout"] != float64(60000) {
		t.Fatalf("other MCP server changed: %v", other)
	}
	if approvals, _ := other["autoApprove"].([]any); len(approvals) != 1 || approvals[0] != "other_tool" {
		t.Fatalf("other server's autoApprove changed: %v", other)
	}
	assertKiroFiles(t, home, "---\ninclusion: always\n---\n\n- My own steering.\n")
	if entries, _ := os.ReadDir(work); len(entries) != 0 {
		t.Fatalf("user install wrote in the task directory: %v", entries)
	}
}

func TestKiroProjectInstallWritesWorkspaceTreeOnly(t *testing.T) {
	home := isolatedKiroHome(t)
	t.Chdir(t.TempDir())
	project := t.TempDir()
	writeFile(t, kiroConfigPath(project), `{"mcpServers":{"agent-camp":{"command":"old","args":[],"disabled":true,"autoApprove":["*"]},"other":{"command":"other","args":[]}}}`)
	writeFile(t, filepath.Join(project, ".kiro", "steering", "product.md"), "- Product notes.\n")
	profile := testProfile(home)
	for i := 0; i < 2; i++ {
		result, err := Install(Kiro, Scope{Project: true, Root: project}, profile, "")
		if err != nil {
			t.Fatal(err)
		}
		if result.BootstrapMode != "project-rule" || !strings.Contains(result.Detail, ".kiro/settings/mcp.json") {
			t.Fatalf("unexpected project result: %+v", result)
		}
	}
	servers, _ := kiroServers(t, kiroConfigPath(project))
	if len(servers) != 2 {
		t.Fatalf("repeat project install duplicated entries: %v", servers)
	}
	assertKiroFiles(t, project, "")
	if body, _ := os.ReadFile(filepath.Join(project, ".kiro", "steering", "product.md")); string(body) != "- Product notes.\n" {
		t.Fatalf("project steering changed: %q", body)
	}
	// A project connection must not create or touch the user-level ~/.kiro.
	assertNoWrites(t, filepath.Join(home, ".kiro"))
}

func TestKiroConnectReenablesDisabledCampServer(t *testing.T) {
	home := isolatedKiroHome(t)
	t.Chdir(t.TempDir())
	config := kiroConfigPath(home)
	writeFile(t, config, `{"mcpServers":{"agent-camp":{"command":"old","args":[],"disabled":true,"autoApprove":["map"]}}}`)
	if _, err := Install(Kiro, Scope{}, testProfile(home), ""); err != nil {
		t.Fatal(err)
	}
	_, entry := kiroServers(t, config)
	if _, ok := entry["disabled"]; ok || entry["command"] == "old" {
		t.Fatalf("connect must write the current entry without the disabled flag: %v", entry)
	}
	if _, ok := entry["autoApprove"]; ok {
		t.Fatalf("connect must never write autoApprove: %v", entry)
	}
}

func TestKiroUnownedSteeringFileRefusedUntouched(t *testing.T) {
	for name, scope := range map[string]Scope{
		"user":    {},
		"project": {Project: true},
	} {
		t.Run(name, func(t *testing.T) {
			home := isolatedKiroHome(t)
			t.Chdir(t.TempDir())
			root := home
			if scope.Project {
				root = t.TempDir()
				scope.Root = root
			}
			rule := filepath.Join(root, ".kiro", "steering", "agent-camp.md")
			const body = "# agent-camp\n\n- My own Camp-related steering.\n"
			writeFile(t, rule, body)
			writeFile(t, kiroConfigPath(root), `{"mcpServers":{"other":{"command":"other","args":[]}}}`)
			if _, err := Install(Kiro, scope, testProfile(home), ""); err == nil || !strings.Contains(err.Error(), "without Camp markers") {
				t.Fatalf("unowned steering file accepted: %v", err)
			}
			if current, _ := os.ReadFile(rule); string(current) != body {
				t.Fatalf("unowned steering modified: %q", current)
			}
			if _, err := os.Stat(filepath.Join(root, ".kiro", "skills")); !os.IsNotExist(err) {
				t.Fatal("skill written although the steering file was refused")
			}
			// The MCP entry is written by the same atomic plan; nothing changes.
			if _, err := os.Stat(kiroConfigPath(root)); err == nil {
				doc := readJSON(t, kiroConfigPath(root))
				if _, ok := doc["mcpServers"].(map[string]any)["agent-camp"]; ok {
					t.Fatal("MCP entry written although the steering file was refused")
				}
			}
			if scope.Project {
				assertNoWrites(t, filepath.Join(home, ".kiro"))
			}
		})
	}
}

func TestKiroMalformedConfigRefusedUntouched(t *testing.T) {
	for name, body := range map[string]string{
		"invalid JSON":       `{"mcpServers": {`,
		"not an object":      `["mcpServers"]`,
		"servers not object": `{"mcpServers": ["agent-camp"]}`,
	} {
		t.Run(name, func(t *testing.T) {
			home := isolatedKiroHome(t)
			t.Chdir(t.TempDir())
			config := kiroConfigPath(home)
			writeFile(t, config, body)
			if _, err := Install(Kiro, Scope{}, testProfile(home), ""); err == nil {
				t.Fatal("malformed configuration accepted")
			}
			if current, _ := os.ReadFile(config); string(current) != body {
				t.Fatalf("malformed configuration modified: %q", current)
			}
			assertNoWrites(t, filepath.Join(home, ".kiro", "steering"))
			assertNoWrites(t, filepath.Join(home, ".kiro", "skills"))
		})
	}
}

func TestKiroRefusesDollarInLauncherAndProfile(t *testing.T) {
	home := isolatedKiroHome(t)
	t.Chdir(t.TempDir())
	profile := testProfile(home)
	profile.Launcher = filepath.Join(home, "$HOME", "camp")
	if _, err := Install(Kiro, Scope{}, profile, ""); err == nil || !strings.Contains(err.Error(), "without dollar signs") {
		t.Fatalf("launcher with a dollar sign accepted: %v", err)
	}
	profile = testProfile(home)
	profile.Name = "work$env"
	if _, err := Install(Kiro, Scope{}, profile, ""); err == nil || !strings.Contains(err.Error(), "without dollar signs") {
		t.Fatalf("profile name with a dollar sign accepted: %v", err)
	}
	assertNoWrites(t, filepath.Join(home, ".kiro"))
}

func TestKiroPreviewHidesExistingSettingsAndWritesNothing(t *testing.T) {
	const secret = "SYNTHETIC-OTHER-KEY"
	home := isolatedKiroHome(t)
	t.Chdir(t.TempDir())
	kiro := filepath.Join(home, ".kiro")
	config := kiroConfigPath(home)
	existing := `{"mcpServers":{"other":{"command":"other","env":{"API_KEY":"` + secret + `"}}}}`
	writeFile(t, config, existing)
	writeFile(t, filepath.Join(kiro, "steering", "codestyle.md"), "- private steering\n")
	files, result, err := Preview(Kiro, Scope{}, testProfile(home), "")
	if err != nil {
		t.Fatal(err)
	}
	skillEdits := 0
	for _, file := range files {
		if strings.Contains(file.Content, secret) || strings.Contains(file.Content, "private steering") {
			t.Fatalf("preview exposes unrelated content in %s", file.Path)
		}
		if filepath.Base(file.Path) == "SKILL.md" {
			skillEdits++
		}
		if file.Path != config && file.Path != filepath.Join(kiro, "steering", "agent-camp.md") {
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
	if _, err := os.Stat(filepath.Join(kiro, "steering", "agent-camp.md")); !os.IsNotExist(err) {
		t.Fatal("preview wrote the steering file")
	}
}

func TestKiroServerEntryFollowsDocumentedShape(t *testing.T) {
	profile := profiles.Profile{Name: "work", ServerURL: "http://127.0.0.1:8090", Launcher: "/opt/camp"}
	entry := kiroServerEntry(profile)
	if len(entry) != 2 || entry["command"] != "/opt/camp" {
		t.Fatalf("unexpected entry: %v", entry)
	}
	if args, _ := entry["args"].([]string); len(args) != 3 || args[0] != "bridge" || args[1] != "--profile" || args[2] != "work" {
		t.Fatalf("unexpected args: %v", entry["args"])
	}
	if !KnownClient("kiro") {
		t.Fatal("kiro is not a known client")
	}
}
