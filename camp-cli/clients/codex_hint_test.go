package clients

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Approved user-facing text (/specs/codex-connect-hint r2): names the refusal,
// the next step and the one-time approval; never recommends pre-approving run.
func TestCodexHintTextMatchesAcceptance(t *testing.T) {
	for _, want := range []string{"codex exec", "start", "run", "интерактивный Codex", "разовое"} {
		if !strings.Contains(CodexConnectHint, want) {
			t.Errorf("connect hint lacks %q: %s", want, CodexConnectHint)
		}
	}
	for _, banned := range []string{"approval_mode", "approve\"", "Always allow", "разрешите"} {
		if strings.Contains(strings.ToLower(CodexConnectHint), strings.ToLower(banned)) {
			t.Errorf("connect hint must not recommend pre-approval, found %q", banned)
		}
	}
	if !strings.Contains(CodexDoctorHint, "интерактивном") || !strings.Contains(CodexDoctorHint, "codex exec") {
		t.Errorf("doctor hint must name interactive mode and exec: %s", CodexDoctorHint)
	}
}

func TestInstallResultHintOnlyForCodexAndNeverInJSON(t *testing.T) {
	home := isolatedClientHome(t)
	work := t.TempDir()
	t.Chdir(work)
	profile := testProfile(home)
	codex, err := Install(Codex, Scope{Root: work}, profile, "")
	if err != nil {
		t.Fatal(err)
	}
	if codex.Hint != CodexConnectHint {
		t.Fatalf("codex hint = %q", codex.Hint)
	}
	raw, err := json.Marshal(codex)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "интерактивный") {
		t.Fatalf("hint leaked into JSON output: %s", raw)
	}
	other, err := Install(ClaudeCode, Scope{Root: work}, profile, "")
	if err != nil {
		t.Fatal(err)
	}
	if other.Hint != "" {
		t.Fatalf("non-codex client got a hint: %q", other.Hint)
	}
}

func TestCodexConfigMentionsProfile(t *testing.T) {
	home := isolatedClientHome(t)
	codexHome := filepath.Join(home, ".codex")
	if err := os.MkdirAll(codexHome, 0o755); err != nil {
		t.Fatal(err)
	}
	config := "[mcp_servers.agent-camp]\ncommand = \"/usr/local/bin/camp\"\nargs = [\"bridge\", \"--profile\", \"work\"]\n"
	if err := os.WriteFile(filepath.Join(codexHome, "config.toml"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	if !CodexConfigMentionsProfile("work") {
		t.Fatal("profile work not detected in codex config")
	}
	if CodexConfigMentionsProfile("workspace") {
		t.Fatal("unrelated profile detected (substring match on 'work')")
	}
	t.Setenv("CODEX_HOME", filepath.Join(home, "other-codex"))
	if CodexConfigMentionsProfile("work") {
		t.Fatal("CODEX_HOME override not honored")
	}
}

func TestCodexConfigMentionsProfileWithoutConfig(t *testing.T) {
	isolatedClientHome(t)
	if CodexConfigMentionsProfile("work") {
		t.Fatal("no codex config, yet profile detected")
	}
}
