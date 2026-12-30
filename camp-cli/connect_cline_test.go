package campcli

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

func TestClineBatchPreflight(t *testing.T) {
	for _, order := range []string{"codex,cline", "cline,codex"} {
		for _, op := range []string{"connect", "setup", "preview"} {
			for _, kind := range []string{"missing", "existing", "project"} {
				if op == "setup" && kind == "project" {
					continue
				}
				t.Run(order+"/"+op+"/"+kind, func(t *testing.T) {
					home := adapterCLIHome(t)
					var n atomic.Int32
					server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						n.Add(1)
						w.Write([]byte(`{"user_id":"owner","agent_id":"device","workspace":"work"}`))
					}))
					defer server.Close()
					run := func(args ...string) error {
						cmd := NewRoot()
						var out bytes.Buffer
						cmd.SetOut(&out)
						cmd.SetErr(&out)
						cmd.SetArgs(append(args, "--server", server.URL, "--json"))
						return cmd.Execute()
					}
					if err := run("connect", "codex", "--profile", "before", "--agent-name", "test"); err != nil {
						t.Fatal(err)
					}
					n.Store(0)
					args := append([]string{"connect"}, strings.Split(order, ",")...)
					if op == "setup" {
						args = []string{"setup", "--non-interactive", "--service=false", "--clients", order}
					}
					if op == "preview" {
						args = append(args, "--print")
					}
					want := "CLINE_MCP_SETTINGS_PATH"
					if kind == "project" {
						args = append(args, "--project")
						want = "--project"
					} else {
						path := filepath.Join(home, "other.json")
						if kind == "existing" {
							if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
								t.Fatal(err)
							}
						}
						t.Setenv(want, path)
					}
					before := adapterSnapshot(t, home)
					err := run(append(args, "--profile", "after")...)
					if err == nil || !strings.Contains(err.Error(), want) || n.Load() != 0 || !reflect.DeepEqual(before, adapterSnapshot(t, home)) {
						t.Fatalf("want safe refusal for %s, got %v and %d requests", want, err, n.Load())
					}
				})
			}
		}
	}
}
