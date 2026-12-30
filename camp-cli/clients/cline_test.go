package clients

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/denisqq/agent-camp/camp-cli/guide"
	"github.com/denisqq/agent-camp/installer/profiles"
)

func clineConfigPath(home string) string {
	return filepath.Join(home, ".cline", "data", "settings", "cline_mcp_settings.json")
}

func clineServers(t *testing.T, path string) (map[string]any, map[string]any) {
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

func TestClineUserInstallMergesServersAndRepeats(t *testing.T) {
	home := isolatedClientHome(t)
	work := t.TempDir()
	t.Chdir(work)
	cline := filepath.Join(home, ".cline")
	writeFile(t, clineConfigPath(home), `{
  "mcpServers": {
    "other": {"command": "npx", "args": ["-y", "other-server"], "env": {"TOKEN": "SYNTHETIC"}, "alwaysAllow": ["other_tool"], "disabled": false}
  },
  "otherSetting": true
}`)
	writeFile(t, filepath.Join(cline, "rules", "coding.md"), "- My own rule\n")
	profile := testProfile(home)
	for i := 0; i < 2; i++ {
		result, err := Install(Cline, Scope{Root: work}, profile, "")
		if err != nil {
			t.Fatal(err)
		}
		if result.State != "pending-reload" || result.BootstrapMode != "user-rule" {
			t.Fatalf("unexpected result: %+v", result)
		}
		if !strings.Contains(result.Detail, "cline_mcp_settings.json") || !strings.Contains(result.Detail, "auto-approval") {
			t.Fatalf("detail must name the Cline reload and approval facts: %q", result.Detail)
		}
	}
	doc := readJSON(t, clineConfigPath(home))
	servers := doc["mcpServers"].(map[string]any)
	if len(servers) != 2 || doc["otherSetting"] != true {
		t.Fatalf("repeat install duplicated entries or dropped settings: %v", doc)
	}
	other := servers["other"].(map[string]any)
	if other["command"] != "npx" || other["disabled"] != false || other["env"].(map[string]any)["TOKEN"] != "SYNTHETIC" {
		t.Fatalf("other MCP server changed: %v", other)
	}
	_, entry := clineServers(t, clineConfigPath(home))
	if len(entry) != 2 || entry["command"] != profile.Launcher {
		t.Fatalf("Cline entry must be exactly command and args (no type, no alwaysAllow): %v", entry)
	}
	if args, _ := entry["args"].([]any); len(args) != 3 || args[0] != "bridge" || args[1] != "--profile" || args[2] != "local" {
		t.Fatalf("unexpected args: %v", entry["args"])
	}
	rule, err := os.ReadFile(filepath.Join(cline, "rules", "agent-camp.md"))
	if err != nil || strings.Count(string(rule), blockStart) != 1 || !strings.Contains(string(rule), "`map()`") {
		t.Fatalf("Camp rule missing or duplicated: %v\n%s", err, rule)
	}
	if body, _ := os.ReadFile(filepath.Join(cline, "rules", "coding.md")); string(body) != "- My own rule\n" {
		t.Fatalf("user rule changed: %q", body)
	}
	skill, err := os.ReadFile(filepath.Join(cline, "skills", "using-agent-camp", "SKILL.md"))
	if err != nil || !strings.HasPrefix(string(skill), "---\nname: using-agent-camp\ndescription: ") {
		t.Fatalf("skill not installed in Cline's global skills directory: %v\n%s", err, skill)
	}
	if entries, _ := os.ReadDir(work); len(entries) != 0 {
		t.Fatalf("user install wrote in the task directory: %v", entries)
	}
}

func TestClineHonorsDirectoryOverrides(t *testing.T) {
	home := isolatedClientHome(t)
	t.Chdir(t.TempDir())
	clineDir := t.TempDir()
	dataDir := t.TempDir()
	t.Setenv("CLINE_DIR", clineDir)
	t.Setenv("CLINE_DATA_DIR", dataDir)
	t.Setenv("CLINE_MCP_SETTINGS_PATH", filepath.Join(dataDir, "settings", "cline_mcp_settings.json"))
	if _, err := Install(Cline, Scope{}, testProfile(home), ""); err != nil {
		t.Fatal(err)
	}
	clineServers(t, filepath.Join(dataDir, "settings", "cline_mcp_settings.json"))
	for _, path := range []string{
		filepath.Join(clineDir, "rules", "agent-camp.md"),
		filepath.Join(clineDir, "skills", "using-agent-camp", "SKILL.md"),
	} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("missing %s: %v", path, err)
		}
	}
	assertNoWrites(t, filepath.Join(home, ".cline"))
	assertNoWrites(t, filepath.Join(dataDir, "rules"))
	assertNoWrites(t, filepath.Join(clineDir, "data"))
}

func TestClineRejectsRelativeDirectoryOverrides(t *testing.T) {
	home := isolatedClientHome(t)
	t.Chdir(t.TempDir())
	t.Setenv("CLINE_DIR", "relative/cline")
	if _, err := Install(Cline, Scope{}, testProfile(home), ""); err == nil || !strings.Contains(err.Error(), "CLINE_DIR must be absolute") {
		t.Fatalf("relative CLINE_DIR accepted: %v", err)
	}
	assertNoWrites(t, filepath.Join(home, ".cline"))
}

func TestClineProjectScopeRefused(t *testing.T) {
	home := isolatedClientHome(t)
	project := t.TempDir()
	if _, err := Install(Cline, Scope{Project: true, Root: project}, testProfile(home), ""); err == nil || !strings.Contains(err.Error(), "--project is unsupported") {
		t.Fatalf("project scope accepted: %v", err)
	}
	if entries, _ := os.ReadDir(project); len(entries) != 0 {
		t.Fatalf("project directory modified: %v", entries)
	}
	assertNoWrites(t, filepath.Join(home, ".cline"))
}

func TestClineUnownedRuleFileRefusedUntouched(t *testing.T) {
	home := isolatedClientHome(t)
	t.Chdir(t.TempDir())
	cline := filepath.Join(home, ".cline")
	rule := filepath.Join(cline, "rules", "agent-camp.md")
	const body = "# agent-camp\n\n- My own Camp-related rule.\n"
	writeFile(t, rule, body)
	writeFile(t, clineConfigPath(home), `{"mcpServers":{"other":{"command":"other","args":[]}}}`)
	if _, err := Install(Cline, Scope{}, testProfile(home), ""); err == nil || !strings.Contains(err.Error(), "without Camp markers") {
		t.Fatalf("unowned rule file accepted: %v", err)
	}
	if current, _ := os.ReadFile(rule); string(current) != body {
		t.Fatalf("unowned rule modified: %q", current)
	}
	if _, err := os.Stat(filepath.Join(cline, "skills")); !os.IsNotExist(err) {
		t.Fatal("skill written although the rule file was refused")
	}
	// The MCP entry is written by the same atomic plan; nothing changes.
	if _, err := os.Stat(filepath.Join(cline, "data", "settings", "cline_mcp_settings.json")); err == nil {
		doc := readJSON(t, clineConfigPath(home))
		if _, ok := doc["mcpServers"].(map[string]any)["agent-camp"]; ok {
			t.Fatal("MCP entry written although the rule file was refused")
		}
	}
}

func TestClineMalformedConfigRefusedUntouched(t *testing.T) {
	for name, body := range map[string]string{
		"invalid JSON":       `{"mcpServers": {`,
		"not an object":      `["mcpServers"]`,
		"servers not object": `{"mcpServers": ["agent-camp"]}`,
	} {
		t.Run(name, func(t *testing.T) {
			home := isolatedClientHome(t)
			t.Chdir(t.TempDir())
			config := clineConfigPath(home)
			writeFile(t, config, body)
			if _, err := Install(Cline, Scope{}, testProfile(home), ""); err == nil {
				t.Fatal("malformed configuration accepted")
			}
			if current, _ := os.ReadFile(config); string(current) != body {
				t.Fatalf("malformed configuration modified: %q", current)
			}
			assertNoWrites(t, filepath.Join(home, ".cline", "rules"))
			assertNoWrites(t, filepath.Join(home, ".cline", "skills"))
		})
	}
}

func TestClineRefusesDollarInLauncherAndProfile(t *testing.T) {
	home := isolatedClientHome(t)
	t.Chdir(t.TempDir())
	profile := testProfile(home)
	profile.Launcher = filepath.Join(home, "$HOME", "camp")
	if _, err := Install(Cline, Scope{}, profile, ""); err == nil || !strings.Contains(err.Error(), "without dollar signs") {
		t.Fatalf("launcher with a dollar sign accepted: %v", err)
	}
	profile = testProfile(home)
	profile.Name = "work$env"
	if _, err := Install(Cline, Scope{}, profile, ""); err == nil || !strings.Contains(err.Error(), "without dollar signs") {
		t.Fatalf("profile name with a dollar sign accepted: %v", err)
	}
	assertNoWrites(t, filepath.Join(home, ".cline"))
}

func TestClinePreviewHidesExistingSettingsAndWritesNothing(t *testing.T) {
	const secret = "SYNTHETIC-OTHER-KEY"
	home := isolatedClientHome(t)
	t.Chdir(t.TempDir())
	cline := filepath.Join(home, ".cline")
	config := clineConfigPath(home)
	existing := `{"mcpServers":{"other":{"command":"other","env":{"API_KEY":"` + secret + `"}}}}`
	writeFile(t, config, existing)
	writeFile(t, filepath.Join(cline, "rules", "coding.md"), "- private rule\n")
	files, result, err := Preview(Cline, Scope{}, testProfile(home), "")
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
		if file.Path != config && file.Path != filepath.Join(cline, "rules", "agent-camp.md") {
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

func TestClineServerEntryFollowsDocumentedShape(t *testing.T) {
	profile := profiles.Profile{Name: "work", ServerURL: "http://127.0.0.1:8090", Launcher: "/opt/camp"}
	entry := clineServerEntry(profile)
	if len(entry) != 2 || entry["command"] != "/opt/camp" {
		t.Fatalf("unexpected entry: %v", entry)
	}
	if args, _ := entry["args"].([]string); len(args) != 3 || args[0] != "bridge" || args[1] != "--profile" || args[2] != "work" {
		t.Fatalf("unexpected args: %v", entry["args"])
	}
	if !KnownClient("cline") {
		t.Fatal("cline is not a known client")
	}
}

func TestClineLocations(t *testing.T) {
	for _, variable := range []string{"CLINE_DIR", "CLINE_DATA_DIR", "CLINE_MCP_SETTINGS_PATH"} {
		for _, input := range []string{"relative", "leading", "trailing", "bom", "invalid"} {
			t.Run(variable+"/"+input, func(t *testing.T) {
				home := isolatedClientHome(t)
				path := filepath.Join(home, "root")
				if variable == "CLINE_MCP_SETTINGS_PATH" {
					path = clineConfigPath(home)
				}
				t.Setenv(variable, map[string]string{"relative": "relative", "leading": " " + path, "trailing": path + " ", "bom": path + "\uFEFF", "invalid": path + "\xff"}[input])
				if _, err := Install(Cline, Scope{}, testProfile(home), ""); err == nil || !strings.Contains(err.Error(), variable) {
					t.Fatalf("invalid override: %v", err)
				}
				assertNoWrites(t, filepath.Join(home, ".cline"))
			})
		}
	}
	for _, kind := range []string{"symlink", "directory", "parent"} {
		t.Run(kind, func(t *testing.T) {
			home := isolatedClientHome(t)
			target := clineConfigPath(home)
			if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
				t.Fatal(err)
			}
			override := target
			switch kind {
			case "symlink":
				writeFile(t, filepath.Join(home, "external"), "{}")
				if err := os.Symlink(filepath.Join(home, "external"), target); err != nil {
					t.Skip(err)
				}
			case "directory":
				if err := os.Mkdir(target, 0700); err != nil {
					t.Fatal(err)
				}
			case "parent":
				override = filepath.Dir(target) + "/other/../cline_mcp_settings.json"
			}
			t.Setenv("CLINE_MCP_SETTINGS_PATH", override)
			if _, err := Install(Cline, Scope{}, testProfile(home), ""); err == nil {
				t.Fatal("unsafe settings path accepted")
			}
			assertNoWrites(t, filepath.Join(home, ".cline", "skills"))
		})
	}
}

func TestClineOwnDisabledReconnect(t *testing.T) {
	home := isolatedClientHome(t)
	profile := testProfile(home)
	config := clineConfigPath(home)
	path := matrixPathFor("cline")
	old := path.render(profile.Launcher, bridgeList("old"), map[string]any{"disabled": true})
	writeFile(t, config, `{"counter":9007199254740993,"mcpServers":{"team":`+old+`,"agent-camp":{"command":"other","env":{"KEEP":"yes"}}}}`)
	var first, backup string
	for i := 0; i < 2; i++ {
		result, err := Install(Cline, Scope{}, profile, "team")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(result.Detail, "remove the disabled key") || (i == 0 && !strings.Contains(result.Detail, `profile "old"`)) {
			t.Fatal(result.Detail)
		}
		raw := readRaw(t, config)
		servers := readJSON(t, config)["mcpServers"].(map[string]any)
		entry := servers["team"].(map[string]any)
		if entry["disabled"] != true || entry["args"].([]any)[2] != "local" || !strings.Contains(raw, "9007199254740993") || !strings.Contains(raw, `"KEEP": "yes"`) {
			t.Fatal(raw)
		}
		saved := readRaw(t, config+".camp-backup")
		if i == 1 && (raw != first || saved != backup) {
			t.Fatal("unstable reconnect")
		}
		first, backup = raw, saved
	}
}

func TestClineRefusesForeignServer(t *testing.T) {
	for _, fixture := range []string{
		`{"mcpServers":{"agent-camp":{"command":"old","args":[],"disabled":true,"alwaysAllow":["map"]}}}`,
		`{"mcpServers":null}`, `{"mcpServers":{},"mcpServers":{}}`, `{"mcpServers":{"team":{},"team":{}}}`, `{} true`,
	} {
		home := isolatedClientHome(t)
		path := clineConfigPath(home)
		writeFile(t, path, fixture)
		if _, err := Install(Cline, Scope{}, testProfile(home), ""); err == nil || readRaw(t, path) != fixture {
			t.Fatalf("expected refusal: %s", fixture)
		}
		assertNoWrites(t, path+".camp-backup")
		assertNoWrites(t, filepath.Join(home, ".cline", "skills"))
	}
}

func TestClineDisabledSkill(t *testing.T) {
	for _, tc := range []struct{ header, want string }{
		{"", "upgrade"}, {"enabled: true", "upgrade"}, {"disabled: false", "upgrade"},
		{"enabled: false", "keep"}, {"disabled: true", "keep"},
		{"disabled: yes", "reject"}, {"enabled: \"false\"", "reject"}, {"enabled:", "reject"},
		{"disabled: true\ndisabled: false", "reject"}, {"enabled: true\ndisabled: true", "reject"},
		{"enabled: [", "reject"}, {"<<: {disabled: true}", "reject"},
	} {
		t.Run(tc.header, func(t *testing.T) {
			home := isolatedClientHome(t)
			skill := filepath.Join(home, ".cline", "skills", guide.Name, "SKILL.md")
			old := "---\nname: " + guide.Name + "\n" + tc.header + "\n---\n# Working with the shared workspace (agent-camp)\n\nPRIVATE_OLD\n"
			writeFile(t, skill, old)
			p := testProfile(home)
			config := clineConfigPath(home)
			path := matrixPathFor("cline")
			raw := path.wrap(path.render(p.Launcher, bridgeList("old"), map[string]any{"disabled": true}))
			writeFile(t, config, raw)
			files, preview, preErr := Preview(Cline, Scope{}, p, "")
			for _, file := range files {
				if strings.Contains(file.Content, "PRIVATE_OLD") {
					t.Fatal("preview exposed skill body")
				}
			}
			result, err := Install(Cline, Scope{}, p, "")
			if tc.want == "reject" {
				if err == nil || preErr == nil || readRaw(t, config) != raw || readRaw(t, skill) != old {
					t.Fatalf("expected refusal: %v / %v", err, preErr)
				}
				assertNoWrites(t, config+".camp-backup")
				assertNoWrites(t, filepath.Join(home, ".cline", "rules"))
				return
			}
			if err != nil || preErr != nil {
				t.Fatalf("unexpected refusal: %v / %v", err, preErr)
			}
			for _, detail := range []string{preview.Detail, result.Detail} {
				if !strings.Contains(detail, "Kept the Camp server disabled") || strings.Contains(detail, "skill disabled") != (tc.want == "keep") {
					t.Errorf("bad notices: %s", detail)
				}
			}
			want := guide.Markdown
			if tc.want == "keep" {
				want = old
				assertNoWrites(t, skill+".camp-backup")
			}
			if readRaw(t, skill) != want {
				t.Error("wrong skill contents")
			}
		})
	}
}

func TestClineRuleAndSkillOwnership(t *testing.T) {
	for _, body := range []string{"private", blockEnd + blockStart, blockStart, blockStart + blockEnd + blockStart + blockEnd} {
		home := isolatedClientHome(t)
		rule := filepath.Join(home, ".cline", "rules", "agent-camp.md")
		writeFile(t, rule, body)
		if _, err := Install(Cline, Scope{}, testProfile(home), ""); err == nil || readRaw(t, rule) != body {
			t.Fatalf("rule accepted: %s", body)
		}
		assertNoWrites(t, clineConfigPath(home))
	}
	home := isolatedClientHome(t)
	work := t.TempDir()
	t.Chdir(work)
	p := testProfile(home)
	rule := filepath.Join(home, ".cline", "rules", "agent-camp.md")
	writeFile(t, rule, "prefix\n"+blockStart+"\nold\n"+blockEnd+"\nsuffix")
	if _, err := Install(Cline, Scope{}, p, ""); err != nil {
		t.Fatal(err)
	}
	if got := readRaw(t, rule); !strings.HasPrefix(got, "prefix\n"+blockStart) || !strings.HasSuffix(got, blockEnd+"\nsuffix") || strings.Count(got, blockStart) != 1 {
		t.Fatal("rule boundary changed")
	}
	skill := filepath.Join(home, ".cline", "skills", guide.Name, "SKILL.md")
	writeFile(t, skill, "unowned")
	p.Name = "after"
	if _, err := Install(Cline, Scope{}, p, ""); err == nil || readRaw(t, skill) != "unowned" {
		t.Fatal("foreign skill accepted")
	}
	assertNoWrites(t, clineConfigPath(home)+".camp-backup")
	assertNoWrites(t, filepath.Join(home, "Documents"))
	if files, err := os.ReadDir(work); err != nil || len(files) != 0 {
		t.Fatal("project modified")
	}
}
