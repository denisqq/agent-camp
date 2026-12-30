package clients

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/denisqq/agent-camp/camp-cli/guide"
)

func assertNoWrites(t *testing.T, root string) {
	t.Helper()
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("unexpected write under %s", root)
	}
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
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

func assertUntouched(t *testing.T, path, original string) {
	t.Helper()
	if body, _ := os.ReadFile(path); string(body) != original {
		t.Fatalf("%s modified:\n%s", path, body)
	}
	if _, err := os.Stat(path + ".camp-backup"); !os.IsNotExist(err) {
		t.Fatal("backup written for a refused install")
	}
}

func TestForeignServerEntryIsLeftUntouched(t *testing.T) {
	for _, test := range []struct {
		name, entry string
		wantRefused bool
	}{
		{"other arguments", `{"type":"stdio","command":"/opt/camp","args":["serve","x"]}`, true},
		{"extra env settings", `{"type":"stdio","command":"/opt/old-camp","args":["bridge","--profile","local"],"env":{"TOKEN":"x"}}`, true},
		{"other transport", `{"type":"sse","serverUrl":"https://example.invalid/mcp"}`, true},
		{"plugin http entry", `{"type":"http","url":"${CAMP_MCP_URL:-http://127.0.0.1:8090}/mcp","headers":{"Authorization":"Bearer ${CAMP_TOKEN}"}}`, true},
		{"older camp launcher", `{"type":"stdio","command":"/opt/old-camp","args":["bridge","--profile","work"]}`, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			chdirTemp(t)
			home := isolatedClientHome(t)
			original := `{"mcpServers":{"other":{"command":"other"},"agent-camp":` + test.entry + `}}`
			if err := os.WriteFile(".mcp.json", []byte(original), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := Install(ClaudeCode, Scope{Project: true, Root: "."}, testProfile(home), "")
			if test.wantRefused {
				// A Camp-shaped entry with an unproven command is named as
				// Camp's earlier entry; a foreign shape keeps the general refusal.
				if err == nil || !strings.Contains(err.Error(), `already exists`) {
					t.Fatalf("foreign entry accepted: %v", err)
				}
				assertUntouched(t, ".mcp.json", original)
				assertNoWrites(t, ".claude")
				return
			}
			if err != nil {
				t.Fatalf("camp-owned entry not upgraded: %v", err)
			}
			_, entry := campEntry(t, ".mcp.json")
			if entry["command"] != filepath.Join(home, "camp") {
				t.Fatalf("launcher not upgraded: %v", entry)
			}
		})
	}
}

func TestInstallPreservesUserSkillMentioningCamp(t *testing.T) {
	const heading = "# Working with the shared workspace (agent-camp)\n"
	for _, tc := range []struct {
		name, body string
	}{
		{"empty user file", ""},
		{"example in body", "---\nname: local-guide\n---\n\nExample\n\n---\nname: using-agent-camp\n---\n\n" + heading},
		{"other heading", "---\nname: using-agent-camp\n---\n\n# My workflow (agent-camp)\n"},
		{"ambiguous name", "---\nname: local-guide\nname: using-agent-camp\n---\n\n" + heading},
	} {
		t.Run(tc.name, func(t *testing.T) {
			chdirTemp(t)
			home := isolatedClientHome(t)
			skill := filepath.Join(".claude", "skills", guide.Name, "SKILL.md")
			writeFile(t, skill, tc.body)
			_, err := Install(ClaudeCode, Scope{Project: true, Root: "."}, testProfile(home), "")
			if err == nil || !strings.Contains(err.Error(), "unowned skill file") {
				t.Errorf("expected refusal for user skill, got %v", err)
			}
			assertUntouched(t, skill, tc.body)
			assertNoWrites(t, ".mcp.json")
			assertNoWrites(t, filepath.Join(".claude", "settings.json"))
		})
	}
}

func TestForeignSkillFileIsLeftUntouched(t *testing.T) {
	chdirTemp(t)
	home := isolatedClientHome(t)
	skill := filepath.Join(".claude", "skills", guide.Name, "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(skill), 0o755); err != nil {
		t.Fatal(err)
	}
	foreign := "# Someone else's skill\n\nDo not touch.\n"
	if err := os.WriteFile(skill, []byte(foreign), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(ClaudeCode, Scope{Project: true, Root: "."}, testProfile(home), ""); err == nil || !strings.Contains(err.Error(), "unowned skill file") {
		t.Fatalf("foreign skill accepted: %v", err)
	}
	assertUntouched(t, skill, foreign)
	assertNoWrites(t, ".mcp.json")
	assertNoWrites(t, filepath.Join(".claude", "settings.json"))

	// An earlier Camp skill is recognized by its frontmatter and upgraded.
	stale := "---\nname: using-agent-camp\ndescription: older copy\n---\n\n# Working with the shared workspace (agent-camp)\n\nOlder text.\n"
	if err := os.WriteFile(skill, []byte(stale), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(ClaudeCode, Scope{Project: true, Root: "."}, testProfile(home), ""); err != nil {
		t.Fatalf("camp-owned skill not upgraded: %v", err)
	}
	if body, _ := os.ReadFile(skill); string(body) != guide.Markdown {
		t.Fatal("camp skill not refreshed")
	}
}

func TestForeignCodexTableIsLeftUntouched(t *testing.T) {
	for _, test := range []struct {
		name, table string
		wantRefused bool
	}{
		{"other arguments", "[mcp_servers.agent-camp]\ncommand = \"other\"\nargs = [\"serve\"]\n", true},
		{"extra settings", "[mcp_servers.agent-camp]\ncommand = \"other\"\ntools = [\"read\"]\n", true},
		{"sub-table", "[mcp_servers.agent-camp]\ncommand = \"other\"\n[mcp_servers.agent-camp.env]\nKEEP = \"yes\"\n", true},
		{"edited env_vars", "[mcp_servers.agent-camp]\ncommand = \"other\"\nenv_vars = [\"OTHER\"]\n", true},
		{"older camp table", "[mcp_servers.agent-camp]\ncommand = \"/opt/old-camp\"\nargs = [\"bridge\", \"--profile\", \"local\"]\n", true},
		{"whitespace table", "[mcp_servers . agent-camp]\ncommand = \"old\"\n", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			home := isolatedClientHome(t)
			config := filepath.Join(home, ".codex", "config.toml")
			original := "model = \"x\"\n" + test.table
			writeFile(t, config, original)
			_, err := Install(Codex, Scope{}, testProfile(home), "")
			if test.wantRefused {
				if err == nil || !strings.Contains(err.Error(), "in config.toml") || !strings.Contains(err.Error(), "left untouched") {
					t.Fatalf("foreign table accepted: %v", err)
				}
				assertUntouched(t, config, original)
				assertNoWrites(t, filepath.Join(home, ".agents"))
				assertNoWrites(t, filepath.Join(home, ".codex", "AGENTS.md"))
				return
			}
			if err != nil {
				t.Fatalf("camp-owned table not upgraded: %v", err)
			}
			body, _ := os.ReadFile(config)
			if strings.Count(string(body), "mcp_servers.agent-camp]") != 1 || !strings.Contains(string(body), "command = \""+filepath.Join(home, "camp")+"\"") {
				t.Fatalf("table not upgraded in place:\n%s", body)
			}
		})
	}
}
