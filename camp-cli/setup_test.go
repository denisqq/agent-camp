package campcli

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/denisqq/agent-camp/installer/profiles"
	"github.com/denisqq/agent-camp/internal/config"
	"github.com/denisqq/agent-camp/internal/credstore"
)

func TestSetupInstallsUsableLauncherAndRejectsRevokedCredential(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("CODEX_HOME", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("CAMP_CLIENT_CONFIG_DIR", filepath.Join(dir, "private"))
	work := t.TempDir()
	t.Chdir(work)
	revoked := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/identity" {
			if revoked {
				w.WriteHeader(403)
			}
			return
		}
		if r.Header.Get("Authorization") != "" {
			t.Error("unexpected initial authorization")
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"user_id":"user-one","agent_id":"agent-one","token":"agent-secret","workspace":"project"}`))
	}))
	defer server.Close()
	if err := setupRun(context.Background(), server.URL, "test-agent", []string{"cursor"}, false, false); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(work)
	if err != nil || len(entries) != 0 {
		t.Fatalf("setup modified task directory: %v %v", entries, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".cursor", "hooks.json")); err != nil {
		t.Fatal("setup omitted user startup hook:", err)
	}
	body, err := os.ReadFile(filepath.Join(dir, ".cursor/mcp.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Servers map[string]struct {
			Command string `json:"command"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		t.Fatal(err)
	}
	launcher := doc.Servers["agent-camp"].Command
	if !filepath.IsAbs(launcher) {
		t.Fatalf("MCP launcher is not executable path: %q", launcher)
	}
	if _, err := os.Stat(launcher); err != nil {
		t.Fatal(err)
	}
	revoked = true
	if err := setupRun(context.Background(), server.URL, "test-agent", nil, false, false); err == nil {
		t.Fatal("revoked credential accepted")
	}
}

func TestSetupJSONPreservesFailureExit(t *testing.T) {
	t.Setenv("CAMP_CLIENT_CONFIG_DIR", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) }))
	defer server.Close()
	if err := setupRun(context.Background(), server.URL, "agent", nil, true, false); err == nil {
		t.Fatal("JSON mode swallowed registration error")
	}
}

func TestRegisterNeverSendsProfileCredentialToDifferentServer(t *testing.T) {
	for _, as := range []bool{false, true} {
		t.Run(fmt.Sprint(as), func(t *testing.T) {
			t.Setenv("CAMP_CLIENT_CONFIG_DIR", t.TempDir())
			creds := credstore.Store{Dir: credstore.DefaultDir()}
			if err := creds.Save("private", "LOCAL-SECRET"); err != nil {
				t.Fatal(err)
			}
			p := profiles.Profile{Name: "existing", ServerURL: "https://original.example", CredentialRef: "private"}
			if err := (profiles.Store{Dir: profiles.DefaultDir()}).Save(p); err != nil {
				t.Fatal(err)
			}
			called := false
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Header.Get("Authorization") != "" {
					t.Error("credential leaked to another endpoint")
				}
				w.WriteHeader(403)
			}))
			defer server.Close()
			asProfile := ""
			profile := "existing"
			if as {
				asProfile = "existing"
				profile = "new"
			}
			if err := registerRun(context.Background(), server.URL, "agent", "", profile, "", asProfile); err == nil {
				t.Fatal("mismatched profile accepted")
			}
			if called {
				t.Fatal("mismatched profile should fail before network request")
			}
		})
	}
}

func TestSetupDatabaseCommandKeepsObjectStorageAndSecretsPrivate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "camp.json")
	t.Setenv("CAMP_CONFIG", path)
	t.Setenv("CAMP_CLIENT_CONFIG_DIR", t.TempDir())
	cfg := config.Defaults(t.TempDir())
	cfg.Storage = config.Storage{Mode: "s3", Root: filepath.Join(t.TempDir(), "objects"), Endpoint: "https://s3.example", Bucket: "workspace"}
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	cmd := setupDatabaseCmd()
	cmd.SetArgs([]string{"--driver", "postgres", "--database-url-stdin"})
	cmd.SetIn(strings.NewReader("postgres://user:SECRET@localhost/camp\n"))
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	got, err := config.Load(path, config.Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if got.Database.Driver != "postgres" || got.Storage.Bucket != "workspace" || got.Storage.Mode != "s3" {
		t.Fatal("setup altered object storage or omitted database choice")
	}
	b, _ := os.ReadFile(path)
	if strings.Contains(string(b), "SECRET") {
		t.Fatal("secret in configuration")
	}
}
