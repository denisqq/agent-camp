package campcli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestProjectConnectPreviewNoWrites(t *testing.T) {
	dir := t.TempDir()
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chdir(previous) })
	root := NewRoot()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetArgs([]string{"connect", "codex", "--project", "--print"})
	if err = root.Execute(); err != nil {
		t.Fatal(err)
	}
	var preview struct {
		Files []struct{ Path, Content string } `json:"files"`
	}
	if err = json.Unmarshal(out.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	if len(preview.Files) != 3 {
		t.Fatalf("incomplete preview: %s", out.String())
	}
	for _, file := range preview.Files {
		if !filepath.IsAbs(file.Path) || file.Content == "" {
			t.Fatalf("incomplete edit: %+v", file)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("preview wrote files: %v", entries)
	}
}

func TestAdditionalHarnessConnectPreview(t *testing.T) {
	for _, client := range []string{"hermes", "gemini", "opencode", "opencode-v2"} {
		t.Run(client, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("HERMES_HOME", "")
			t.Setenv("GEMINI_CLI_HOME", "")
			t.Setenv("XDG_CONFIG_HOME", "")
			t.Setenv("OPENCODE_CONFIG_DIR", "")
			t.Setenv("OPENCODE_CONFIG", "")
			t.Setenv("OPENCODE_CONFIG_CONTENT", "")
			if client == "hermes" {
				if err := os.MkdirAll(filepath.Join(home, ".hermes"), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(home, ".hermes/SOUL.md"), []byte("Probe identity"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			root := NewRoot()
			var out bytes.Buffer
			root.SetOut(&out)
			root.SetArgs([]string{"connect", client, "--print"})
			if err := root.Execute(); err != nil {
				t.Fatal(err)
			}
			var preview struct{ Files []struct{ Path string } }
			if err := json.Unmarshal(out.Bytes(), &preview); err != nil {
				t.Fatal(err)
			}
			if len(preview.Files) != 3 {
				t.Fatal(out.String())
			}
			for _, file := range preview.Files {
				if filepath.Base(file.Path) == "SOUL.md" {
					continue
				}
				if _, err := os.Stat(file.Path); !os.IsNotExist(err) {
					t.Fatal("preview wrote", file.Path)
				}
			}
		})
	}
}
