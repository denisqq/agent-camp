package clients

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The hint is shown for Codex only, names both tools that `codex exec` refuses
// to confirm, points to the interactive client and a one-time "Allow", and
// never recommends pre-approving `run`.
func TestCodexInstallCarriesApprovalHint(t *testing.T) {
	home := isolatedClientHome(t)
	result, err := Install(Codex, Scope{Root: t.TempDir()}, testProfile(home), "")
	if err != nil {
		t.Fatal(err)
	}
	if result.Hint != CodexApprovalHint {
		t.Fatalf("hint not attached: %q", result.Hint)
	}
	for _, want := range []string{"`start`", "`run`", "интерактивный Codex", "разовое «Allow»"} {
		if !strings.Contains(result.Hint, want) {
			t.Errorf("hint lacks %q", want)
		}
	}
	for _, banned := range []string{"approval_mode", "Always allow", "разрешите `run`", "предварительно"} {
		if strings.Contains(result.Hint, banned) {
			t.Errorf("hint recommends pre-approval: %q", banned)
		}
	}
	other, err := Install(ClaudeCode, Scope{Root: t.TempDir()}, testProfile(home), "")
	if err != nil {
		t.Fatal(err)
	}
	if other.Hint != "" || other.Detail == "" {
		t.Fatalf("other client output changed: %q / %q", other.Hint, other.Detail)
	}
}

func TestInstallResultHintNeverInJSON(t *testing.T) {
	raw, err := json.Marshal(InstallResult{State: "pending-reload", Detail: "d", Hint: CodexApprovalHint})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "Allow") || strings.Contains(string(raw), "hint") {
		t.Fatalf("hint leaked into machine-readable result: %s", raw)
	}
}

func TestCodexHasServer(t *testing.T) {
	home := isolatedClientHome(t)
	if has, err := CodexHasServer("agent-camp"); err != nil || has {
		t.Fatalf("missing config reported as configured: %v %v", has, err)
	}
	config := filepath.Join(home, ".codex", "config.toml")
	if err := os.MkdirAll(filepath.Dir(config), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, []byte("[mcp_servers.other]\ncommand = \"x\"\n\n[mcp_servers.agent-camp]\ncommand = \"camp\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if has, err := CodexHasServer("agent-camp"); err != nil || !has {
		t.Fatalf("configured server not detected: %v %v", has, err)
	}
	if has, err := CodexHasServer("missing"); err != nil || has {
		t.Fatalf("absent server detected: %v %v", has, err)
	}
}
