package campcli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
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
