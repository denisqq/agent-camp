package campcli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func captureStdout(t *testing.T, fn func() error) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	runErr := fn()
	w.Close()
	os.Stdout = old
	buf := make([]byte, 64*1024)
	n, _ := r.Read(buf)
	if runErr != nil {
		t.Fatal(runErr)
	}
	return string(buf[:n])
}

func TestDoctorPrintsCodexHintOnlyForHumans(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", "")
	t.Setenv("CAMP_CLIENT_CONFIG_DIR", filepath.Join(home, "private"))
	if err := os.MkdirAll(filepath.Join(home, "private", "profiles"), 0o755); err != nil {
		t.Fatal(err)
	}
	profile := `{"name":"work","server_url":"http://127.0.0.1:1/","credential_ref":"agent-test"}`
	if err := os.WriteFile(filepath.Join(home, "private", "profiles", "profile-work.json"), []byte(profile), 0o600); err != nil {
		t.Fatal(err)
	}
	codexHome := filepath.Join(home, ".codex")
	if err := os.MkdirAll(codexHome, 0o755); err != nil {
		t.Fatal(err)
	}
	config := "[mcp_servers.agent-camp]\ncommand = \"/usr/local/bin/camp\"\nargs = [\"bridge\", \"--profile\", \"work\"]\n"
	if err := os.WriteFile(filepath.Join(codexHome, "config.toml"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}

	human := captureStdout(t, func() error { return doctorRun("work", false, false) })
	if !strings.Contains(human, "codex: Если Codex просит подтвердить действие Camp") {
		t.Fatalf("human output lacks the codex hint:\n%s", human)
	}

	machine := captureStdout(t, func() error { return doctorRun("work", false, true) })
	var reports []map[string]any
	if err := json.Unmarshal([]byte(machine), &reports); err != nil {
		t.Fatalf("json output not valid JSON: %v\n%s", err, machine)
	}
	if strings.Contains(machine, "Если Codex") {
		t.Fatalf("hint leaked into doctor JSON:\n%s", machine)
	}
}
