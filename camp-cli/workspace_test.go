package campcli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/denisqq/agent-camp/installer/workspace"
)

func TestBootstrapNoNetwork(t *testing.T) {
	root := NewRoot()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetArgs([]string{"workspace", "bootstrap", "--repo", t.TempDir(), "--json"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	var result map[string]any
	if json.Unmarshal(out.Bytes(), &result) != nil || result["status"] != "disabled" {
		t.Fatalf("%s", out.String())
	}
}
func TestWorkspaceJSONOnlyStdout(t *testing.T) {
	repo := t.TempDir()
	os.MkdirAll(filepath.Join(repo, ".camp"), 0700)
	os.WriteFile(filepath.Join(repo, ".camp/workspace.json"), []byte(`{"token":"private-secret"}`), 0600)
	root := NewRoot()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetArgs([]string{"workspace", "bootstrap", "--repo", repo, "--json"})
	err := root.Execute()
	var result map[string]any
	if err == nil || json.Unmarshal(out.Bytes(), &result) != nil || bytes.Contains(out.Bytes(), []byte("private-secret")) {
		t.Fatalf("%v %s", err, out.String())
	}
}

func TestRecordKeepsCheckpointWithoutPrivateProfile(t *testing.T) {
	t.Setenv("CAMP_CLIENT_CONFIG_DIR", t.TempDir())
	repo := t.TempDir()
	if err := os.Mkdir(filepath.Join(repo, ".camp"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".camp", "workspace.json"), []byte(`{"version":1,"enabled":true,"server_id":"host","repo_id":"repo","space_id":"space","root_path":"/"}`), 0600); err != nil {
		t.Fatal(err)
	}
	plan := filepath.Join(repo, "plan.md")
	if err := os.WriteFile(plan, []byte("plan"), 0600); err != nil {
		t.Fatal(err)
	}
	ledger := filepath.Join(repo, "progress.md")
	root := NewRoot()
	root.SetArgs([]string{"workspace", "record", "--repo", repo, "--ledger", ledger, "--plan", plan, "--type", "task.started", "--json"})
	if err := root.Execute(); err == nil {
		t.Fatal("missing profile accepted")
	}
	cps, err := workspace.Unsaved(ledger)
	if err != nil || len(cps) != 1 {
		t.Fatalf("pending checkpoints: %v, %v", cps, err)
	}
}
