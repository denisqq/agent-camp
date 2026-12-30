package clients

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/denisqq/agent-camp/camp-cli/guide"
	"github.com/denisqq/agent-camp/installer/profiles"
)

func zcodeTestHome(t *testing.T) string {
	t.Helper()
	home := isolatedClientHome(t)
	clearNativeEnv(t)
	t.Setenv("CAMP_CLIENT_CONFIG_DIR", filepath.Join(home, "private"))
	return home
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
	home := zcodeTestHome(t)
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

func TestZCodeDisabledReconnect(t *testing.T) {
	home := zcodeTestHome(t)
	t.Chdir(t.TempDir())
	p := testProfile(home)
	launcherFile(t, home)
	if _, err := Install(ZCode, Scope{}, p, ""); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(home, ".zcode", "cli", "config.json")
	doc, entry := zcodeServers(t, file)
	entry["enabled"] = false
	body, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, file, string(body))
	p.Name = "work"
	result, err := Install(ZCode, Scope{}, p, "")
	if err != nil {
		t.Fatal(err)
	}
	_, entry = zcodeServers(t, file)
	if entry["enabled"] != false || !reflect.DeepEqual(entry["args"], []any{"bridge", "--profile", "work"}) || !strings.Contains(result.Detail, "Kept the Camp server disabled") || !strings.Contains(result.Detail, `profile "local"`) {
		t.Fatalf("disabled choice or notice lost: %v %s", entry, result.Detail)
	}
}

func TestZCodeStrictJSON(t *testing.T) {
	for name, body := range map[string]string{
		"escaped duplicate": `{"mcp":{"servers":{},"\u0073ervers":{}}}`,
		"duplicate":         `{"a":1,"a":2}`, "comment": `{/*hello*/}`,
		"trailing": `{} null`, "comma": `{"a":1,}`, "empty": "", "null": `{"mcp":null}`,
	} {
		t.Run(name, func(t *testing.T) {
			home := zcodeTestHome(t)
			t.Chdir(t.TempDir())
			path := filepath.Join(home, ".zcode", "cli", "config.json")
			writeFile(t, path, body)
			if _, err := Install(ZCode, Scope{}, testProfile(home), ""); err == nil {
				t.Fatal("accepted invalid JSON")
			}
			assertUntouched(t, path, body)
			assertNoWrites(t, path+".camp-backup")
			assertNoWrites(t, filepath.Join(home, ".zcode", "skills"))
			assertNoWrites(t, filepath.Join(home, ".zcode", "AGENTS.md"))
		})
	}
}

func TestZCodePreservesSiblingBytes(t *testing.T) {
	home := zcodeTestHome(t)
	t.Chdir(t.TempDir())
	path := filepath.Join(home, ".zcode", "cli", "config.json")
	const sibling = `"other":{ "id":9007199254740993, "env":{"KEEP":"synthetic"} }`
	writeFile(t, path, `{"mcp":{"servers":{`+sibling+`}}}`)
	var first string
	for i := 0; i < 2; i++ {
		if _, err := Install(ZCode, Scope{}, testProfile(home), ""); err != nil {
			t.Fatal(err)
		}
		got := readRaw(t, path)
		if !json.Valid([]byte(got)) || !strings.Contains(got, sibling) || (i == 1 && got != first) {
			t.Fatalf("sibling bytes or stable configuration lost: %s", got)
		}
		first = got
	}
}

func TestZCodeRejectsProject(t *testing.T) {
	home := zcodeTestHome(t)
	project := t.TempDir()
	t.Chdir(project)
	path := filepath.Join(project, "AGENTS.md")
	writeFile(t, path, "Keep this\n")
	_, err := Install(ZCode, Scope{Project: true, Root: project}, testProfile(home), "")
	if err == nil || !strings.Contains(err.Error(), "--project") {
		t.Fatalf("want unsupported project scope, got %v", err)
	}
	if readRaw(t, path) != "Keep this\n" {
		t.Fatal("project instructions changed")
	}
	assertNoWrites(t, path+".camp-backup")
	assertNoWrites(t, filepath.Join(project, ".zcode"))
	assertNoWrites(t, filepath.Join(home, ".zcode"))
}

func TestZCodeRejectsMissingLauncher(t *testing.T) {
	home := zcodeTestHome(t)
	t.Chdir(t.TempDir())
	p := testProfile(home)
	p.Launcher = ""
	if _, err := Install(ZCode, Scope{}, p, ""); err == nil {
		t.Fatal("accepted empty launcher")
	}
	assertNoWrites(t, filepath.Join(home, ".zcode"))
}

func TestZCodeRefusesToHideAgentsMcpServers(t *testing.T) {
	const fallback = `{"mcpServers":{"x":{"command":"other"}}}`
	for _, populated := range []bool{false, true} {
		home := zcodeTestHome(t)
		t.Chdir(t.TempDir())
		shared := filepath.Join(home, ".agents", "mcp.json")
		writeFile(t, shared, fallback)
		config := filepath.Join(home, ".zcode", "cli", "config.json")
		if populated {
			writeFile(t, config, `{"mcp":{"servers":{"mine":{"command":"mine"}}}}`)
		}
		_, err := Install(ZCode, Scope{}, testProfile(home), "")
		if populated {
			if err != nil {
				t.Fatal(err)
			}
			doc, _ := zcodeServers(t, config)
			if doc["mcp"].(map[string]any)["servers"].(map[string]any)["mine"] == nil {
				t.Fatal("lost native server")
			}
		} else {
			if err == nil || !strings.Contains(err.Error(), ".agents/mcp.json") || !strings.Contains(err.Error(), "merge") {
				t.Fatalf("want consolidation advice, got %v", err)
			}
			assertNoWrites(t, filepath.Join(home, ".zcode"))
		}
		if readRaw(t, shared) != fallback {
			t.Fatal("fallback changed")
		}
	}
}

func TestZCodePrecedence(t *testing.T) {
	const other = `{"mcp":{"servers":{"other":{"command":"other"}}}}`
	const empty = `{"mcp":{"servers":{}}}`
	const native = `{"mcp":{"servers":{"team":{"command":"PRIVATE"}}}}`
	const shared = `{"mcpServers":{"team":{"command":"PRIVATE"}}}`
	for _, tc := range []struct {
		name, user, fallback, project, projectFallback string
		refuse, shadow                                 bool
	}{
		{name: "first user server", user: empty, fallback: shared, refuse: true},
		{name: "duplicate", fallback: `{"mcpServers":{"x":{}},"mcpServers":{}}`, refuse: true},
		{name: "array", fallback: `{"mcpServers":[]}`, refuse: true},
		{name: "null", fallback: `{"mcpServers":null}`, refuse: true},
		{name: "malformed", fallback: "{", refuse: true},
		{name: "empty object", fallback: "{}"},
		{name: "unused fallback", user: other, fallback: "{"},
		{name: "project malformed", project: "{", refuse: true},
		{name: "project fallback malformed", project: empty, projectFallback: "{", refuse: true},
		{name: "project native", project: native, projectFallback: "{", shadow: true},
		{name: "project fallback", project: empty, projectFallback: shared, shadow: true},
		{name: "masked fallback", project: other, projectFallback: shared},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := zcodeTestHome(t)
			work := t.TempDir()
			t.Chdir(work)
			user := filepath.Join(home, ".zcode", "cli", "config.json")
			files := map[string]string{
				user: tc.user, filepath.Join(home, ".agents", "mcp.json"): tc.fallback,
				filepath.Join(work, ".zcode", "config.json"): tc.project,
				filepath.Join(work, ".agents", "mcp.json"):   tc.projectFallback,
			}
			for path, body := range files {
				if body != "" {
					writeFile(t, path, body)
				}
			}
			result, err := Install(ZCode, Scope{Root: home}, testProfile(home), "team")
			if (err != nil) != tc.refuse {
				t.Fatalf("want refusal %v, got %v", tc.refuse, err)
			}
			if tc.refuse {
				assertNoWrites(t, filepath.Join(home, ".zcode", "AGENTS.md"))
				assertNoWrites(t, filepath.Join(home, ".zcode", "skills"))
			} else {
				if strings.Contains(result.Detail, "PRIVATE") || strings.Contains(result.Detail, "overrides") != tc.shadow || (tc.shadow && !strings.Contains(result.Detail, "team")) {
					t.Fatalf("incorrect project warning %q", result.Detail)
				}
			}
			for path, body := range files {
				if path == user && !tc.refuse {
					continue
				}
				assertNoWrites(t, path+".camp-backup")
				if body == "" {
					assertNoWrites(t, path)
				} else if readRaw(t, path) != body {
					t.Fatalf("changed %q", path)
				}
			}
		})
	}
}

func TestZCodeEmptyAgentsMcpFileDoesNotBlock(t *testing.T) {
	home := zcodeTestHome(t)
	t.Chdir(t.TempDir())
	writeFile(t, filepath.Join(home, ".agents", "mcp.json"), `{"mcpServers":{}}`)
	if _, err := Install(ZCode, Scope{}, testProfile(home), ""); err != nil {
		t.Fatalf("empty shared file blocked the install: %v", err)
	}
	zcodeServers(t, filepath.Join(home, ".zcode", "cli", "config.json"))
}

func TestZCodeMalformedConfigRefusedUntouched(t *testing.T) {
	for name, body := range map[string]string{
		"invalid JSON":       `{"mcp": {`,
		"not an object":      `["mcp"]`,
		"mcp not object":     `{"mcp": []}`,
		"servers not object": `{"mcp": {"servers": ["agent-camp"]}}`,
	} {
		t.Run(name, func(t *testing.T) {
			home := zcodeTestHome(t)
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
	home := zcodeTestHome(t)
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
	home := zcodeTestHome(t)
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
	zcode, err = filepath.EvalSymlinks(zcode)
	if err != nil {
		t.Fatal(err)
	}
	resolvedConfig := filepath.Join(zcode, "cli", "config.json")
	skillEdits := 0
	for _, file := range files {
		if strings.Contains(file.Content, secret) || strings.Contains(file.Content, "private rule") {
			t.Fatalf("preview exposes unrelated content in %s", file.Path)
		}
		if filepath.Base(file.Path) == "SKILL.md" {
			skillEdits++
		}
		if file.Path != resolvedConfig && file.Path != filepath.Join(zcode, "AGENTS.md") {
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

func TestZCodeWorkflow(t *testing.T) {
	home := zcodeTestHome(t)
	t.Chdir(t.TempDir())
	root := filepath.Join(home, ".zcode")
	rule := filepath.Join(root, "AGENTS.md")
	skill := filepath.Join(root, "skills", guide.Name, "SKILL.md")
	config := filepath.Join(root, "cli", "config.json")
	before := "Keep this prefix.\n"
	after := "\nKeep this suffix.\n"
	writeFile(t, rule, before+blockStart+"\nold\n"+blockEnd+after)
	result, err := Install(ZCode, Scope{}, testProfile(home), "team")
	if err != nil {
		t.Fatal(err)
	}
	// Installation order must describe the actual files, including on macOS with a symlinked temp root.
	resolved, err := filepath.EvalSymlinks(home)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{config, skill, rule}
	for i, path := range want {
		want[i] = resolved + strings.TrimPrefix(path, home)
	}
	if result.State != "pending-reload" || result.BootstrapMode != "user-rule" || !reflect.DeepEqual(result.Files, want) || result.Hint != "" {
		t.Fatalf("workflow result %+v", result)
	}
	body := readRaw(t, rule)
	if !strings.HasPrefix(body, before) || !strings.HasSuffix(body, after) || strings.Count(body, blockStart) != 1 || !strings.Contains(body, strings.TrimSpace(guide.Bootstrap)) || readRaw(t, skill) != guide.Markdown {
		t.Fatal("managed content or surrounding instructions changed unexpectedly")
	}
	for _, want := range []string{"Settings → MCP Servers", "team", "Settings → Skills", "enabled", "new task", "interrupt", "history", "Generated files do not verify a live connection."} {
		if !strings.Contains(result.Detail, want) {
			t.Errorf("missing %q in %s", want, result.Detail)
		}
	}
}

func TestZCodeWorkflowRefusal(t *testing.T) {
	for _, tc := range []string{"foreign skill", "quoted heading", "duplicate", "reversed", "symlink", "backup", "directory"} {
		t.Run(tc, func(t *testing.T) {
			home := zcodeTestHome(t)
			t.Chdir(t.TempDir())
			root := filepath.Join(home, ".zcode")
			rule := filepath.Join(root, "AGENTS.md")
			skill := filepath.Join(root, "skills", guide.Name, "SKILL.md")
			config := filepath.Join(root, "cli", "config.json")
			bad := rule
			var content string
			switch tc {
			case "foreign skill":
				bad, content = skill, "personal skill"
			case "quoted heading":
				bad, content = skill, "---\nname: using-agent-camp\n---\n# Personal\n\n"+guide.Markdown
			case "duplicate":
				content = blockStart + blockEnd + blockStart + blockEnd
			case "reversed":
				content = blockEnd + blockStart
			case "symlink", "backup":
				if tc == "backup" {
					bad += ".camp-backup"
				}
				target := filepath.Join(home, "other")
				writeFile(t, target, "untouched")
				if err := os.MkdirAll(root, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, bad); err != nil {
					t.Fatal(err)
				}
				content = "untouched"
			case "directory":
				if err := os.MkdirAll(bad, 0700); err != nil {
					t.Fatal(err)
				}
			}
			if tc != "symlink" && tc != "backup" && tc != "directory" {
				writeFile(t, bad, content)
			}
			if _, err := Install(ZCode, Scope{}, testProfile(home), ""); err == nil {
				t.Fatal("unsafe install accepted")
			}
			assertNoWrites(t, config)
			assertNoWrites(t, config+".camp-backup")
			assertNoWrites(t, skill+".camp-backup")
			if bad != rule+".camp-backup" {
				assertNoWrites(t, rule+".camp-backup")
			}
			if bad != skill {
				assertNoWrites(t, skill)
			}
			if bad != rule {
				assertNoWrites(t, rule)
			}
			if tc != "directory" && readRaw(t, bad) != content {
				t.Fatal("changed rejected file")
			}
			if err := os.Rename(bad, bad+".aside"); err != nil {
				t.Fatal(err)
			}
			if _, err := Install(ZCode, Scope{}, testProfile(home), ""); err != nil {
				t.Fatalf("recovery failed: %v", err)
			}
		})
	}
}

func TestZCodeHomeIsNotAProject(t *testing.T) {
	home := zcodeTestHome(t)
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(home, alias); err != nil {
		t.Fatal(err)
	}
	// The shell can retain a logical PWD after cd through a symlink.
	t.Chdir(home)
	writeFile(t, filepath.Join(home, ".zcode", "config.json"), `{"mcp":{"servers":{"team":{"command":"unrelated"}}}}`)
	for _, pwd := range []string{home, alias} {
		t.Setenv("PWD", pwd)
		_, result, err := Preview(ZCode, Scope{}, testProfile(home), "team")
		if err != nil || strings.Contains(result.Detail, "overrides") {
			t.Errorf("treated home %q as a project: %v %s", pwd, err, result.Detail)
		}
	}
}

func TestZCodePrecedenceUsesRenderedSnapshot(t *testing.T) {
	home := zcodeTestHome(t)
	t.Chdir(t.TempDir())
	// The renderer saw no native server. An update on disk must not let
	// this edit bypass the check for an existing shared server.
	writeFile(t, filepath.Join(home, ".zcode", "cli", "config.json"), `{"mcp":{"servers":{"other":{}}}}`)
	writeFile(t, filepath.Join(home, ".agents", "mcp.json"), `{"mcpServers":{"x":{}}}`)
	_, err := zcodePrecedence(FileEdit{root: home, before: []byte("{}")}, "team")
	if err == nil || !strings.Contains(err.Error(), ".agents/mcp.json") {
		t.Fatalf("missed fallback for rendered bytes: %v", err)
	}
}
