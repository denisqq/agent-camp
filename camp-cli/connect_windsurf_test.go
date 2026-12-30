package campcli

import (
	"bytes"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/denisqq/agent-camp/camp-cli/clients"
	"github.com/denisqq/agent-camp/installer/profiles"
	"github.com/denisqq/agent-camp/internal/credstore"
)

func windsurfImage(t *testing.T, root string) map[string]string {
	t.Helper()
	r := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		k, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		k = filepath.ToSlash(k)
		info, err := d.Info()
		if err != nil {
			return err
		}
		if d.IsDir() {
			r[k] = info.Mode().String()
			return nil
		}
		b, err := os.ReadFile(path)
		r[k] = fmt.Sprintf("%v/%d/%s", info.Mode(), info.ModTime().UnixNano(), b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func windsurfHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	work := filepath.Join(home, "work")
	private := filepath.Join(home, "private")

	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CAMP_CLIENT_CONFIG_DIR", private)
	t.Setenv("CAMP_MCP_URL", "")
	t.Setenv("CODEX_HOME", "")
	if err := os.Mkdir(work, 0700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(work)

	return home
}

func windsurfProfile(t *testing.T, home string) *atomic.Int32 {
	t.Helper()
	private := filepath.Join(home, "private")
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path != "/v1/identity" || r.Method != "GET" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		w.Write([]byte("{}"))
	}))
	t.Cleanup(server.Close)
	if err := (credstore.Store{Dir: filepath.Join(private, "credentials")}).Save("old", "SYNTH_CREDENTIAL"); err != nil {
		t.Fatal(err)
	}
	if err := (profiles.Store{Dir: filepath.Join(private, "profiles")}).Save(profiles.Profile{Name: "work", ServerURL: server.URL, CredentialRef: "old", Launcher: filepath.Join(home, "old")}); err != nil {
		t.Fatal(err)
	}

	return &requests
}

func windsurfFile(t *testing.T, home, path, body string) {
	t.Helper()
	root := filepath.Join(home, ".codeium", "windsurf")
	path = filepath.Join(root, path)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestWindsurfBatchPreflight(t *testing.T) {
	for _, order := range [][]string{{"codex", "windsurf"}, {"windsurf", "codex"}} {
		for _, name := range []string{"agent-camp", "team"} {
			for _, how := range []string{"project", "rules", "malformed", "foreign", "skill", "duplicate", "unknown", "valid"} {
				for _, mode := range []string{"preview", "install"} {
					t.Run(strings.Join(order, "-")+"/"+name+"/"+how+"/"+mode, func(t *testing.T) {
						checkWindsurfBatch(t, order, name, how, mode)
					})
				}
			}
		}
	}
}

func checkWindsurfBatch(t *testing.T, order []string, name, how, mode string) {
	t.Helper()
	home := windsurfHome(t)
	requests := windsurfProfile(t, home)
	args := append([]string{"connect"}, order...)
	args = append(args, "--profile", "work", "--name", name)
	if mode == "preview" {
		args = append(args, "--print")
	}
	cmdPath, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	extra := ""
	other := "other"
	if name == "team" {
		other = "agent-camp"
	}
	switch how {
	case "project":
		args = append(args, "--project")
	case "rules":
		windsurfFile(t, home, "memories/global_rules.md", strings.Repeat("x", 6001))
	case "skill":
		windsurfFile(t, home, "skills/using-agent-camp/SKILL.md", "---\nname: using-agent-camp\n---\n# Local skill\n")
	case "foreign":
		cmdPath = filepath.Join(home, "other")
	case "unknown":
		extra = ",\"disabled\":true"
	case "duplicate":
		extra = ",\"args\":[]"
	}
	cfg := fmt.Sprintf("{\"mcpServers\":{%q:{\"command\":\"SYNTH_NEIGHBOUR\"},%q:{\"command\":%q,\"args\":[\"bridge\",\"--profile\",\"work\"]%s}}}", other, name, cmdPath, extra)
	if how == "malformed" {
		cfg = "{"
	}
	windsurfFile(t, home, "mcp_config.json", cfg)
	before := windsurfImage(t, home)
	c := NewRoot()
	var out bytes.Buffer
	c.SetArgs(args)
	c.SetOut(&out)
	c.SetErr(&out)
	err = c.Execute()
	after := windsurfImage(t, home)
	prefixChanged := func(p string) bool {
		for k, v := range before {
			if strings.HasPrefix(k, p) && after[k] != v {
				return true
			}
		}
		for k, v := range after {
			if strings.HasPrefix(k, p) && before[k] != v {
				return true
			}
		}
		return false
	}
	noWrite := reflect.DeepEqual(before, after)
	calls := requests.Load()
	if strings.Contains(out.String(), "SYNTH_") {
		t.Fatal("private output")
	}
	if prefixChanged("work") || prefixChanged("private/credentials") {
		t.Error("task dir or credential changed")
	}
	if how == "valid" {
		if err != nil {
			t.Fatal(err)
		}
		if mode == "preview" && (calls != 0 || !noWrite) {
			t.Fatal("unsafe preview")
		}
		if mode == "install" && (calls != 1 || !prefixChanged(".codex") || !prefixChanged(".codeium")) {
			t.Fatal("install did not exercise both clients")
		}
		return
	}
	if err == nil || !strings.Contains(err.Error(), "windsurf preflight") || !noWrite || calls != 0 {
		t.Errorf("expected windsurf refusal before side effects: err=%v requests=%d unchanged=%t", err, calls, noWrite)
	}
}

func TestWindsurfRegistration(t *testing.T) {
	home := windsurfHome(t)
	exe := filepath.Join(home, "windsurf")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	if err := os.WriteFile(exe, []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", home)
	choices, saved, detected, err := wizardDefaults()
	if err != nil {
		t.Fatal(err)
	}
	if detected["windsurf"] || slices.Contains(choices.Clients, "windsurf") {
		t.Fatal("editor auto-selected")
	}
	wizard := newSetupWizard(choices, saved, detected)
	wizard.page = wizardClients
	if !slices.Contains(wizard.options(), "windsurf") || !slices.Contains(clients.ClientKeys(), "windsurf") {
		t.Fatal("missing Windsurf setup option")
	}
	if !knownClient("windsurf") || !clients.KnownClient("windsurf") ||
		!slices.Contains(connectCmd().ValidArgs, "windsurf") || !strings.Contains(connectCmd().Use, "windsurf") {
		t.Fatal("missing Windsurf registration")
	}
}

func TestWindsurfOutput(t *testing.T) {
	for _, name := range []string{"agent-camp", "team"} {
		t.Run(name, func(t *testing.T) {
			home := windsurfHome(t)
			calls := windsurfProfile(t, home)
			cfg := fmt.Sprintf(`{"mcpServers":{"other":{"env":{"KEY":"SYNTH_ENV"}},%q:{"command":%q,"args":["bridge","--profile","work"],"disabledTools":["SYNTH_TOOL"]}}}`, name, filepath.Join(home, "old"))
			windsurfFile(t, home, "mcp_config.json", cfg)
			windsurfFile(t, home, "memories/global_rules.md", "SYNTH_RULE")
			for _, mode := range []string{"--print", ""} {
				args := []string{"connect", "windsurf", "--profile", "work"}
				if name != "agent-camp" {
					args = append(args, "--name", name)
				}
				if mode != "" {
					args = append(args, mode)
				}
				cmd := NewRoot()
				var buf bytes.Buffer
				cmd.SetOut(&buf)
				cmd.SetErr(&buf)
				cmd.SetArgs(args)
				before := windsurfImage(t, home)
				if err := cmd.Execute(); err != nil {
					t.Fatal(err)
				}
				if strings.Contains(buf.String(), "SYNTH_") {
					t.Fatal("private output")
				}
				if mode == "--print" && (calls.Load() != 0 || !reflect.DeepEqual(before, windsurfImage(t, home))) {
					t.Fatal("preview has side effects")
				}
				if mode == "" && calls.Load() != 1 {
					t.Fatal("expected one identity request")
				}
				for _, want := range []string{name, "mcp_config.json", "global_rules.md", "SKILL.md", "user-rule", "pending-reload", "Refresh MCP", "fresh Cascade conversation", "full restart", "Generated files do not verify a live connection.", "Kept disabledTools"} {
					if !strings.Contains(buf.String(), want) {
						t.Errorf("%s missing %q", mode, want)
					}
				}
			}
		})
	}
}
