package campcli

import (
	"bytes"
	"context"
	"errors"
	"github.com/denisqq/agent-camp/installer/profiles"
	sp "github.com/denisqq/agent-camp/installer/superpowers"
	"github.com/denisqq/agent-camp/installer/workspace"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWizardExecutionHonorsSections(t *testing.T) {
	var calls []string
	ops := wizardOperations{Setup: func(context.Context, setupChoices) error { calls = append(calls, "setup"); return nil }, Connect: func(context.Context, setupChoices) error { calls = append(calls, "connect"); return nil }, Install: func(context.Context, sp.Plan) error { calls = append(calls, "integration"); return nil }, Bind: func(context.Context, setupChoices) error { calls = append(calls, "bind"); return nil }, Check: func(context.Context, string) error { calls = append(calls, "check"); return nil }}
	c := setupChoices{Action: "setup", Superpowers: true, Bind: true}
	if err := executeWizardChoices(context.Background(), c, &sp.Plan{}, ops); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 4 || calls[0] != "integration" || calls[1] != "setup" || calls[2] != "bind" || calls[3] != "check" {
		t.Fatal(calls)
	}
	calls = nil
	c.Action = "integrations"
	c.Bind = false
	if err := executeWizardChoices(context.Background(), c, &sp.Plan{}, ops); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 3 || calls[1] != "connect" {
		t.Fatal(calls)
	}
}
func TestWizardFailureStopsDependentSteps(t *testing.T) {
	called := false
	ops := wizardOperations{Install: func(context.Context, sp.Plan) error { return errors.New("conflict") }, Setup: func(context.Context, setupChoices) error { called = true; return nil }}
	if executeWizardChoices(context.Background(), setupChoices{Action: "setup", Superpowers: true}, &sp.Plan{}, ops) == nil || called {
		t.Fatal("continued after failed integration")
	}
}
func TestWizardRestoresNamedProfileIdentity(t *testing.T) {
	t.Setenv("CAMP_CLIENT_CONFIG_DIR", t.TempDir())
	store := profiles.Store{Dir: profiles.DefaultDir()}
	for _, name := range []string{"personal", "work"} {
		if err := store.Save(profiles.Profile{Name: name, ServerURL: "https://camp.example"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := saveWizardChoices(setupChoices{Server: "https://camp.example", Profile: "work"}); err != nil {
		t.Fatal(err)
	}
	c, _, _, err := wizardDefaults()
	if err != nil || c.Profile != "work" {
		t.Fatalf("named account lost %+v %v", c, err)
	}
}
func TestWizardSavedConnectionInstallsActualClient(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CODEX_HOME", "")
	t.Setenv("CAMP_CLIENT_CONFIG_DIR", filepath.Join(home, "private"))
	cmd := setupCmd()
	cmd.SetOut(io.Discard)
	ops := setupWizardOperations(cmd)
	c := setupChoices{Server: "https://camp.example", Profile: "work", UseProfile: true, Clients: []string{"codex"}}
	for _, apply := range []func(context.Context, setupChoices) error{ops.Setup, ops.Connect} {
		if err := apply(t.Context(), c); err != nil {
			t.Fatal("saved connection failed", err)
		}
	}
	b, err := os.ReadFile(filepath.Join(home, ".codex/config.toml"))
	if err != nil || !strings.Contains(string(b), "work") {
		t.Fatal("selected profile not configured", err)
	}
}
func TestWizardExplicitBindingSkipsSecondPicker(t *testing.T) {
	t.Setenv("CAMP_CLIENT_CONFIG_DIR", t.TempDir())
	s := mcp.NewServer(&mcp.Implementation{Name: "bind-fixture", Version: "1"}, nil)
	mcp.AddTool(s, &mcp.Tool{Name: "map"}, func(context.Context, *mcp.CallToolRequest, map[string]any) (*mcp.CallToolResult, map[string]any, error) {
		return nil, map[string]any{"location": map[string]any{"path": "/"}, "coverage": "complete"}, nil
	})
	server := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, nil))
	defer server.Close()
	(profiles.Store{Dir: profiles.DefaultDir()}).Save(profiles.Profile{Name: "fixture", ServerURL: server.URL, Launcher: "/tmp/camp-wizard"})
	repo := t.TempDir()
	cmd := setupCmd()
	cmd.SetContext(t.Context())
	cmd.SetIn(strings.NewReader("\x03"))
	var out bytes.Buffer
	cmd.SetOut(&out)
	if err := setupWizardOperations(cmd).Bind(t.Context(), setupChoices{Repo: repo, Profile: "fixture", BindSpace: "chosen"}); err != nil {
		t.Fatal(err)
	}
	b, err := workspace.LoadBinding(repo)
	if err != nil || b.SpaceID != "chosen" {
		t.Fatal("explicit space ignored", err)
	}
	if strings.Contains(out.String(), "Workspace for this folder") {
		t.Fatal("opened an unrequested picker")
	}
}

func TestClineWizardSelection(t *testing.T) {
	adapterCLIHome(t)
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "cline"), []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	c, _, detected, err := wizardDefaults()
	if err != nil || detected["cline"] || len(c.Clients) != 0 {
		t.Fatalf("CLI detected as extension: %v %v", c.Clients, err)
	}
	c.Clients = []string{"cline"}
	if err := saveWizardChoices(c); err != nil {
		t.Fatal(err)
	}
	c, _, _, err = wizardDefaults()
	if err != nil || len(c.Clients) != 1 || c.Clients[0] != "cline" {
		t.Fatalf("lost explicit selection: %v %v", c.Clients, err)
	}
}

func TestSQLitePathWizard(t *testing.T) {
	sqlitePathHome(t)
	for _, tc := range []struct {
		action, server string
		saved          bool
		want           string
	}{
		{"setup", "", false, ""}, {"agents", "", false, ""},
		{"setup", "", true, "setup check"}, {"setup", "http://127.0.0.1:8000", false, "setup check"},
		{"integrations", "", true, "connect check"}, {"doctor", "", true, "check"},
	} {
		for _, install := range []bool{false, true} {
			var calls []string
			ops := wizardOperations{
				Setup:   func(context.Context, setupChoices) error { calls = append(calls, "setup"); return nil },
				Connect: func(context.Context, setupChoices) error { calls = append(calls, "connect"); return nil },
				Check:   func(context.Context, string) error { calls = append(calls, "check"); return nil },
				Install: func(context.Context, sp.Plan) error { calls = append(calls, "install"); return nil },
				Bind:    func(context.Context, setupChoices) error { calls = append(calls, "bind"); return nil },
			}
			c := setupChoices{Action: tc.action, Server: tc.server, UseProfile: tc.saved, Superpowers: install, Bind: tc.want == ""}
			err := executeWizardChoices(t.Context(), c, &sp.Plan{}, ops)
			if tc.want == "" {
				if err == nil || !strings.Contains(err.Error(), "sqlite_path_conflict") || len(calls) != 0 {
					t.Errorf("%s: expected refusal before operations, got %v %v", tc.action, calls, err)
				}
				continue
			}
			want := tc.want
			if install && tc.action != "doctor" {
				want = "install " + want
			}
			if err != nil || strings.Join(calls, " ") != want {
				t.Errorf("%s: want %s, got %v %v", tc.action, want, calls, err)
			}
		}
	}
}
