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

func freehandConfig(t *testing.T, path string) (map[string]any, map[string]any) {
	t.Helper()
	doc := readJSON(t, path)
	servers, ok := doc["mcp_servers"].(map[string]any)
	if !ok {
		t.Fatalf("mcp_servers is not an object in %s", path)
	}
	entry, ok := servers["agent-camp"].(map[string]any)
	if !ok {
		t.Fatalf("agent-camp entry missing in %s", path)
	}
	return doc, entry
}

func TestFreehandUserInstallMergesConfigAndRepeats(t *testing.T) {
	home := isolatedClientHome(t)
	work := t.TempDir()
	t.Chdir(work)
	freehand := filepath.Join(home, ".freehand")
	original := "# My instructions\n\n- Answer in Russian.\n"
	writeFile(t, filepath.Join(freehand, "config.json"), `{
  "model": "gpt-5.1",
  "mcp_servers": {"other": {"command": "npx", "args": ["-y", "other-server"], "env": {"TOKEN": "${OTHER_TOKEN}"}}},
  "projects": {"/work/repo": "trusted"}
}`)
	writeFile(t, filepath.Join(freehand, "AGENTS.md"), original)
	profile := testProfile(home)
	// Freehand starts the server from argv without a shell, so a path with
	// spaces must be written verbatim, without quotes.
	profile.Launcher = filepath.Join(home, "tools with spaces", "camp")
	for i := 0; i < 2; i++ {
		result, err := Install(Freehand, Scope{Root: work}, profile, "")
		if err != nil {
			t.Fatal(err)
		}
		if result.State != "pending-reload" || result.BootstrapMode != "user-rule" {
			t.Fatalf("unexpected result: %+v", result)
		}
		if !strings.Contains(result.Detail, "Start a new Freehand session") || !strings.Contains(result.Detail, "freehand mcp tools agent-camp") {
			t.Fatalf("detail must name the Freehand verification step: %q", result.Detail)
		}
	}
	doc, entry := freehandConfig(t, filepath.Join(freehand, "config.json"))
	servers := doc["mcp_servers"].(map[string]any)
	if len(servers) != 2 {
		t.Fatalf("repeat install duplicated entries: %v", servers)
	}
	other := servers["other"].(map[string]any)
	if other["command"] != "npx" || other["env"].(map[string]any)["TOKEN"] != "${OTHER_TOKEN}" {
		t.Fatalf("other MCP server changed: %v", other)
	}
	if doc["model"] != "gpt-5.1" || doc["projects"].(map[string]any)["/work/repo"] != "trusted" {
		t.Fatalf("unrelated top-level settings dropped: %v", doc)
	}
	if len(entry) != 2 {
		t.Fatalf("Freehand entry must be exactly command and args, as `freehand mcp add` writes it: %v", entry)
	}
	if _, ok := entry["type"]; ok {
		t.Fatalf("Freehand entry must not carry a transport type: %v", entry)
	}
	if entry["command"] != profile.Launcher {
		t.Fatalf("launcher path not written verbatim: %v", entry["command"])
	}
	if args, _ := entry["args"].([]any); len(args) != 3 || args[0] != "bridge" || args[1] != "--profile" || args[2] != "local" {
		t.Fatalf("unexpected args: %v", entry["args"])
	}
	instructions, err := os.ReadFile(filepath.Join(freehand, "AGENTS.md"))
	if err != nil || !strings.HasPrefix(string(instructions), original) || strings.Count(string(instructions), blockStart) != 1 {
		t.Fatalf("instructions lost or duplicated: %v\n%s", err, instructions)
	}
	if !strings.Contains(string(instructions), "`freehand mcp call agent-camp map '{}'`") || !strings.Contains(string(instructions), "using-agent-camp") {
		t.Fatalf("Freehand instructions must say how bash reaches Camp and still load the skill: %s", instructions)
	}
	skill, err := os.ReadFile(filepath.Join(freehand, "skills", "using-agent-camp", "SKILL.md"))
	if err != nil || !strings.HasPrefix(string(skill), "---\nname: using-agent-camp\ndescription: ") {
		t.Fatalf("skill not installed in the Agent Skills format Freehand reads: %v\n%s", err, skill)
	}
	if entries, _ := os.ReadDir(work); len(entries) != 0 {
		t.Fatalf("user install wrote in task directory: %v", entries)
	}
}

func TestFreehandCustomServerNameReplacesManagedBlock(t *testing.T) {
	home := isolatedClientHome(t)
	t.Chdir(t.TempDir())
	freehand := filepath.Join(home, ".freehand")
	if _, err := Install(Freehand, Scope{}, testProfile(home), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(Freehand, Scope{}, testProfile(home), "camp-work"); err != nil {
		t.Fatal(err)
	}
	doc := readJSON(t, filepath.Join(freehand, "config.json"))
	servers := doc["mcp_servers"].(map[string]any)
	if _, ok := servers["camp-work"]; !ok {
		t.Fatalf("custom server name missing: %v", servers)
	}
	instructions, _ := os.ReadFile(filepath.Join(freehand, "AGENTS.md"))
	if strings.Count(string(instructions), blockStart) != 1 || !strings.Contains(string(instructions), "`freehand mcp call camp-work map '{}'`") {
		t.Fatalf("managed block not replaced for the new server name: %s", instructions)
	}
}

func TestFreehandHomeSelectsIsolatedProfile(t *testing.T) {
	home := isolatedClientHome(t)
	t.Chdir(t.TempDir())
	profileHome := t.TempDir()
	t.Setenv("FREEHAND_HOME", profileHome)
	if _, err := Install(Freehand, Scope{}, testProfile(home), ""); err != nil {
		t.Fatal(err)
	}
	freehandConfig(t, filepath.Join(profileHome, "config.json"))
	assertNoWrites(t, filepath.Join(home, ".freehand"))

	t.Setenv("FREEHAND_HOME", "relative/freehand")
	if _, err := Install(Freehand, Scope{}, testProfile(home), ""); err == nil || !strings.Contains(err.Error(), "FREEHAND_HOME must be absolute") {
		t.Fatalf("relative FREEHAND_HOME accepted: %v", err)
	}
}

func TestFreehandProjectScopeRefusedBeforeWrites(t *testing.T) {
	home := isolatedClientHome(t)
	dir := t.TempDir()
	if _, err := Install(Freehand, Scope{Project: true, Root: dir}, testProfile(home), ""); err == nil || !strings.Contains(err.Error(), "--project is unsupported") {
		t.Fatalf("project scope accepted: %v", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("refused install wrote files: %v", entries)
	}
	assertNoWrites(t, filepath.Join(home, ".freehand"))
}

func TestFreehandMalformedConfigRefusedUntouched(t *testing.T) {
	for name, body := range map[string]string{
		"invalid JSON":        `{"mcp_servers": {`,
		"not an object":       `["mcp_servers"]`,
		"servers not object": `{"mcp_servers": ["agent-camp"]}`,
	} {
		t.Run(name, func(t *testing.T) {
			home := isolatedClientHome(t)
			t.Chdir(t.TempDir())
			freehand := filepath.Join(home, ".freehand")
			config := filepath.Join(freehand, "config.json")
			// Freehand stops at startup on a config.json that is not valid
			// JSON and never rewrites it; Camp must leave it exactly as is.
			writeFile(t, config, body)
			if _, err := Install(Freehand, Scope{}, testProfile(home), ""); err == nil {
				t.Fatal("malformed configuration accepted")
			}
			if current, _ := os.ReadFile(config); string(current) != body {
				t.Fatalf("malformed configuration modified: %q", current)
			}
			assertNoWrites(t, config+".camp-backup")
			assertNoWrites(t, filepath.Join(freehand, "AGENTS.md"))
			assertNoWrites(t, filepath.Join(freehand, "skills"))
		})
	}
}

func TestFreehandPreservesSiblingEntryFreehandIgnores(t *testing.T) {
	home := isolatedClientHome(t)
	t.Chdir(t.TempDir())
	freehand := filepath.Join(home, ".freehand")
	// Freehand's own loader skips a server entry that is not an object; Camp
	// neither repairs nor drops it, and the file stays valid JSON.
	writeFile(t, filepath.Join(freehand, "config.json"), `{"mcp_servers": {"other": "npx"}}`)
	if _, err := Install(Freehand, Scope{}, testProfile(home), ""); err != nil {
		t.Fatal(err)
	}
	doc, _ := freehandConfig(t, filepath.Join(freehand, "config.json"))
	if servers := doc["mcp_servers"].(map[string]any); servers["other"] != "npx" || len(servers) != 2 {
		t.Fatalf("sibling entry changed: %v", servers)
	}
}

func TestFreehandPreviewHidesExistingSettingsAndWritesNothing(t *testing.T) {
	const secret = "SYNTHETIC-OTHER-KEY"
	home := isolatedClientHome(t)
	t.Chdir(t.TempDir())
	freehand := filepath.Join(home, ".freehand")
	config := filepath.Join(freehand, "config.json")
	existing := `{"mcp_servers":{"other":{"command":"other","env":{"API_KEY":"` + secret + `"}}}}`
	writeFile(t, config, existing)
	writeFile(t, filepath.Join(freehand, "AGENTS.md"), "- private rule\n")
	files, result, err := Preview(Freehand, Scope{}, testProfile(home), "")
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
		if file.Path != config && file.Path != filepath.Join(freehand, "AGENTS.md") {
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
	if body, _ := os.ReadFile(filepath.Join(freehand, "AGENTS.md")); string(body) != "- private rule\n" {
		t.Fatalf("preview modified the existing instructions: %q", body)
	}
}

func TestFreehandServerEntryFollowsFreehandAddShape(t *testing.T) {
	profile := profiles.Profile{Name: "work", ServerURL: "http://127.0.0.1:8090", Launcher: "/opt/camp"}
	entry := freehandServerEntry(profile)
	if len(entry) != 2 {
		t.Fatalf("entry must be exactly command and args: %v", entry)
	}
	if entry["command"] != "/opt/camp" {
		t.Fatalf("unexpected command: %v", entry)
	}
	if args, _ := entry["args"].([]string); len(args) != 3 || args[0] != "bridge" || args[1] != "--profile" || args[2] != "work" {
		t.Fatalf("unexpected args: %v", entry["args"])
	}
	if !KnownClient("freehand") {
		t.Fatal("freehand is not a known client")
	}
}
