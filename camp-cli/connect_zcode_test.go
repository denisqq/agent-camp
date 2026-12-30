package campcli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/denisqq/agent-camp/camp-cli/clients"
	"github.com/denisqq/agent-camp/installer/profiles"
	sp "github.com/denisqq/agent-camp/installer/superpowers"
	"github.com/denisqq/agent-camp/internal/credstore"
)

func adapterCLIHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CAMP_CLIENT_CONFIG_DIR", filepath.Join(home, "private"))
	t.Setenv("CODEX_HOME", "")
	t.Setenv("CLINE_DIR", "")
	t.Setenv("CLINE_DATA_DIR", "")
	t.Setenv("CLINE_MCP_SETTINGS_PATH", "")
	work := filepath.Join(home, "project")
	if err := os.Mkdir(work, 0700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(work)
	return home
}

func adapterSnapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	snapshot := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			snapshot[path] = "dir"
			return nil
		}
		b, err := os.ReadFile(path)
		snapshot[path] = "file:" + string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func zcodeHome(t *testing.T) string {
	t.Helper()
	return adapterCLIHome(t)
}

func zcodeSnapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	return adapterSnapshot(t, root)
}

func TestZCodeBatchPreflight(t *testing.T) {
	for _, order := range [][]string{{"codex", "zcode"}, {"zcode", "codex"}} {
		for _, scope := range []string{"project", "duplicate-fallback"} {
			for _, mode := range []string{"preview", "install"} {
				t.Run(strings.Join(order, "-")+"/"+scope+"/"+mode, func(t *testing.T) {
					home := adapterCLIHome(t)
					var calls atomic.Int32
					server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						calls.Add(1)
						w.Write([]byte(`{"user_id":"owner","agent_id":"device","workspace":"workspace"}`))
					}))
					defer server.Close()
					args := append([]string{"connect"}, order...)
					args = append(args, "--server", server.URL, "--profile", "work", "--agent-name", "test")
					want := "--project"
					if scope == "project" {
						args = append(args, "--project")
					} else {
						want = ".agents/mcp.json"
						if err := os.Mkdir(filepath.Join(home, ".agents"), 0700); err != nil {
							t.Fatal(err)
						}
						if err := os.WriteFile(filepath.Join(home, ".agents", "mcp.json"), []byte(`{"mcpServers":{"x":{}},"mcpServers":{}}`), 0600); err != nil {
							t.Fatal(err)
						}
					}
					if mode == "preview" {
						args = append(args, "--print")
					}
					cmd := NewRoot()
					var out bytes.Buffer
					cmd.SetOut(&out)
					cmd.SetErr(&out)
					cmd.SetArgs(args)
					before := adapterSnapshot(t, home)
					err := cmd.Execute()
					changed := !reflect.DeepEqual(before, adapterSnapshot(t, home))
					if err == nil || !strings.Contains(filepath.ToSlash(err.Error()), want) || calls.Load() != 0 || changed {
						t.Fatalf("want preflight refusal mentioning %s, got err=%v requests=%d changed=%v", want, err, calls.Load(), changed)
					}
				})
			}
		}
	}
}

func TestZCodeRegistration(t *testing.T) {
	home := adapterCLIHome(t)
	exe := filepath.Join(home, "zcode")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", home)
	choices, _, detected, err := wizardDefaults()
	if err != nil {
		t.Fatal(err)
	}
	if detected["zcode"] || slices.Contains(choices.Clients, "zcode") {
		t.Fatal("standalone executable selected for desktop")
	}
	for _, key := range clients.ClientKeys() {
		if !knownClient(key) || !clients.KnownClient(key) || !strings.Contains(connectCmd().Use, key) || !slices.Contains(connectCmd().ValidArgs, key) {
			t.Fatalf("missing client %q", key)
		}
	}
	if !slices.Contains(clients.ClientKeys(), "zcode") {
		t.Fatal("ZCode is absent from setup")
	}
}

func TestZCodeUserOutput(t *testing.T) {
	home := adapterCLIHome(t)
	t.Setenv("CAMP_MCP_URL", "")
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/v1/identity" {
			t.Errorf("unexpected request %q", r.URL.Path)
		}
		w.Write([]byte(`{"user_id":"owner","agent_id":"device","workspace":"workspace"}`))
	}))
	defer server.Close()
	private := filepath.Join(home, "private")
	if err := (credstore.Store{Dir: filepath.Join(private, "credentials")}).Save("old-token", "PRIVATE_TOKEN"); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(home, "old-camp")
	if err := os.WriteFile(old, []byte("previous launcher"), 0700); err != nil {
		t.Fatal(err)
	}
	store := profiles.Store{Dir: filepath.Join(private, "profiles")}
	if err := store.Save(profiles.Profile{Name: "work", ServerURL: server.URL, CredentialRef: "old-token", Launcher: old}); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(home, ".zcode")
	if err := os.MkdirAll(filepath.Join(root, "cli"), 0700); err != nil {
		t.Fatal(err)
	}
	quoted, err := json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	cfg := `{"theme":"PRIVATE_SETTING","mcp":{"servers":{"team":{"command":` + string(quoted) + `,"args":["bridge","--profile","work"],"enabled":false}}}}`
	if err := os.WriteFile(filepath.Join(root, "cli", "config.json"), []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "AGENTS.md"), []byte("PRIVATE_RULE"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"--print", "--json", ""} {
		cmd := NewRoot()
		var out, diag bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&diag)
		args := []string{"connect", "zcode", "--profile", "work", "--name", "team"}
		if mode != "" {
			args = append(args, mode)
		}
		cmd.SetArgs(args)
		before := adapterSnapshot(t, home)
		calls.Store(0)
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
		if mode != "" && !json.Valid(out.Bytes()) {
			t.Fatalf("%s stdout is not one JSON document", mode)
		}
		if strings.Contains(out.String()+diag.String(), "PRIVATE_") {
			t.Fatal("unrelated content disclosed")
		}
		text := out.String()
		switch mode {
		case "--print":
			if calls.Load() != 0 || !reflect.DeepEqual(before, adapterSnapshot(t, home)) {
				t.Fatal("preview has side effects")
			}
		case "--json":
			text = diag.String()
			if !strings.Contains(text, "launcher path") {
				t.Error("missing move notice")
			}
		}
		if mode != "--print" && calls.Load() != 1 {
			t.Errorf("%s identity calls = %d", mode, calls.Load())
		}
		for _, want := range []string{"Settings → MCP Servers", "team", "Settings → Skills", "new task", "Generated files do not verify a live connection.", "Kept the Camp server disabled"} {
			if !strings.Contains(text, want) {
				t.Errorf("%q missing %q", mode, want)
			}
		}
	}
}

func TestZCodeSetupPreflight(t *testing.T) {
	for _, mode := range []string{"database", "agents", "wizard"} {
		t.Run(mode, func(t *testing.T) {
			home := adapterCLIHome(t)
			t.Setenv("CAMP_CONFIG", filepath.Join(home, "camp.json"))
			t.Setenv("CAMP_DATABASE_URL", "")
			t.Setenv("CAMP_DATABASE_DRIVER", "")
			t.Setenv("CAMP_MCP_URL", "")
			if err := os.Mkdir(filepath.Join(home, ".agents"), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(home, ".agents", "mcp.json"), []byte(`{"mcpServers":{"x":{}},"mcpServers":{}}`), 0600); err != nil {
				t.Fatal(err)
			}
			before := adapterSnapshot(t, home)
			var err error
			if mode != "wizard" {
				cmd := NewRoot()
				cmd.SetOut(io.Discard)
				cmd.SetErr(io.Discard)
				cmd.SetArgs([]string{"setup", "--non-interactive", "--clients", "codex,zcode", "--database", "sqlite", "--service=false"})
				if mode == "agents" {
					t.Setenv("CAMP_DATABASE_DRIVER", "sqlite")
					cmd.SetArgs([]string{"setup", "agents", "--clients", "zcode,codex"})
				}
				err = cmd.Execute()
			} else {
				c := setupChoices{Action: "setup", Superpowers: true, Clients: []string{"codex", "zcode"}}
				ops := wizardOperations{Install: func(context.Context, sp.Plan) error {
					t.Fatal("integration started before client validation")
					return nil
				}}
				err = executeWizardChoices(t.Context(), c, &sp.Plan{}, ops)
			}
			if err == nil || !strings.Contains(filepath.ToSlash(err.Error()), ".agents/mcp.json") {
				t.Fatalf("expected fallback refusal, got %v", err)
			}
			if !reflect.DeepEqual(before, adapterSnapshot(t, home)) {
				t.Fatal("setup changed files before refusal")
			}
		})
	}
}

func TestConnectRefusesUnsafeInstructionsBeforeWrites(t *testing.T) {
	t.Setenv("CAMP_MCP_URL", "")
	for _, order := range [][]string{{"codex", "zcode"}, {"zcode", "codex"}} {
		for _, target := range order {
			for _, mode := range []string{"preview", "install"} {
				for name, example := range map[string]string{
					"inline":     "Example: <!-- camp:bootstrap:start -->\nkeep\n<!-- camp:bootstrap:end -->",
					"fenced":     "~~~markdown\n<!-- camp:bootstrap:start -->\nkeep\n<!-- camp:bootstrap:end -->\n~~~",
					"append":     "~~~markdown\nkeep",
					"after-code": "    code\n2. next\n   ~~~md\n<!-- camp:bootstrap:start -->\nkeep\n<!-- camp:bootstrap:end -->",
				} {
					t.Run(strings.Join(order, "-")+"/"+target+"/"+mode+"/"+name, func(t *testing.T) {
						checkUnsafeInstructions(t, order, target, mode, example)
					})
				}
			}
		}
	}
}

func checkUnsafeInstructions(t *testing.T, order []string, target, mode, example string) {
	t.Helper()
	home := zcodeHome(t)
	path := filepath.Join(home, "."+target, "AGENTS.md")
	if err := os.Mkdir(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(example), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".camp-backup", []byte("previous instructions"), 0600); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		io.WriteString(w, `{"user_id":"owner","agent_id":"device","workspace":"workspace"}`)
	}))
	defer server.Close()
	private := filepath.Join(home, "private")
	if err := (credstore.Store{Dir: filepath.Join(private, "credentials")}).Save("work", "credential"); err != nil {
		t.Fatal(err)
	}
	if err := (profiles.Store{Dir: filepath.Join(private, "profiles")}).Save(profiles.Profile{Name: "work", ServerURL: server.URL, CredentialRef: "work"}); err != nil {
		t.Fatal(err)
	}
	args := []string{"connect", order[0], order[1], "--profile", "work"}
	if mode == "preview" {
		args = append(args, "--print")
	}
	cmd := NewRoot()
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs(args)
	before := zcodeSnapshot(t, home)
	err := cmd.Execute()
	after := zcodeSnapshot(t, home)
	if err == nil || !strings.Contains(filepath.ToSlash(err.Error()), "."+target+"/AGENTS.md") || calls.Load() != 0 || !reflect.DeepEqual(before, after) {
		t.Fatalf("expected refusal before HTTP and writes, got err=%v requests=%d changed=%v backup changed=%v", err, calls.Load(), !reflect.DeepEqual(before, after), before[path+".camp-backup"] != after[path+".camp-backup"])
	}
}
