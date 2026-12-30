package clients

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAdditionalHarnessFullInstall(t *testing.T) {
	// Simulate an inherited profile without touching a developer's files.
	inheritedGeminiHome := t.TempDir()
	t.Setenv("GEMINI_CLI_HOME", inheritedGeminiHome)
	for _, key := range []string{"hermes", "gemini", "opencode", "opencode-v2"} {
		t.Run(key, func(t *testing.T) {
			home := isolatedClientHome(t)
			t.Setenv("HERMES_HOME", "")
			t.Setenv("XDG_CONFIG_HOME", "")
			t.Setenv("OPENCODE_CONFIG_DIR", "")
			if key == "hermes" {
				os.MkdirAll(filepath.Join(home, ".hermes"), 0700)
				os.WriteFile(filepath.Join(home, ".hermes/SOUL.md"), []byte("# My identity\n"), 0600)
			}
			work := t.TempDir()
			t.Chdir(work)
			profile := testProfile(home)
			for i := 0; i < 2; i++ {
				result, err := Install(Client{key}, Scope{}, profile, "")
				if err != nil {
					t.Fatal(err)
				}
				if result.State != "pending-reload" || len(result.Files) != 3 {
					t.Fatal(result)
				}
				body, err := os.ReadFile(result.Files[2])
				if err != nil {
					t.Fatal(err)
				}
				if strings.Count(string(body), blockStart) != 1 {
					t.Fatal(string(body))
				}
				if key == "hermes" && !strings.Contains(string(body), "My identity") {
					t.Fatal(string(body))
				}
			}
			entries, _ := os.ReadDir(work)
			if len(entries) != 0 {
				t.Fatal("wrote into task directory")
			}
		})
	}
	entries, err := os.ReadDir(inheritedGeminiHome)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatal("install wrote into inherited GEMINI_CLI_HOME")
	}
}

func TestHermesRejectsUninitializedAndProject(t *testing.T) {
	home := isolatedClientHome(t)
	t.Setenv("HERMES_HOME", "")
	for _, scope := range []Scope{{}, {Project: true, Root: t.TempDir()}} {
		if _, err := Install(Client{"hermes"}, scope, testProfile(home), ""); err == nil {
			t.Fatal("expected preflight refusal")
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".hermes/config.yaml")); !os.IsNotExist(err) {
		t.Fatal("config written")
	}
}

func TestAdditionalHarnessPreviewAndPreflight(t *testing.T) {
	for _, key := range []string{"gemini", "opencode", "opencode-v2"} {
		t.Run(key, func(t *testing.T) {
			home := isolatedClientHome(t)
			t.Setenv("GEMINI_CLI_HOME", "")
			t.Setenv("XDG_CONFIG_HOME", "")
			t.Setenv("OPENCODE_CONFIG_DIR", "")
			t.Setenv("OPENCODE_CONFIG", "")
			t.Setenv("OPENCODE_CONFIG_CONTENT", "")
			files, result, err := Preview(Client{key}, Scope{}, testProfile(home), "")
			if err != nil {
				t.Fatal(err)
			}
			if len(files) != 3 || result.BootstrapMode != "user-rule" {
				t.Fatal(result)
			}
			for _, f := range files {
				if _, err := os.Stat(f.Path); !os.IsNotExist(err) {
					t.Fatal("preview wrote", f.Path)
				}
			}
			config := files[0].Path
			os.MkdirAll(filepath.Dir(config), 0700)
			if err := os.WriteFile(config, []byte(`{"mcpServers":[]}`), 0600); err != nil {
				t.Fatal(err)
			}
			if key != "gemini" {
				os.WriteFile(config, []byte(`{"mcp":[]}`), 0600)
			}
			if _, err := Install(Client{key}, Scope{}, testProfile(home), ""); err == nil {
				t.Fatal("accepted malformed config")
			}
			if _, err := os.Stat(files[1].Path); !os.IsNotExist(err) {
				t.Fatal("partial install")
			}
		})
	}
}

func TestGeminiCustomHomeAndContext(t *testing.T) {
	home := isolatedClientHome(t)
	custom := t.TempDir()
	t.Setenv("GEMINI_CLI_HOME", custom)
	os.MkdirAll(filepath.Join(custom, ".gemini"), 0700)
	os.WriteFile(filepath.Join(custom, ".gemini/settings.json"), []byte(`{"context":{"fileName":"TEAM.md"}}`), 0600)
	result, err := Install(Client{"gemini"}, Scope{}, testProfile(home), "")
	if err != nil {
		t.Fatal(err)
	}
	if result.Files[2] != filepath.Join(custom, ".gemini/TEAM.md") {
		t.Fatal(result.Files)
	}
	project := t.TempDir()
	result, err = Install(Client{"gemini"}, Scope{Project: true, Root: project}, testProfile(home), "")
	if err != nil {
		t.Fatal(err)
	}
	if result.Files[2] != filepath.Join(project, "TEAM.md") {
		t.Fatal(result.Files)
	}
}

func TestOpenCodeProjectUsesLoadedAgentsFile(t *testing.T) {
	isolatedClientHome(t)
	t.Setenv("OPENCODE_CONFIG", "")
	t.Setenv("OPENCODE_CONFIG_CONTENT", "")
	project := t.TempDir()
	os.WriteFile(filepath.Join(project, "AGENTS.override.md"), []byte("personal"), 0600)
	result, err := Install(Client{"opencode"}, Scope{Project: true, Root: project}, testProfile(project), "")
	if err != nil {
		t.Fatal(err)
	}
	if result.Files[2] != filepath.Join(project, "AGENTS.md") {
		t.Fatal("v1 does not load AGENTS.override.md", result.Files)
	}
}

func TestNativePreviewHidesPrivateSettings(t *testing.T) {
	for _, key := range []string{"gemini", "opencode", "opencode-v2", "hermes"} {
		t.Run(key, func(t *testing.T) {
			home := isolatedClientHome(t)
			t.Setenv("HERMES_HOME", "")
			t.Setenv("GEMINI_CLI_HOME", "")
			t.Setenv("XDG_CONFIG_HOME", "")
			t.Setenv("OPENCODE_CONFIG_DIR", "")
			if key == "hermes" {
				os.MkdirAll(filepath.Join(home, ".hermes"), 0700)
				os.WriteFile(filepath.Join(home, ".hermes/SOUL.md"), []byte("private-identity"), 0600)
			}
			files, _, err := Preview(Client{key}, Scope{}, testProfile(home), "")
			if err != nil {
				t.Fatal(err)
			}
			os.MkdirAll(filepath.Dir(files[0].Path), 0700)
			body := `{"secret":"private-secret"}`
			if key == "hermes" {
				body = "secret: private-secret\n"
			}
			os.WriteFile(files[0].Path, []byte(body), 0600)
			files, _, err = Preview(Client{key}, Scope{}, testProfile(home), "")
			if err != nil {
				t.Fatal(err)
			}
			for _, file := range files {
				if strings.Contains(file.Content, "private-") {
					t.Fatal("preview leaked settings", file.Content)
				}
			}
			actual, _ := os.ReadFile(files[0].Path)
			if string(actual) != body {
				t.Fatal("preview changed file")
			}
		})
	}
}

func TestNativeRejectsInstructionOverridesAndSymlinks(t *testing.T) {
	for _, body := range []string{`{"context":{"fileName":["ONE.md","TWO.md"]}}`, `{"skills":{"enabled":false}}`} {
		home := isolatedClientHome(t)
		t.Setenv("GEMINI_CLI_HOME", "")
		os.MkdirAll(filepath.Join(home, ".gemini"), 0700)
		os.WriteFile(filepath.Join(home, ".gemini/settings.json"), []byte(body), 0600)
		if _, err := Install(Client{"gemini"}, Scope{}, testProfile(home), ""); err == nil {
			t.Fatal("accepted", body)
		}
		if _, err := os.Stat(filepath.Join(home, ".gemini/skills")); !os.IsNotExist(err) {
			t.Fatal("partial install")
		}
	}
	home := isolatedClientHome(t)
	t.Setenv("GEMINI_CLI_HOME", "")
	os.MkdirAll(filepath.Join(home, ".gemini"), 0700)
	os.Symlink(t.TempDir(), filepath.Join(home, ".gemini/skills"))
	if _, err := Install(Client{"gemini"}, Scope{}, testProfile(home), ""); err == nil {
		t.Fatal("accepted skill symlink")
	}
	if _, err := os.Stat(filepath.Join(home, ".gemini/settings.json")); !os.IsNotExist(err) {
		t.Fatal("partial config")
	}
}

func TestOpenCodeSelectsExistingJSONCAndRejectsMultiple(t *testing.T) {
	home := isolatedClientHome(t)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("OPENCODE_CONFIG_DIR", "")
	base := filepath.Join(home, ".config/opencode")
	os.MkdirAll(base, 0700)
	os.WriteFile(filepath.Join(base, "opencode.json"), []byte(`{"model":"custom"}`), 0600)
	result, err := Install(Client{"opencode"}, Scope{}, testProfile(home), "")
	if err != nil {
		t.Fatal(err)
	}
	if result.Files[0] != filepath.Join(base, "opencode.json") {
		t.Fatal(result.Files)
	}
	os.WriteFile(filepath.Join(base, "opencode.jsonc"), []byte(`{}`), 0600)
	if _, err := Install(Client{"opencode"}, Scope{}, testProfile(home), ""); err == nil {
		t.Fatal("accepted multiple configs")
	}
}

func TestOpenCodePreservesEffectiveFallbackInstructions(t *testing.T) {
	for _, project := range []bool{false, true} {
		t.Run(map[bool]string{false: "user", true: "project"}[project], func(t *testing.T) {
			home := isolatedClientHome(t)
			t.Setenv("XDG_CONFIG_HOME", "")
			t.Setenv("OPENCODE_CONFIG_DIR", "")
			dir := t.TempDir()
			fallback := filepath.Join(home, ".claude/CLAUDE.md")
			scope := Scope{}
			if project {
				fallback = filepath.Join(dir, "CLAUDE.md")
				scope = Scope{Project: true, Root: dir}
			}
			os.MkdirAll(filepath.Dir(fallback), 0700)
			os.WriteFile(fallback, []byte("Keep effective user rules."), 0600)
			result, err := Install(OpenCode, scope, testProfile(home), "")
			if err != nil {
				t.Fatal(err)
			}
			if result.Files[2] != fallback {
				t.Fatalf("shadowed effective instructions: %v", result.Files)
			}
			body, _ := os.ReadFile(fallback)
			if !strings.Contains(string(body), "Keep effective user rules.") {
				t.Fatal("lost rules")
			}
		})
	}
}

func TestGeminiRejectsSystemContextOverrides(t *testing.T) {
	home := isolatedClientHome(t)
	t.Setenv("GEMINI_CLI_HOME", "")
	system := filepath.Join(t.TempDir(), "settings.json")
	os.WriteFile(system, []byte(`{"context":{"fileName":"TEAM.md"}}`), 0600)
	t.Setenv("GEMINI_CLI_SYSTEM_SETTINGS_PATH", system)
	if _, err := Install(Gemini, Scope{}, testProfile(home), ""); err == nil {
		t.Fatal("accepted unhandled system context")
	}
	if _, err := os.Stat(filepath.Join(home, ".gemini/settings.json")); !os.IsNotExist(err) {
		t.Fatal("partial install")
	}
}

func TestGeminiRejectsInterpolatedContext(t *testing.T) {
	home := isolatedClientHome(t)
	t.Setenv("GEMINI_CLI_HOME", "")
	os.MkdirAll(filepath.Join(home, ".gemini"), 0700)
	os.WriteFile(filepath.Join(home, ".gemini/settings.json"), []byte(`{"context":{"fileName":"${TEAM}.md"}}`), 0600)
	if _, err := Install(Gemini, Scope{}, testProfile(home), ""); err == nil {
		t.Fatal("accepted interpolated filename")
	}
}

func TestOpenCodeDisabledClaudeFallback(t *testing.T) {
	for _, flag := range []string{"OPENCODE_DISABLE_CLAUDE_CODE", "OPENCODE_DISABLE_CLAUDE_CODE_PROMPT"} {
		t.Run(flag, func(t *testing.T) {
			home := isolatedClientHome(t)
			t.Setenv("XDG_CONFIG_HOME", "")
			t.Setenv("OPENCODE_CONFIG_DIR", "")
			t.Setenv(flag, "true")
			os.MkdirAll(filepath.Join(home, ".claude"), 0700)
			os.WriteFile(filepath.Join(home, ".claude/CLAUDE.md"), []byte("ignored context"), 0600)
			result, err := Install(OpenCode, Scope{}, testProfile(home), "")
			if err != nil {
				t.Fatal(err)
			}
			if result.Files[2] != filepath.Join(home, ".config/opencode/AGENTS.md") {
				t.Fatal("selected disabled fallback", result.Files)
			}
		})
	}
}
