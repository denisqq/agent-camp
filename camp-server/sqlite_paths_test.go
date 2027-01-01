package campserver

import (
	"context"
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

// Run the actual entry point in a child so even serve cannot block the suite.
func TestSQLitePathEntryProcess(t *testing.T) {
	if len(os.Args) < 5 || os.Args[2] != "--" {
		return
	}
	os.Args = os.Args[3:]
	Execute()
}

func TestSQLitePathServerEntry(t *testing.T) {
	for _, entry := range []string{"init", "setup", "serve", "mcp", "init-and-serve", "token --subject test", "backup", "restore", "index", "migrate --offline", "wrapped-setup", "s3"} {
		t.Run(entry, func(t *testing.T) {
			dir := t.TempDir()
			name := "camp-server"
			env := []string{"HOME=" + dir, "CAMP_CONFIG=" + filepath.Join(dir, "camp.json"), "CAMP_ROOT=" + filepath.Join(dir, "data"),
				"CAMP_CONTROL_PATH=" + filepath.Join(dir, "camp-data", "control.sqlite"), "CAMP_LISTEN=127.0.0.1:0", "CAMP_ADMIN_TOKEN=" + strings.Repeat("x", 32)}
			var requests atomic.Int32
			if entry == "s3" {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { requests.Add(1); w.WriteHeader(403) }))
				defer srv.Close()
				env = append(env, "CAMP_STORE=s3", "CAMP_S3_ENDPOINT="+srv.URL, "CAMP_S3_BUCKET=example")
				entry = "init"
			}
			if entry == "wrapped-setup" {
				entry = "setup"
				name = "camp server"
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], append([]string{"-test.run=^TestSQLitePathEntryProcess$", "--", name}, strings.Fields(entry)...)...)
			cmd.Env = env
			cmd.Dir = dir
			var stderr strings.Builder
			cmd.Stderr = &stderr
			err := cmd.Run()
			if err == nil || !strings.Contains(stderr.String(), "sqlite_path_conflict") || requests.Load() != 0 {
				t.Errorf("want conflict before storage, got %v %s", err, stderr.String())
			}
			if entries, err := os.ReadDir(dir); err != nil || len(entries) > 0 {
				t.Fatal("state changed", entries, err)
			}
		})
	}
	t.Run("custom initial paths", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "camp.json")
		t.Setenv("CAMP_CONFIG", path)
		t.Setenv("CAMP_ROOT", filepath.Join(dir, "data"))
		t.Setenv("CAMP_DATABASE_DRIVER", "sqlite")
		t.Setenv("CAMP_STORE", "file")
		ctl, idx := filepath.Join(dir, "custom.sqlite"), filepath.Join(dir, "index.sqlite")
		t.Setenv("CAMP_CONTROL_PATH", ctl)
		t.Setenv("CAMP_INDEX_PATH", "index.sqlite")
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestSQLitePathEntryProcess$", "--", "camp-server", "init")
		cmd.Dir = dir
		if err := cmd.Run(); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("unexpected camp.json")
		}
		cfg, err := config.Load(path, config.Overrides{})
		if err != nil || cfg.ControlPath != ctl || cfg.IndexPath != idx {
			t.Fatal("paths changed on reload", err)
		}
		for _, p := range []string{ctl, idx} {
			if st, err := os.Stat(p); err != nil || st.Size() == 0 {
				t.Fatal(p, err)
			}
		}
	})
}

func TestSQLitePathOfflineImport(t *testing.T) {
	dir := t.TempDir()
	for _, key := range []string{"PGHOST", "PGDATABASE", "PGUSER", "CAMP_DATABASE_URL", "CAMP_INDEX_PATH"} {
		t.Setenv(key, "")
	}
	t.Setenv("CAMP_CONFIG", filepath.Join(dir, "camp.json"))
	t.Setenv("CAMP_ROOT", filepath.Join(dir, "data"))
	t.Setenv("CAMP_DATABASE_DRIVER", "postgres")
	t.Setenv("CAMP_CONTROL_PATH", filepath.Join(dir, "camp-data", "control.sqlite"))
	run := func(args, want string) {
		t.Helper()
		cmd := NewRoot()
		cmd.SetArgs(strings.Fields(args))
		if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s: expected %q, got %v", args, want, err)
		}
	}
	const importCmd = "migrate-control --offline --from-sqlite chosen.sqlite"
	run("migrate-control --offline", "--from-sqlite")
	run("migrate-control --from-sqlite chosen.sqlite", "--offline")
	run(importCmd, "sqlite_path_conflict")
	run("migrate --offline", "PostgreSQL requires")
	t.Setenv("CAMP_CONTROL_PATH", "camp-data/control.sqlite")
	run(importCmd, "PostgreSQL requires")
}

func TestSQLitePathWrappedSetup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "camp.json")
	if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "control.sqlite"), []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestSQLitePathEntryProcess$", "--", "camp server", "setup")
	cmd.Env = []string{"HOME=" + dir, "CAMP_CONFIG=" + path, "CAMP_ROOT=" + dir, "CAMP_CONTROL_PATH=" + filepath.Join(dir, "control.sqlite"), "CAMP_DATABASE_DRIVER=postgres", "CAMP_RUNTIME_VERSION=dev", "CAMP_RUNNER_PYTHON=/bin/sh", "CAMP_MONTY_BINARY=/bin/sh", "CAMP_RUNNER_SCRIPT=/bin/sh"}
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "must be migrated first") {
		t.Errorf("want migration check, got %v %s", err, out)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "{}" {
		t.Fatal("setup rewrote configuration before migration")
	}
}
