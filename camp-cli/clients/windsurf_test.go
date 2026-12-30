package clients

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/denisqq/agent-camp/camp-cli/guide"
	"github.com/denisqq/agent-camp/installer/profiles"
)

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
	if !strings.Contains(string(rules), "using-agent-camp") || !strings.Contains(string(rules), "`map()`") {
		t.Fatalf("missing canonical guidance: %s", rules)
	}
	if utf8.RuneCount(rules) > windsurfGlobalRulesLimit {
		t.Fatalf("rules exceed the Windsurf limit: %d", utf8.RuneCount(rules))
	}
	skill, err := os.ReadFile(filepath.Join(windsurf, "skills", guide.Name, "SKILL.md"))
	if err != nil || string(skill) != guide.Markdown {
		t.Fatalf("missing or incorrect skill: %v", err)
	}
	if strings.Contains(string(rules), profile.CredentialRef) {
		t.Fatal("credential reference in rules")
	}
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

func TestWindsurfGlobalRulesLimit(t *testing.T) {
	blockSize := utf8.RuneCountInString(blockStart + "\n" + strings.TrimSpace(guide.Bootstrap) + "\n" + blockEnd)
	home := isolatedClientHome(t)
	t.Chdir(t.TempDir())
	rules := filepath.Join(home, ".codeium", "windsurf", "memories", "global_rules.md")
	fitting := strings.Repeat("林", 6000-blockSize-3) + "\n"
	writeFile(t, rules, fitting)
	if _, err := Install(Windsurf, Scope{}, testProfile(home), ""); err != nil {
		t.Fatalf("fitting rules refused: %v", err)
	}
	body, _ := os.ReadFile(rules)
	if got := utf8.RuneCount(body); got != windsurfGlobalRulesLimit {
		t.Fatalf("limit arithmetic drifted: %d characters", got)
	}

	overflowing := strings.Repeat("林", 6000-blockSize-2) + "\n"
	writeFile(t, rules, overflowing)
	if _, err := Install(Windsurf, Scope{}, testProfile(home), ""); err == nil || !strings.Contains(err.Error(), "limits global_rules.md to 6000 characters") {
		t.Fatalf("overflowing rules accepted: %v", err)
	}
	if body, _ := os.ReadFile(rules); string(body) != overflowing {
		t.Fatal("overflowing rules modified")
	}
}

func TestWindsurfBootstrapIsCanonical(t *testing.T) {
	home := isolatedClientHome(t)
	t.Chdir(t.TempDir())
	root := filepath.Join(home, ".codeium", "windsurf")
	profile := testProfile(home)
	if _, err := Install(Windsurf, Scope{}, profile, ""); err != nil {
		t.Fatal(err)
	}
	rules, err := os.ReadFile(filepath.Join(root, "memories", "global_rules.md"))
	if err != nil || !strings.Contains(string(rules), blockStart+"\n"+strings.TrimSpace(guide.Bootstrap)+"\n"+blockEnd) {
		t.Fatalf("missing canonical block: %v", err)
	}
	config, err := os.ReadFile(filepath.Join(root, "mcp_config.json"))
	if err != nil || strings.Contains(string(config), profile.CredentialRef) {
		t.Fatalf("invalid config: %v", err)
	}
	if runtime.GOOS != "windows" {
		for path, mode := range map[string]os.FileMode{"mcp_config.json": 0600, "skills/using-agent-camp/SKILL.md": 0644} {
			info, err := os.Stat(filepath.Join(root, path))
			if err != nil || info.Mode().Perm() != mode {
				t.Errorf("%s: want mode %o, got %v (%v)", path, mode, info, err)
			}
		}
	}
}

func TestWindsurfForeignSkillRefusal(t *testing.T) {
	for _, tc := range []string{"empty", "foreign", "matching name", "symlink", "malformed markers"} {
		t.Run(tc, func(t *testing.T) {
			home := isolatedClientHome(t)
			t.Chdir(t.TempDir())
			root := filepath.Join(home, ".codeium", "windsurf")
			skill := filepath.Join(root, "skills", "using-agent-camp", "SKILL.md")
			rules := filepath.Join(root, "memories", "global_rules.md")
			path, body := skill, "# Private\n"
			switch tc {
			case "empty":
				body = ""
			case "matching name":
				body = "---\nname: using-agent-camp\n---\n# Local\n"
			case "malformed markers":
				path, body = rules, blockStart+"\n"
			case "symlink":
				path = filepath.Join(home, "external")
				if err := os.MkdirAll(filepath.Dir(skill), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(path, skill); err != nil {
					t.Skip(err)
				}
			}
			writeFile(t, path, body)
			if _, err := Install(Windsurf, Scope{}, testProfile(home), ""); err == nil {
				t.Error("unsafe installation accepted")
			}
			after, err := os.ReadFile(path)
			if err != nil || string(after) != body {
				t.Error("existing file changed")
			}
			assertNoWrites(t, path+".camp-backup")
			assertNoWrites(t, filepath.Join(root, "mcp_config.json"))
			if path == rules {
				assertNoWrites(t, skill)
			} else {
				assertNoWrites(t, rules)
			}
		})
	}
}

func TestWindsurfPreviewHidesExistingSettingsAndWritesNothing(t *testing.T) {
	const secret = "SYNTHETIC-OTHER-KEY"
	client := Windsurf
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
	if skillEdits != 1 {
		t.Fatalf("Windsurf must install one skill: %d", skillEdits)
	}
	if len(files) != 3 || result.BootstrapMode != "user-rule" {
		t.Fatalf("unexpected preview: %+v", result)
	}
	if body, _ := os.ReadFile(config); string(body) != existing {
		t.Fatal("preview modified the existing configuration")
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

func TestWindsurfReconnectKeepsDisabledTools(t *testing.T) {
	for _, proof := range []string{"same", "registered", "moved"} {
		for _, tools := range []string{`[]`, `[ "map", "run" ]`} {
			t.Run(proof+"/"+tools, func(t *testing.T) {
				home := isolatedClientHome(t)
				clearNativeEnv(t)
				t.Chdir(t.TempDir())
				profile := testProfile(home)
				old := launcherFile(t, home)
				if proof != "same" {
					old = filepath.Join(home, "old", "camp")
					if proof == "registered" {
						writeFile(t, old, "old binary")
						registerLauncher(t, old)
					} else {
						writeFile(t, old, readRaw(t, profile.Launcher))
					}
				}
				path := filepath.Join(home, ".codeium", "windsurf", "mcp_config.json")
				const neighbor = `"agent-camp" : {"command":"other", "n":9007199254740993}`
				body := fmt.Sprintf(`{"mcpServers":{%s,"team":{"command":%q, "disabledTools" : %s, "args":["bridge","--profile","old"]}}}`, neighbor, old, tools)
				writeFile(t, path, body)
				files, preview, err := Preview(Windsurf, Scope{}, profile, "team")
				if err != nil {
					t.Fatal(err)
				}
				count := 0
				if tools != "[]" {
					count = 2
				}
				want := fmt.Sprintf(`Kept disabledTools on "team" (%d).`, count)
				if !strings.Contains(preview.Detail, want) || !strings.Contains(preview.Detail, `profile "old"`) || (proof != "same" && !strings.Contains(preview.Detail, "launcher path")) {
					t.Fatal(preview.Detail)
				}
				for _, file := range files {
					if file.Path == path && (strings.Contains(file.Content, "disabledTools") || strings.Contains(file.Content, "other")) {
						t.Fatal("preview exposed private settings")
					}
				}
				assertUntouched(t, path, body)
				result, err := Install(Windsurf, Scope{}, profile, "team")
				if err != nil || result.Detail != preview.Detail {
					t.Fatalf("%v %v", result, err)
				}
				got := readRaw(t, path)
				if !strings.Contains(got, neighbor) || !strings.Contains(got, `"disabledTools" : `+tools) {
					t.Fatal(got)
				}
				entry := readJSON(t, path)["mcpServers"].(map[string]any)["team"].(map[string]any)
				if entry["command"] != profile.Launcher || !reflectEqual(anyStrings(entry["args"].([]any)), bridgeList(profile.Name)) {
					t.Fatal(entry)
				}
				if readRaw(t, path+".camp-backup") != body {
					t.Fatal("wrong backup")
				}
				if err := os.Remove(path + ".camp-backup"); err != nil {
					t.Fatal(err)
				}
				past := time.Unix(1600000000, 0)
				if err := os.Chtimes(path, past, past); err != nil {
					t.Fatal(err)
				}
				if _, err := Install(Windsurf, Scope{}, profile, "team"); err != nil {
					t.Fatal(err)
				}
				assertUntouched(t, path, got)
				if info, err := os.Stat(path); err != nil || !info.ModTime().Equal(past) {
					t.Fatal("unchanged reconnect rewrote config")
				}
			})
		}
	}
}

func TestWindsurfRefusesForeignEntryBeforeWrites(t *testing.T) {
	for _, bad := range []string{"", "  ", "// only\n", "{", "[]", `{"mcpServers":null}`, `{"mcpServers":[]}`, `{"mcpServers":{"team":null}}`, "foreign", "wrong args", `"type":"stdio"`, `"env":{}`, `"url":"other"`, `"disabled":true`, `"enabled":false`, `"disabledTools":null`, `"disabledTools":{}`, `"disabledTools":["run",1]`, `"disabledTools":[],"disabledTools":[]`, `"args":[]`, `"\u0061rgs":[]`} {
		t.Run(bad, func(t *testing.T) {
			home := isolatedClientHome(t)
			clearNativeEnv(t)
			t.Chdir(t.TempDir())
			root := filepath.Join(home, ".codeium", "windsurf")
			path := filepath.Join(root, "mcp_config.json")
			profile := testProfile(home)
			body := bad
			if strings.HasPrefix(bad, `"`) || bad == "foreign" || bad == "wrong args" {
				cmd, args, extra := profile.Launcher, `["bridge","--profile","local"]`, `"disabledTools":[]`
				switch bad {
				case "foreign":
					cmd = filepath.Join(home, "wrapper")
				case "wrong args":
					args = `["serve"]`
				default:
					if strings.HasPrefix(bad, `"disabledTools"`) {
						extra = bad
					} else {
						extra += "," + bad
					}
				}
				body = fmt.Sprintf(`{"mcpServers":{"team":{"command":%q,"args":%s,%s}}}`, cmd, args, extra)
			}
			writeFile(t, path, body)
			if _, err := Install(Windsurf, Scope{}, profile, "team"); err == nil {
				t.Fatal("unsafe config accepted")
			}
			assertUntouched(t, path, body)
			assertNoWrites(t, filepath.Join(root, "memories"))
			assertNoWrites(t, filepath.Join(root, "skills"))
		})
	}
}

func TestWindsurfPreservesUnrelatedBytes(t *testing.T) {
	profile := testProfile(isolatedClientHome(t))
	const other = "/* user */\n  \"other\" : {\"n\":9007199254740993}"
	input := `{"mcpServers":{` + other + `}}`
	old := []byte(input)
	out, err := mergeNativeServer(old, Windsurf, "team", profile)
	if err != nil || string(old) != input || !strings.Contains(string(out), other) {
		t.Fatalf("%s (%v)", out, err)
	}
	for _, old := range [][]byte{nil, []byte("{}")} {
		out, err := mergeNativeServer(old, Windsurf, "team", profile)
		if err != nil || !json.Valid(out) || strings.Contains(string(out), `"type"`) {
			t.Fatalf("%s (%v)", out, err)
		}
	}
}

func TestWindsurfRefusesExistingInterpolation(t *testing.T) {
	for _, field := range []string{"command", "profile"} {
		t.Run(field, func(t *testing.T) {
			home := isolatedClientHome(t)
			clearNativeEnv(t)
			t.Chdir(t.TempDir())
			root := filepath.Join(home, ".codeium", "windsurf")
			path := filepath.Join(root, "mcp_config.json")
			profile := testProfile(home)
			command, previous := profile.Launcher, "old"
			if field == "command" {
				command = filepath.Join(home, "${env:TEAM}", "camp")
				registerLauncher(t, command)
			} else {
				previous = "${env:TEAM}"
			}
			body := fmt.Sprintf(`{"mcpServers":{"team":{"command":%q,"args":["bridge","--profile",%q],"disabledTools":[]}}}`, command, previous)
			writeFile(t, path, body)
			if _, err := Install(Windsurf, Scope{}, profile, "team"); err == nil {
				t.Fatal("existing interpolation accepted")
			}
			assertUntouched(t, path, body)
			assertNoWrites(t, filepath.Join(root, "skills"))
			assertNoWrites(t, filepath.Join(root, "memories"))
		})
	}
}

func TestWindsurfProfilePatchKeepsComments(t *testing.T) {
	profile := testProfile(isolatedClientHome(t))
	body := fmt.Sprintf(`{"mcpServers":{"team":{"command":%q,"args":["bridge", /*keep*/ "--profile", "old"]}}}`, profile.Launcher)
	got, err := mergeNativeServer([]byte(body), Windsurf, "team", profile)
	if err != nil || string(got) != strings.Replace(body, `"old"`, `"local"`, 1) {
		t.Fatalf("profile edit changed other bytes: %s (%v)", got, err)
	}
}
