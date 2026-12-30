package campcli

import (
	"bytes"
	"encoding/json"
	"github.com/denisqq/agent-camp/camp-cli/clients"
	"github.com/denisqq/agent-camp/installer/profiles"
	"github.com/denisqq/agent-camp/internal/credstore"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestProjectConnectPreviewNoWrites(t *testing.T) {
	dir := t.TempDir()
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chdir(previous) })
	root := NewRoot()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetArgs([]string{"connect", "codex", "--project", "--print"})
	if err = root.Execute(); err != nil {
		t.Fatal(err)
	}
	var preview struct {
		Files []struct{ Path, Content string } `json:"files"`
	}
	if err = json.Unmarshal(out.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	if len(preview.Files) != 3 {
		t.Fatalf("incomplete preview: %s", out.String())
	}
	for _, file := range preview.Files {
		if !filepath.IsAbs(file.Path) || file.Content == "" {
			t.Fatalf("incomplete edit: %+v", file)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("preview wrote files: %v", entries)
	}
}

func TestAdditionalHarnessConnectPreview(t *testing.T) {
	for _, client := range []string{"hermes", "gemini", "opencode", "opencode-v2"} {
		t.Run(client, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("HERMES_HOME", "")
			t.Setenv("GEMINI_CLI_HOME", "")
			t.Setenv("XDG_CONFIG_HOME", "")
			t.Setenv("OPENCODE_CONFIG_DIR", "")
			t.Setenv("OPENCODE_CONFIG", "")
			t.Setenv("OPENCODE_CONFIG_CONTENT", "")
			// Policies inherited from the environment must not reach the preview
			// either; mirror clients.isolatedClientHome for the ad-hoc cases here.
			t.Setenv("OPENCODE_DISABLE_CLAUDE_CODE", "")
			t.Setenv("OPENCODE_DISABLE_CLAUDE_CODE_PROMPT", "")
			t.Setenv("GEMINI_CLI_SYSTEM_DEFAULTS_PATH", filepath.Join(home, "absent-policy", "system-defaults.json"))
			t.Setenv("GEMINI_CLI_SYSTEM_SETTINGS_PATH", filepath.Join(home, "absent-policy", "settings.json"))
			if client == "hermes" {
				if err := os.MkdirAll(filepath.Join(home, ".hermes"), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(home, ".hermes/SOUL.md"), []byte("Probe identity"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			root := NewRoot()
			var out bytes.Buffer
			root.SetOut(&out)
			root.SetArgs([]string{"connect", client, "--print"})
			if err := root.Execute(); err != nil {
				t.Fatal(err)
			}
			var preview struct{ Files []struct{ Path string } }
			if err := json.Unmarshal(out.Bytes(), &preview); err != nil {
				t.Fatal(err)
			}
			if len(preview.Files) != 3 {
				t.Fatal(out.String())
			}
			for _, file := range preview.Files {
				if filepath.Base(file.Path) == "SOUL.md" {
					continue
				}
				if _, err := os.Stat(file.Path); !os.IsNotExist(err) {
					t.Fatal("preview wrote", file.Path)
				}
			}
		})
	}
}

func TestConnectMultipleInstallsAndDeduplicates(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("GEMINI_CLI_HOME", "")
	t.Setenv("CAMP_CLIENT_CONFIG_DIR", filepath.Join(home, "private"))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{}`)) }))
	defer server.Close()
	if err := (credstore.Store{Dir: filepath.Join(home, "private/credentials")}).Save("remote-token", "credential"); err != nil {
		t.Fatal(err)
	}
	if err := (profiles.Store{Dir: filepath.Join(home, "private/profiles")}).Save(profiles.Profile{Name: "remote", ServerURL: server.URL, CredentialRef: "remote-token"}); err != nil {
		t.Fatal(err)
	}

	root := NewRoot()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetArgs([]string{"connect", "codex,claude-code", "codex", "--profile", "remote"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{".codex/config.toml", ".claude.json", ".agents/skills/using-agent-camp/SKILL.md", ".claude/skills/using-agent-camp/SKILL.md"} {
		if _, err := os.Stat(filepath.Join(home, rel)); err != nil {
			t.Fatal(rel, err)
		}
	}
	body, err := os.ReadFile(filepath.Join(home, ".codex/config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(body, []byte(`"remote"`)) {
		t.Fatal("profile not forwarded", string(body))
	}
	if bytes.Count(out.Bytes(), []byte("updated "+filepath.Join(home, ".codex/config.toml"))) != 1 {
		t.Fatal("duplicate installation", out.String())
	}
}

func TestConnectUpgradesOnlyRegisteredLauncher(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	private := filepath.Join(home, "private")
	t.Setenv("CAMP_CLIENT_CONFIG_DIR", private)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{}`)) }))
	defer server.Close()
	if err := (credstore.Store{Dir: filepath.Join(private, "credentials")}).Save("remote-token", "credential"); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(home, "camp-v1")
	if err := os.WriteFile(old, []byte("old version"), 0o700); err != nil {
		t.Fatal(err)
	}
	store := profiles.Store{Dir: filepath.Join(private, "profiles")}
	if err := store.Save(profiles.Profile{Name: "remote", ServerURL: server.URL, CredentialRef: "remote-token", Launcher: old}); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(home, ".claude.json")
	quoted, err := json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	original := `{"mcpServers":{"agent-camp":{"command":` + string(quoted) + `,"args":["bridge","--profile","remote"]}}}`
	if err := os.WriteFile(config, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	root := NewRoot()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetArgs([]string{"connect", "claude-code", "--profile", "remote"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	saved, err := store.Load("remote")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		MCPServers map[string]struct{ Command string }
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if saved.Launcher == "" || saved.Launcher == old || doc.MCPServers["agent-camp"].Command != saved.Launcher || !strings.Contains(out.String(), "Updated the launcher path") {
		t.Fatal("profile and client did not both move to the new launcher")
	}
}

func TestConnectMultiplePreflightsBeforeWrites(t *testing.T) {
	for _, last := range []string{"unknown-client", "claude-code"} {
		t.Run(last, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("CODEX_HOME", "")
			t.Setenv("CLAUDE_CONFIG_DIR", "")
			if last == "claude-code" {
				if err := os.WriteFile(filepath.Join(home, ".claude.json"), []byte(`{broken`), 0600); err != nil {
					t.Fatal(err)
				}
			}
			root := NewRoot()
			root.SetOut(&bytes.Buffer{})
			root.SetErr(&bytes.Buffer{})
			root.SetArgs([]string{"connect", "codex", last})
			if err := root.Execute(); err == nil {
				t.Fatal("accepted invalid final client")
			}
			if _, err := os.Stat(filepath.Join(home, ".codex")); !os.IsNotExist(err) {
				t.Fatal("earlier client partially installed")
			}
		})
	}
}

func TestConnectMultiplePreviewIsSingleJSON(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	root := NewRoot()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetArgs([]string{"connect", "codex", "claude-code", "--print"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	var preview struct {
		Clients []struct {
			Client  string
			Preview json.RawMessage
		}
	}
	if err := json.Unmarshal(out.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	if len(preview.Clients) != 2 || preview.Clients[0].Client != "codex" || preview.Clients[1].Client != "claude-code" {
		t.Fatal(out.String())
	}
	entries, err := os.ReadDir(home)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatal("preview wrote", entries)
	}
}

func TestConnectRejectsMixedOpenCodeSchemas(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	root := NewRoot()
	root.SetOut(&bytes.Buffer{})
	root.SetErr(&bytes.Buffer{})
	root.SetArgs([]string{"connect", "opencode", "opencode-v2"})
	if err := root.Execute(); err == nil {
		t.Fatal("accepted incompatible schemas for one harness")
	}
	entries, _ := os.ReadDir(home)
	if len(entries) != 0 {
		t.Fatal("wrote before rejecting incompatible schemas")
	}
}

func TestConnectMultiplePreservesProjectFallbackInstructions(t *testing.T) {
	for _, fallback := range []string{"CLAUDE.md", "CONTEXT.md"} {
		for _, order := range [][]string{{"codex", "opencode"}, {"opencode", "codex"}} {
			for _, mode := range []string{"batch", "separate"} {
				t.Run(fallback+"/"+order[0]+"/"+mode, func(t *testing.T) {
					t.Setenv("HOME", t.TempDir())
					for _, key := range []string{"CODEX_HOME", "OPENCODE_CONFIG", "OPENCODE_CONFIG_CONTENT", "OPENCODE_DISABLE_CLAUDE_CODE", "OPENCODE_DISABLE_CLAUDE_CODE_PROMPT"} {
						t.Setenv(key, "")
					}
					project := t.TempDir()
					t.Chdir(project)
					const rules = "Private project rule: run custom validation.\n"
					if err := os.WriteFile(filepath.Join(project, fallback), []byte(rules), 0600); err != nil {
						t.Fatal(err)
					}
					var preview bytes.Buffer
					if err := connectMultiple(&preview, order, "http://localhost:8090", "local", "agent-camp", true, true); err != nil {
						t.Fatal(err)
					}
					if bytes.Contains(preview.Bytes(), []byte(rules)) || !bytes.Contains(preview.Bytes(), []byte("AGENTS.override.md")) {
						t.Fatal("preview must show the override without leaking existing rules")
					}
					entries, err := os.ReadDir(project)
					if err != nil || len(entries) != 1 {
						t.Fatal("preview wrote files", entries, err)
					}
					batches := [][]string{order}
					if mode == "separate" {
						batches = [][]string{{order[0]}, {order[1]}}
					}
					for i := 0; i < 2; i++ {
						for _, batch := range batches {
							if err := connectMultiple(&bytes.Buffer{}, batch, "http://localhost:8090", "local", "agent-camp", false, true); err != nil {
								t.Fatal(err)
							}
						}
					}
					if _, err := os.Stat(filepath.Join(project, "AGENTS.md")); !os.IsNotExist(err) {
						t.Fatal("created AGENTS.md which shadows OpenCode fallback", err)
					}
					for _, file := range []string{fallback, "AGENTS.override.md"} {
						body, err := os.ReadFile(filepath.Join(project, file))
						if err != nil || bytes.Count(body, []byte("<!-- camp:bootstrap:start -->")) != 1 {
							t.Fatal("missing or duplicated bootstrap", file, err)
						}
						if file == fallback && !bytes.Contains(body, []byte(rules)) {
							t.Fatal("lost existing project rules")
						}
					}
				})
			}
		}
	}
}

func TestConnectNewDeviceWithInvitation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CAMP_CLIENT_CONFIG_DIR", filepath.Join(home, "private"))
	t.Setenv("CODEX_HOME", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/identity" {
			w.Write([]byte(`{}`))
			return
		}
		var req map[string]string
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		if req["invitation"] != "invite.code" {
			w.WriteHeader(403)
			w.Write([]byte(`{"error":"invitation_required"}`))
			return
		}
		calls.Add(1)
		w.Write([]byte(`{"user_id":"owner","agent_id":"device","workspace":"workspace"}`))
	}))
	defer server.Close()
	for i := 0; i < 2; i++ {
		root := NewRoot()
		root.SetOut(&bytes.Buffer{})
		root.SetErr(&bytes.Buffer{})
		args := []string{"connect", "codex", "claude-code", "--server", server.URL, "--profile", "work"}
		if i == 0 {
			args = append(args, "--invite-stdin")
			root.SetIn(strings.NewReader("invite.code\n"))
		}
		root.SetArgs(args)
		if err := root.Execute(); err != nil {
			t.Fatal(err)
		}
	}
	if calls.Load() != 1 {
		t.Fatal("repeated identity provisioning", calls.Load())
	}
	for _, rel := range []string{".codex/config.toml", ".claude.json"} {
		if _, err := os.Stat(filepath.Join(home, rel)); err != nil {
			t.Fatal(err)
		}
	}
	p, err := (profiles.Store{Dir: filepath.Join(home, "private/profiles")}).Load("work")
	if err != nil || p.AgentID != "device" || p.ServerURL != server.URL {
		t.Fatal(p, err)
	}
}
func TestConnectPreviewRejectsInvitationBeforeReading(t *testing.T) {
	root := NewRoot()
	root.SetOut(&bytes.Buffer{})
	root.SetErr(&bytes.Buffer{})
	root.SetIn(panicReader{})
	root.SetArgs([]string{"connect", "codex", "--print", "--invite-stdin"})
	if err := root.Execute(); err == nil {
		t.Fatal("preview accepted invitation")
	}
}

func TestConnectReportsVerifiedAccessAndNextSteps(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CAMP_CLIENT_CONFIG_DIR", filepath.Join(home, "private"))
	t.Setenv("CODEX_HOME", "")
	t.Setenv("HERMES_HOME", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/identity":
			w.Write([]byte(`{}`))
		case "/v1/connections":
			w.Write([]byte(`{"user_id":"owner","agent_id":"device","workspace":"workspace"}`))
		default:
			w.Write([]byte(`{}`))
		}
	}))
	defer server.Close()

	root := NewRoot()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&bytes.Buffer{})
	root.SetArgs([]string{"connect", "codex", "--server", server.URL})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"server access verified",
		"pending reload",
		"Start a new Codex session",
		"camp doctor --profile ",
		"map()",
	} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("connect output missing %q:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "--write") {
		t.Fatal("connect recommends a write")
	}
}

type panicReader struct{}

func (panicReader) Read([]byte) (int, error) { panic("stdin must not be read") }

func TestConnectionClientType(t *testing.T) {
	if got := connectionClientType(nil); got != "" {
		t.Fatalf("no clients: %q", got)
	}
	if got := connectionClientType([]string{"codex", "claude-code"}); got != "codex" {
		t.Fatalf("first client wins: %q", got)
	}
}

// The hint is a human line: once in the text output, never in --json stdout,
// and never in the print-only preview.
func TestConnectCodexHintOnceOutsideJSON(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CAMP_CLIENT_CONFIG_DIR", filepath.Join(home, "private"))
	t.Setenv("CODEX_HOME", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/identity" {
			w.Write([]byte(`{}`))
			return
		}
		var req map[string]string
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		if req["invitation"] != "invite.code" {
			w.WriteHeader(403)
			w.Write([]byte(`{"error":"invitation_required"}`))
			return
		}
		w.Write([]byte(`{"user_id":"owner","agent_id":"device","workspace":"workspace"}`))
	}))
	defer server.Close()
	first := true
	run := func(extra ...string) (stdout, stderr string) {
		root := NewRoot()
		var out, errb bytes.Buffer
		root.SetOut(&out)
		root.SetErr(&errb)
		args := append([]string{"connect", "codex", "--server", server.URL, "--profile", "hintwork"}, extra...)
		if first {
			args = append(args, "--invite-stdin")
			root.SetIn(strings.NewReader("invite.code\n"))
			first = false
		}
		root.SetArgs(args)
		if err := root.Execute(); err != nil {
			t.Fatal(err)
		}
		return out.String(), errb.String()
	}
	stdout, stderr := run("--json")
	if strings.Contains(stdout, clients.CodexApprovalHint) || !json.Valid([]byte(strings.TrimSpace(stdout))) {
		t.Fatalf("--json stdout must stay machine-readable:\n%s", stdout)
	}
	if strings.Count(stderr, clients.CodexApprovalHint) != 1 {
		t.Fatalf("--json stderr must carry the hint once:\n%s", stderr)
	}
	stdout, stderr = run()
	if strings.Count(stdout+stderr, clients.CodexApprovalHint) != 1 {
		t.Fatalf("text output must carry the hint exactly once:\n%s\n%s", stdout, stderr)
	}
	stdout, stderr = run("--print")
	if strings.Contains(stdout+stderr, clients.CodexApprovalHint) {
		t.Fatalf("preview must not print the hint:\n%s\n%s", stdout, stderr)
	}
}
