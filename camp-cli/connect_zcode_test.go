package campcli

import (
	"bytes"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

func zcodeHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CAMP_CLIENT_CONFIG_DIR", filepath.Join(home, "private"))
	t.Setenv("CODEX_HOME", "")
	work := filepath.Join(home, "project")
	if err := os.Mkdir(work, 0700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(work)
	return home
}

func zcodeSnapshot(t *testing.T, root string) map[string]string {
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

func TestZCodeBatchPreflight(t *testing.T) {
	for _, order := range [][]string{{"codex", "zcode"}, {"zcode", "codex"}} {
		for _, scope := range []string{"project", "duplicate-fallback"} {
			for _, mode := range []string{"preview", "install"} {
				t.Run(strings.Join(order, "-")+"/"+scope+"/"+mode, func(t *testing.T) {
					home := zcodeHome(t)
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
					before := zcodeSnapshot(t, home)
					err := cmd.Execute()
					changed := !reflect.DeepEqual(before, zcodeSnapshot(t, home))
					if err == nil || !strings.Contains(filepath.ToSlash(err.Error()), want) || calls.Load() != 0 || changed {
						t.Fatalf("want preflight refusal mentioning %s, got err=%v requests=%d changed=%v", want, err, calls.Load(), changed)
					}
				})
			}
		}
	}
}
