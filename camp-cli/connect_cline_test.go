package campcli

import (
	"bytes"
	"encoding/json"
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
			for _, kind := range []string{"missing", "existing", "project", "same", "shared", "shadow", "relocated-shadow", "agents-shadow", "single-shadow", "alias"} {
				if (op == "setup" && kind == "project") || (kind == "single-shadow" && order == "cline,codex") {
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
					clients := order
					if kind == "single-shadow" {
						clients = "cline"
					}
					if kind == "alias" {
						t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".agents"))
						clients = strings.ReplaceAll(order, "codex", "claude-code")
					}
					args := append([]string{"connect"}, strings.Split(clients, ",")...)
					if op == "setup" {
						args = []string{"setup", "--non-interactive", "--service=false", "--clients", clients}
					}
					if op == "preview" {
						args = append(args, "--print")
					}
					shadow := kind == "shadow" || strings.HasSuffix(kind, "-shadow")
					want := "CLINE_MCP_SETTINGS_PATH"
					if kind == "project" {
						args = append(args, "--project")
						want = "--project"
					} else if kind == "same" || kind == "shared" || shadow || kind == "alias" {
						want = "disabled Cline skill"
						if kind == "same" || kind == "agents-shadow" || kind == "single-shadow" {
							t.Setenv("CLINE_DIR", filepath.Join(home, ".agents"))
						}
						path := filepath.Join(home, ".agents", "skills", "using-agent-camp", "SKILL.md")
						skill, err := os.ReadFile(path)
						if err != nil {
							t.Fatal(err)
						}
						if kind == "relocated-shadow" {
							t.Setenv("CLINE_DIR", filepath.Join(home, "custom-cline"))
						}
						if shadow {
							if err := os.Remove(path); err != nil {
								t.Fatal(err)
							}
							path = filepath.Join(home, ".cline", "skills", "using-agent-camp", "SKILL.md")
							if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
								t.Fatal(err)
							}
						}
						skill = bytes.Replace(skill, []byte("---\n"), []byte("---\ndisabled: true\n"), 1)
						if err := os.WriteFile(path, skill, 0600); err != nil {
							t.Fatal(err)
						}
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

func TestClineResultAndPreview(t *testing.T) {
	home := adapterCLIHome(t)
	var n atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		w.Write([]byte(`{"user_id":"owner","agent_id":"device","workspace":"work"}`))
	}))
	defer server.Close()
	rule := filepath.Join(home, ".cline", "rules", "agent-camp.md")
	if err := os.MkdirAll(filepath.Dir(rule), 0700); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"refuse", "preview", "install"} {
		text := "PRIVATE\n"
		if mode != "refuse" {
			text += "<!-- camp:bootstrap:start -->\nold\n<!-- camp:bootstrap:end -->\n"
		}
		if err := os.WriteFile(rule, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		args := []string{"connect", "cline", "--server", server.URL, "--profile", "work", "--agent-name", "test", "--json", "--name", "team"}
		if mode == "preview" {
			args = append(args, "--print")
		}
		cmd := NewRoot()
		var out, diag bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&diag)
		cmd.SetArgs(args)
		before := adapterSnapshot(t, home)
		err := cmd.Execute()
		if mode != "install" && (n.Load() != 0 || !reflect.DeepEqual(before, adapterSnapshot(t, home))) {
			t.Fatalf("side effects during %s", mode)
		}
		if strings.Contains(out.String()+diag.String(), "PRIVATE") {
			t.Fatal("private text leaked")
		}
		if mode == "refuse" {
			if err == nil {
				t.Fatal("foreign rule accepted")
			}
			continue
		}
		if err != nil || !json.Valid(out.Bytes()) {
			t.Fatalf("want a single JSON result: %v", err)
		}
		detail := diag.String()
		if mode == "preview" {
			var preview struct {
				Result struct{ Detail string }
				Files  []json.RawMessage
			}
			if err := json.Unmarshal(out.Bytes(), &preview); err != nil || len(preview.Files) != 3 {
				t.Fatal("bad preview")
			}
			detail = preview.Result.Detail
		}
		for _, part := range []string{"team", "VS Code", "new task", "does not enable auto-approval", "do not verify a live connection"} {
			if !strings.Contains(detail, part) {
				t.Errorf("%s missing %s", mode, part)
			}
		}
	}
}
