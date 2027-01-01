package campcli

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/denisqq/agent-camp/internal/config"
)

func sqlitePathHome(t *testing.T) string {
	t.Helper()
	home := adapterCLIHome(t)
	for _, key := range []string{"CAMP_DATABASE_DRIVER", "CAMP_DATABASE_URL", "CAMP_MCP_URL"} {
		t.Setenv(key, "")
	}
	t.Setenv("CAMP_STORE", "file")
	t.Setenv("CAMP_RUNTIME_VERSION", "dev")
	t.Setenv("CAMP_ROOT", filepath.Join(home, "A"))
	t.Setenv("CAMP_CONFIG", filepath.Join(home, "camp.json"))
	for _, n := range []string{"control", "index"} {
		t.Setenv("CAMP_"+strings.ToUpper(n)+"_PATH", filepath.Join(home, "camp-data", n+".sqlite"))
	}
	return home
}

func TestSQLitePathCLIProcess(t *testing.T) {
	if len(os.Args) < 4 || os.Args[2] != "--" {
		return
	}
	os.Args = append([]string{"camp"}, os.Args[3:]...)
	Execute()
	os.Exit(0)
}

func sqliteCLI(t *testing.T, args string, code int) (string, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], append([]string{"-test.run=^TestSQLitePathCLIProcess$", "--"}, strings.Fields(args)...)...)
	var out, stderr strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	err := cmd.Run()
	if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != code {
		t.Fatalf("%s: expected %d, got %v %s", args, code, err, stderr.String())
	}
	return out.String(), stderr.String()
}

func TestSQLitePathConfig(t *testing.T) {
	home := sqlitePathHome(t)
	before := adapterSnapshot(t, home)
	out, msg := sqliteCLI(t, "config", 0)
	if !strings.Contains(msg, "sqlite_path_conflict") || !maps.Equal(before, adapterSnapshot(t, home)) {
		t.Fatal("missing warning or side effect", msg)
	}
	for _, n := range []string{"control", "index"} {
		old := filepath.Join(home, "A", n+".sqlite")
		explicit := filepath.Join(home, "camp-data", n+".sqlite")
		if !strings.Contains(msg, explicit) || !strings.Contains(msg, old) || !strings.Contains(out, old) {
			t.Fatal(n, msg)
		}
		if err := os.MkdirAll(filepath.Dir(old), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(old, []byte("existing"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	alias := filepath.Join(home, "camp-data")
	if err := os.Symlink(filepath.Join(home, "A"), alias); err != nil {
		t.Fatal(err)
	}
	if again, warn := sqliteCLI(t, "config", 0); again != out || warn != "" {
		t.Fatal("expected previous paths without warning", warn)
	}
	if err := os.Remove(alias); err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, "control.sqlite"), []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, alias); err != nil {
		t.Fatal(err)
	}
	if again, warn := sqliteCLI(t, "config", 0); again != out || !strings.Contains(warn, "CAMP_CONTROL_PATH") {
		t.Fatal("target change missed", warn)
	}
}

func TestSQLitePathSetup(t *testing.T) {
	for _, args := range []string{"--non-interactive --service=false", "--non-interactive --json --service=false", "--non-interactive --clients codex --integrations superpowers", "agents --clients codex", "storage --mode file", "database --driver postgres", "database --driver postgres --migrated"} {
		t.Run(args, func(t *testing.T) {
			home := sqlitePathHome(t)
			if strings.Contains(args, "superpowers") {
				if err := os.MkdirAll(filepath.Join(home, ".agents", "skills", "superpowers"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("CAMP_DATABASE_URL", "postgres://PRIVATE.invalid/example")
			before := adapterSnapshot(t, home)
			out, msg := sqliteCLI(t, "setup "+args, 1)
			if strings.Count(msg, "sqlite_path_conflict") != 1 || strings.Contains(out+msg, "PRIVATE") || !maps.Equal(before, adapterSnapshot(t, home)) {
				t.Fatalf("expected one safe refusal before writes: %s", msg)
			}
			if !strings.Contains(args, "--json") {
				if out != "" {
					t.Fatal("unexpected stdout")
				}
				return
			}
			var got struct {
				Code      string
				Conflicts []map[string]string
			}
			if err := json.Unmarshal([]byte(out), &got); err != nil || got.Code != "sqlite_path_conflict" || len(got.Conflicts) != 2 {
				t.Fatal("invalid conflict JSON", err)
			}
			for i, n := range []string{"control", "index"} {
				want := map[string]string{"variable": "CAMP_" + strings.ToUpper(n) + "_PATH", "config": filepath.Join(home, "camp.json"), "previous": filepath.Join(home, "A", n+".sqlite"), "explicit": filepath.Join(home, "camp-data", n+".sqlite")}
				if !maps.Equal(got.Conflicts[i], want) {
					t.Fatal(got.Conflicts[i])
				}
			}
		})
	}
	t.Run("remote", func(t *testing.T) {
		sqlitePathHome(t)
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			calls.Add(1)
			w.WriteHeader(403)
			fmt.Fprint(w, `{"error":"invitation_required"}`)
		}))
		defer srv.Close()
		_, msg := sqliteCLI(t, "setup --non-interactive --server "+srv.URL+" --profile work --clients codex", 1)
		if calls.Load() != 1 || !strings.Contains(msg, "invitation") {
			t.Fatal(calls.Load(), msg)
		}
	})
}

func TestSQLitePathResave(t *testing.T) {
	home := sqlitePathHome(t)
	t.Setenv("CAMP_ROOT", "")
	for range 2 {
		for _, args := range []string{"setup storage --mode file", "setup database --driver sqlite"} {
			sqliteCLI(t, args, 0)
			path := os.Getenv("CAMP_CONFIG")
			body, err := os.ReadFile(path)
			if err != nil || !strings.Contains(string(body), "camp-data/objects") {
				t.Fatal("missing relative root", err)
			}
			cfg, err := config.Load(path, config.Overrides{})
			if err != nil || cfg.CheckSQLitePaths(false) != nil || cfg.ControlPath != filepath.Join(home, "camp-data", "control.sqlite") || cfg.IndexPath != filepath.Join(home, "camp-data", "index.sqlite") {
				t.Fatal("paths changed", err)
			}
		}
	}
}

func setupServicePaths(t *testing.T) string {
	t.Helper()
	home := sqlitePathHome(t)
	t.Setenv("CAMP_LISTEN", "127.0.0.1:0")
	t.Setenv("PATH", home)
	if err := os.Mkdir(filepath.Join(home, "A"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(os.Getenv("CAMP_CONFIG"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "camp-server"), []byte("#!/bin/sh\necho called > \"$HOME/called\"\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	return home
}

func TestSQLitePathService(t *testing.T) {
	for _, entry := range []string{"up", "server up", "startLocalService"} {
		t.Run(entry, func(t *testing.T) {
			home := setupServicePaths(t)
			status, _ := sqliteCLI(t, "status", 0)
			before := adapterSnapshot(t, home)
			if entry == "startLocalService" {
				if err := startLocalService(); err == nil || !strings.Contains(err.Error(), "sqlite_path_conflict") {
					t.Fatalf("expected conflict, got %v", err)
				}
			} else if _, msg := sqliteCLI(t, entry, 1); !strings.Contains(msg, "sqlite_path_conflict") {
				t.Fatal(msg)
			}
			if !maps.Equal(before, adapterSnapshot(t, home)) {
				t.Fatal("server invocation or state change")
			}
			if after, _ := sqliteCLI(t, "server status", 0); after != status {
				t.Fatal("status changed")
			}
			sqliteCLI(t, "down", 0)
		})
	}
}

func TestSQLitePathUpdate(t *testing.T) {
	for _, state := range []string{"fresh", "restart", "temporary postgres", "cli-only"} {
		t.Run(state, func(t *testing.T) {
			home := setupServicePaths(t)
			install := t.TempDir()
			marker := filepath.Join(install, "active-release")
			if err := os.WriteFile(marker, []byte("1.0.0\n"), 0600); err != nil {
				t.Fatal(err)
			}
			switch state {
			case "temporary postgres":
				t.Setenv("CAMP_DATABASE_DRIVER", "postgres")
			case "restart":
				if err := os.WriteFile(filepath.Join(home, "A", "update-restart"), []byte("pending"), 0600); err != nil {
					t.Fatal(err)
				}
			case "cli-only":
				if err := os.Remove(os.Getenv("CAMP_CONFIG")); err != nil {
					t.Fatal(err)
				}
			}
			before := adapterSnapshot(t, home)
			cmd := applyUpdateCmd()
			cmd.SetContext(t.Context())
			err := activateRelease(install, "1.0.1", "1.0.0", func() error { return updateLocalServer(cmd) })
			want := "1.0.0\n"
			if state == "cli-only" {
				if err != nil {
					t.Fatal(err)
				}
				want = "1.0.1\n"
			} else if err == nil || !strings.Contains(err.Error(), "sqlite_path_conflict") {
				t.Errorf("want path conflict, got %v", err)
			}
			if got, err := os.ReadFile(marker); err != nil || string(got) != want {
				t.Fatal("unexpected active release", err)
			}
			if !maps.Equal(before, adapterSnapshot(t, home)) {
				t.Fatal("changed config, lock, restart marker or server state")
			}
		})
	}
}

func TestSQLitePathOverride(t *testing.T) {
	for _, tc := range []struct{ args, saved, env string }{
		{"storage --mode file", "sqlite", "postgres"},
		{"--non-interactive --service=false --json --database postgres", "postgres", "sqlite"},
	} {
		t.Run(tc.args, func(t *testing.T) {
			home := sqlitePathHome(t)
			t.Setenv("CAMP_DATABASE_DRIVER", tc.env)
			t.Setenv("CAMP_DATABASE_URL", "postgres://example.invalid/test")
			if err := os.WriteFile(os.Getenv("CAMP_CONFIG"), []byte(`{"database":{"driver":"`+tc.saved+`"}}`), 0600); err != nil {
				t.Fatal(err)
			}
			before := adapterSnapshot(t, home)
			out, msg := sqliteCLI(t, "setup "+tc.args, 1)
			if !strings.Contains(msg, "sqlite_path_conflict") || !maps.Equal(before, adapterSnapshot(t, home)) {
				t.Fatal("expected conflict before config or credential changes", msg)
			}
			if strings.Contains(tc.args, "--json") && !json.Valid([]byte(out)) {
				t.Fatal("expected JSON diagnostic")
			}
		})
	}
	t.Run("storage keeps driver", func(t *testing.T) {
		sqlitePathHome(t)
		t.Setenv("CAMP_DATABASE_DRIVER", "postgres")
		t.Setenv("CAMP_CONTROL_PATH", "")
		t.Setenv("CAMP_INDEX_PATH", "")
		if err := os.WriteFile(os.Getenv("CAMP_CONFIG"), []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
		sqliteCLI(t, "setup storage --mode file", 0)
		t.Setenv("CAMP_DATABASE_DRIVER", "")
		cfg, err := config.Load(os.Getenv("CAMP_CONFIG"), config.Overrides{})
		if err != nil || cfg.Database.Driver != "sqlite" {
			t.Fatal("storage setup switched database driver", err)
		}
	})
}
