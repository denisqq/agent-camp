// Client integration adapters. Each adapter merges Camp-owned entries
// into the client's MCP configuration and installs the workflow skill,
// preserving every other setting the user (or other tools) put there.
package clients

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/denisqq/agent-camp/installer/profiles"
)

// Client identifies a supported agent client.
type Client struct {
	// Key is one of the names returned by ClientKeys.
	Key string
}

// Scope selects user-wide or project-local installation.
type Scope struct {
	Project bool
	// Root is the project directory for Project scope (required) and
	// ignored otherwise.
	Root string
	// previousLauncher is valid only for this reconnect. Saving the new
	// profile can replace the last registration of the previous path.
	previousLauncher string
}

// RememberLauncher keeps the old launcher's registration through the
// profile update between preflight and installation.
func (s *Scope) RememberLauncher(profile string) error {
	p, err := (profiles.Store{Dir: profiles.DefaultDir()}).Load(profile)
	if err != nil {
		return err
	}
	if p.Name != profile {
		return fmt.Errorf("saved profile name does not match its file")
	}
	s.previousLauncher = p.Launcher
	return nil
}

// InstallResult reports what happened. State is "configured" (client files
// updated; the client may still need to reload before tools are live) or
// "pending-reload" — never a claim that tools are already connected.
type InstallResult struct {
	State         string   `json:"state"`
	Files         []string `json:"files"`
	Detail        string   `json:"detail,omitempty"`
	BootstrapMode string   `json:"bootstrap_mode"`
	// Hint is a human-only line printed after Detail by `camp connect` and
	// `camp setup`; it is never part of a machine-readable result.
	Hint string `json:"-"`
}

// CodexApprovalHint is printed once after Camp installs the Codex client. It
// names both tools that non-interactive `codex exec` refuses to confirm and the
// one-time "Allow" to choose in the interactive client. It never recommends
// pre-approving `run`, which may change documents (approved text, r2).
const CodexApprovalHint = "Если `codex exec` сообщает, что не может запросить подтверждение для `start` или `run`, откройте интерактивный Codex. Проверьте сервер, инструмент и аргументы. Для ожидаемого действия выберите разовое «Allow». Запросы могут повторяться."

// CodexDoctorHint is the conditional doctor line: it explains the request
// without predicting a refusal from the configuration file alone, because
// launch settings may differ from the file.
const CodexDoctorHint = "Если Codex просит подтвердить действие Camp, проверьте запрос в интерактивном режиме. В `codex exec` интерактивное подтверждение недоступно."

// Supported clients.
var (
	ClaudeCode       = Client{"claude-code"}
	ClaudeDesktop    = Client{"claude-desktop"}
	Codex            = Client{"codex"}
	Cursor           = Client{"cursor"}
	Hermes           = Client{"hermes"}
	Gemini           = Client{"gemini"}
	OpenCode         = Client{"opencode"}
	OpenCodeV2       = Client{"opencode-v2"}
	Cline            = Client{"cline"}
	Windsurf         = Client{"windsurf"}
	ZCode            = Client{"zcode"}
	SupportedClients = []Client{ClaudeCode, ClaudeDesktop, Codex, Cursor, Hermes, Gemini, OpenCode, OpenCodeV2, ZCode, Windsurf, Cline}
)

// Install merges the Camp MCP entry and workflow skill for one client.
// ServerName defaults to "agent-camp".
func Install(client Client, scope Scope, profile profiles.Profile, serverName string) (InstallResult, error) {
	plan, err := prepareInstall(client, scope, profile, serverName)
	if err != nil {
		return InstallResult{}, err
	}
	return applyInstall(plan)
}

func bridgeServer(profile profiles.Profile) map[string]any {
	entry := map[string]any{
		"type":    "stdio",
		"command": profile.Launcher,
		"args":    []string{"bridge", "--profile", profile.Name},
	}
	return entry
}

// windsurfServerEntry follows the shape of Windsurf's documented stdio example,
// which omits the transport type.
func windsurfServerEntry(profile profiles.Profile) map[string]any {
	return map[string]any{
		"command": profile.Launcher,
		"args":    []string{"bridge", "--profile", profile.Name},
	}
}

// zcodeServerEntry follows ZCode's documented stdio example under
// mcp.servers: command and args, without a transport type.
func zcodeServerEntry(profile profiles.Profile) map[string]any {
	return map[string]any{
		"command": profile.Launcher,
		"args":    []string{"bridge", "--profile", profile.Name},
	}
}

// Cline VS Code 4.1.25 selects stdio from command. Omit type and approval settings.
func clineServerEntry(profile profiles.Profile) map[string]any {
	return map[string]any{
		"command": profile.Launcher,
		"args":    []string{"bridge", "--profile", profile.Name},
	}
}

// installClaudeDesktop prints the merge snippet: the desktop config is a
// single JSON file the app owns; Camp never rewrites it silently.
func installClaudeDesktop(profile profiles.Profile, serverName string) (InstallResult, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return InstallResult{}, err
	}
	path := filepath.Join(home, "Library", "Application Support", "Claude", "claude_desktop_config.json")
	entry, _ := json.MarshalIndent(map[string]any{serverName: bridgeServer(profile)}, "", "  ")
	return InstallResult{State: "configured", Detail: fmt.Sprintf("merge into %s:\n%s", path, entry)}, nil
}

// ClientKeys returns the names accepted by setup and connect.
func ClientKeys() []string {
	keys := make([]string, 0, len(SupportedClients))
	for _, client := range SupportedClients {
		keys = append(keys, client.Key)
	}
	return keys
}
func KnownClient(key string) bool {
	for _, client := range SupportedClients {
		if client.Key == key {
			return true
		}
	}
	return false
}
func nativeClient(client Client) bool {
	return client == Hermes || client == Gemini || client == OpenCode || client == OpenCodeV2 || client == ZCode || client == Windsurf
}
