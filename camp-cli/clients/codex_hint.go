package clients

import (
	"os"
	"path/filepath"
	"strings"
)

// User-facing text approved by Denis 30.12.2026 (/specs/codex-connect-hint r2).
// It names the refusal cause, the next step and the one-time approval, and it
// never recommends pre-approving `run`, which may write. Keep the wording
// replaceable: it is the only place these strings live.
const (
	CodexConnectHint = "Если `codex exec` сообщает, что не может запросить подтверждение для `start` или `run`, откройте интерактивный Codex. Проверьте сервер, инструмент и аргументы. Для ожидаемого действия выберите разовое «Allow». Запросы могут повторяться."
	CodexDoctorHint  = "Если Codex просит подтвердить действие Camp, проверьте запрос в интерактивном режиме. В `codex exec` интерактивное подтверждение недоступно."
)

// codexHint is printed for the human after `camp connect --clients codex`.
// It is deliberately empty for every other client.
func codexHint(client Client) string {
	if client == Codex {
		return CodexConnectHint
	}
	return ""
}

// CodexConfigPath is the user-level Codex config the adapter writes.
func CodexConfigPath() string {
	if custom := os.Getenv("CODEX_HOME"); custom != "" && filepath.IsAbs(custom) {
		return filepath.Join(custom, "config.toml")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".codex", "config.toml")
}

// CodexConfigMentionsProfile reports whether the Codex config starts the Camp
// bridge for exactly this profile. It says nothing about approval settings:
// launch flags may differ from the file.
func CodexConfigMentionsProfile(profile string) bool {
	raw, err := os.ReadFile(CodexConfigPath())
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if !strings.Contains(line, "bridge") || !strings.Contains(line, "--profile") {
			continue
		}
		for _, quoted := range []string{"\"" + profile + "\"", "'" + profile + "'"} {
			if strings.Contains(line, quoted) {
				return true
			}
		}
	}
	return false
}
