package workspace

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBindingRejectsSecretAndInvalidID(t *testing.T) {
	for _, body := range []string{
		`{"version":1,"enabled":true,"server_id":"host","repo_id":"repo","space_id":"space","root_document_id":"id","root_path":"/","token":"secret"}`,
		`{"version":1,"enabled":true,"server_id":"../host","repo_id":"repo","space_id":"space","root_document_id":"id","root_path":"/"}`,
	} {
		repo := t.TempDir()
		os.MkdirAll(filepath.Join(repo, ".camp"), 0700)
		os.WriteFile(filepath.Join(repo, ".camp/workspace.json"), []byte(body), 0600)
		if _, err := LoadBinding(repo); err == nil {
			t.Fatal("unsafe binding accepted")
		}
	}
}
func TestBindingMissingDisabled(t *testing.T) {
	b, err := LoadBinding(t.TempDir())
	if err != nil || b.Enabled {
		t.Fatalf("%+v %v", b, err)
	}
}
func TestExplicitProfileNoFallback(t *testing.T) {
	t.Setenv("CAMP_CLIENT_CONFIG_DIR", t.TempDir())
	if _, err := Open(t.Context(), "missing"); err == nil {
		t.Fatal("missing profile accepted")
	}
}
