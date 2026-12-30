package clients

import (
	"encoding/json"
	"fmt"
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

// Doctor's predicate is bound to the profile: the exact launcher and the exact
// bridge arguments inside one server table, at user level or in the current
// project. Another profile's entry or a missing file does not count.
func TestCodexConfigured(t *testing.T) {
	home := isolatedClientHome(t)
	p := testProfile(home)
	if CodexConfigured(p) {
		t.Fatal("missing configuration reported as configured")
	}
	config := filepath.Join(home, ".codex", "config.toml")
	if err := os.MkdirAll(filepath.Dir(config), 0o700); err != nil {
		t.Fatal(err)
	}
	written, err := mergeCodexServer([]byte("[mcp_servers.other]\ncommand = \"x\"\n"), "agent-camp", p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, written, 0o600); err != nil {
		t.Fatal(err)
	}
	if !CodexConfigured(p) {
		t.Fatal("Camp entry for this profile not detected")
	}
	other := p
	other.Name = "another"
	if CodexConfigured(other) {
		t.Fatal("entry for another profile detected")
	}
	other = p
	other.Launcher = "/elsewhere/camp"
	if CodexConfigured(other) {
		t.Fatal("entry with another launcher detected")
	}
	// Project configuration counts only for the current project.
	project := t.TempDir()
	t.Chdir(project)
	if err := os.MkdirAll(filepath.Join(project, ".codex"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, ".codex", "config.toml"), written, 0o600); err != nil {
		t.Fatal(err)
	}
	if !CodexConfigured(p) {
		t.Fatal("project-level entry not detected")
	}
	// Comments and values that merely contain the text are not active
	// assignments: a commented-out entry for this profile next to an active
	// entry for another profile must not count (review of #29).
	commented := fmt.Sprintf("[mcp_servers.agent-camp]\n# command = %q\n# args = [%q, %q, %q]\ncommand = \"/elsewhere/camp\"\nargs = [\"bridge\", \"--profile\", \"another\"]\nnote = %q\n", p.Launcher, "bridge", "--profile", p.Name, "args = [\"bridge\", \"--profile\", \""+p.Name+"\"]")
	if codexConfigHasBridge(commented, p) {
		t.Fatal("commented or embedded text counted as an active entry")
	}
	// A quoted table name is ambiguous and must not count.
	if err := os.WriteFile(config, []byte("[\"mcp_servers\".\"agent-camp\"]\ncommand = \""+p.Launcher+"\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(project, ".codex", "config.toml")); err != nil {
		t.Fatal(err)
	}
	if CodexConfigured(p) {
		t.Fatal("quoted table name counted as configured")
	}
}
